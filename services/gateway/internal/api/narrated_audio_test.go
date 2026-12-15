package api

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
)

// A song's narrated sound, for a speaker: the song turned down under each
// line and the line over it — "bật thuyết minh thì ko có work khi cast".

// stereo builds interleaved s16le stereo of `seconds` at a constant level.
func stereo(seconds, level float64) []byte {
	frames := int(seconds * narratedRate)
	out := make([]byte, frames*4)
	v := uint16(int16(math.Round(level * 32767)))
	for i := 0; i < frames; i++ {
		binary.LittleEndian.PutUint16(out[i*4:], v)
		binary.LittleEndian.PutUint16(out[i*4+2:], v)
	}
	return out
}

func levelAt(pcm []byte, seconds float64) float64 {
	i := int(seconds*narratedRate) * 4
	return float64(int16(binary.LittleEndian.Uint16(pcm[i:]))) / 32767
}

func constant(seconds float64, level float32) []float32 {
	out := make([]float32, int(seconds*narratedRate))
	for i := range out {
		out[i] = level
	}
	return out
}

func TestTheSongIsTurnedDownUnderALineAndTheLineIsOverIt(t *testing.T) {
	song := stereo(2, 0.5)
	m := newNarrationMixer([]narratedLine{{At: 0.5, Slot: 0.6, Pcm: constant(0.4, 0.2)}}, nil)
	var out bytes.Buffer
	if err := m.run(bytes.NewReader(song), &out); err != nil {
		t.Fatal(err)
	}
	got := out.Bytes()
	if len(got) != len(song) {
		t.Fatalf("%d bytes out for %d in", len(got), len(song))
	}
	cases := []struct {
		at   float64
		want float64
		why  string
	}{
		{0.3, 0.5, "before the line, the song as it is"},
		{0.7, 0.5*narratedDuckLevel + 0.2*narratedVoiceLevel, "the song ducked, the line over it"},
		{1.0, 0.5 * narratedDuckLevel, "the line over, its slot still holds the song down"},
		{1.5, 0.5, "after the slot, the song back up"},
	}
	for _, c := range cases {
		if v := levelAt(got, c.at); math.Abs(v-c.want) > 0.002 {
			t.Errorf("at %.1fs = %.4f, want %.4f: %s", c.at, v, c.want, c.why)
		}
	}
	// Ramped, not stepped: half way down the ramp is between the two levels.
	if v := levelAt(got, 0.5+narratedRampSeconds/2); v > 0.45 || v < 0.15 {
		t.Errorf("at the ramp's middle = %.3f: the song stepped down, which is a click", v)
	}
}

func TestALineThatCannotBeReadCostsOnlyThatLine(t *testing.T) {
	m := newNarrationMixer([]narratedLine{{At: 0.2, Slot: 0.3, Path: "missing.wav"}},
		func(string) ([]float32, error) { return nil, os.ErrNotExist })
	var out bytes.Buffer
	if err := m.run(bytes.NewReader(stereo(1, 0.5)), &out); err != nil {
		t.Fatal(err)
	}
	if v := levelAt(out.Bytes(), 0.8); math.Abs(v-0.5) > 0.002 {
		t.Fatalf("after the line = %.3f, want the song", v)
	}
}

func wav(rate, channels int, samples []int16) []byte {
	var b bytes.Buffer
	data := len(samples) * 2
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+data))
	b.WriteString("WAVEfmt ")
	_ = binary.Write(&b, binary.LittleEndian, uint32(16))
	_ = binary.Write(&b, binary.LittleEndian, uint16(1))
	_ = binary.Write(&b, binary.LittleEndian, uint16(channels))
	_ = binary.Write(&b, binary.LittleEndian, uint32(rate))
	_ = binary.Write(&b, binary.LittleEndian, uint32(rate*channels*2))
	_ = binary.Write(&b, binary.LittleEndian, uint16(channels*2))
	_ = binary.Write(&b, binary.LittleEndian, uint16(16))
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(data))
	_ = binary.Write(&b, binary.LittleEndian, samples)
	return b.Bytes()
}

func TestTheSynthesisersWavIsReadAsMono(t *testing.T) {
	pcm, ok := wavPCM16(wav(narratedRate, 2, []int16{16384, 0, -16384, -16384}))
	if !ok || len(pcm) != 2 || math.Abs(float64(pcm[0])-0.25) > 1e-6 || math.Abs(float64(pcm[1])+0.5) > 1e-6 {
		t.Fatalf("pcm = %v ok = %v", pcm, ok)
	}
	if _, ok := wavPCM16(wav(24000, 1, []int16{1, 2})); ok {
		t.Fatal("another rate was read as if it were 48 kHz")
	}
}

func narratedGateway(t *testing.T) *Gateway {
	t.Helper()
	return &Gateway{
		mediaRoot: t.TempDir(), configDir: t.TempDir(),
		narration: newNarrationRegistry(), streamDurations: newStreamDurations(),
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func TestPrepareAnswersWhetherTheStreamCanBeOffered(t *testing.T) {
	g := narratedGateway(t)

	g.narration.passes[passKey{video: "v"}] = &narrationPass{Status: narrationRunning, Done: 3, Total: 10}
	if a := g.prepareNarrated(context.Background(), passKey{video: "v"}, 0); a.Stream != "preparing" || a.Done != 3 || a.Total != 10 {
		t.Errorf("running pass, nothing spoken: %+v", a)
	}
	g.narration.passes[passKey{video: "v"}] = &narrationPass{Status: narrationFailed,
		Clips: []narrationClip{{StartSeconds: 1, DurationSeconds: 2, ClipURL: "/media/v/narration-tts/a.wav"}}}
	if a := g.prepareNarrated(context.Background(), passKey{video: "v"}, 0); a.Stream != "none" {
		t.Errorf("failed pass: %+v", a)
	}
	g.narration.passes[passKey{video: "v"}] = &narrationPass{Status: narrationDone}
	if a := g.prepareNarrated(context.Background(), passKey{video: "v"}, 0); a.Stream != "none" {
		t.Errorf("a video with nothing to narrate: %+v", a)
	}
}

// toneFixture is a 4s 440Hz tone, as AAC on disk.
func toneFixture(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	src := filepath.Join(t.TempDir(), "audio.m4a")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=f=440:d=4:sample_rate=48000",
		"-c:a", "aac", src).CombinedOutput(); err != nil {
		t.Fatalf("make fixture: %v %s", err, out)
	}
	return src
}

// "bật thuyết minh thì ko có work khi cast": a song with nothing to say is
// not offered to a Nest as narrated. Handed the stream, the speaker played the
// song as it is while the remote showed narration on, for good.
func TestASongWithNothingToSayIsNotOfferedAsNarrated(t *testing.T) {
	g := narratedGateway(t)
	g.catalog = &oneVideo{video: &catalogv1.Video{Id: "v"}}
	_ = os.MkdirAll(filepath.Join(g.mediaRoot, "v"), 0o755) // no captions
	if a := g.prepareNarrated(context.Background(), passKey{video: "v"}, 0); a.Stream == "ready" {
		t.Fatalf("no captions, offered as narrated: %+v", a)
	}
	waitFor(t, func() bool {
		return g.prepareNarrated(context.Background(), passKey{video: "v"}, 0).Stream == "none"
	}, "never said there is nothing to narrate")

	// Lines known, none spoken: whether any will be is not known yet.
	g.narration.passes[passKey{video: "v"}] = &narrationPass{Status: narrationRunning, Total: 5}
	if a := g.prepareNarrated(context.Background(), passKey{video: "v"}, 0); a.Stream != "preparing" {
		t.Fatalf("nothing spoken yet: %+v", a)
	}
	g.narration.passes[passKey{video: "v"}].Clips = []narrationClip{{StartSeconds: 1, DurationSeconds: 2, ClipURL: "/media/v/narration-tts/a.wav"}}
	if a := g.prepareNarrated(context.Background(), passKey{video: "v"}, 0); a.Stream != "ready" {
		t.Fatalf("a line spoken: %+v", a)
	}
}
