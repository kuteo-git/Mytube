package api

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"connectrpc.com/connect"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
)

// A song's narrated sound for a speaker: its own sound with the narration
// mixed in, made as it is fetched (narrated_stream.go). A speaker plays one
// address it is handed and cannot play a second voice over it the way a phone
// does. The cast service asks (`POST`, below) every second until the stream
// is offered, which starts the narration pass from where the speaker is.
//
//	POST /api/videos/{id}/audio/narrated?from=<s>   start the pass; answers at once

// The levels the phone's narrator uses by default (the app's
// DEFAULT_VOICE_LEVEL and DEFAULT_DUCK_LEVEL): the voice at half of master,
// the song at a fifth of it while a line has its slot.
const (
	narratedVoiceLevel = 0.5
	narratedDuckLevel  = 0.2
	// How long the song takes to go down for a line and come back. The phone
	// switches at once; in a mix a step that sharp is a click.
	narratedRampSeconds = 0.03

	narratedRate     = 48000
	narratedChannels = 2
)

type narratedAnswer struct {
	Done  int `json:"done"`
	Total int `json:"total"`
	// The stream (narrated.wav): ready once a line is spoken — the stream
	// waits on the rest itself, block by block — and none when there is
	// nothing to narrate. See streamAnswer.
	Stream string `json:"stream"`
}

// streamDurations is the song's length, by video, for the stream's header.
type streamDurations struct {
	mu      sync.Mutex
	byVideo map[string]float64
}

func newStreamDurations() *streamDurations {
	return &streamDurations{byVideo: map[string]float64{}}
}

func (g *Gateway) handlePrepareNarratedAudio(w http.ResponseWriter, r *http.Request) {
	v, ok := g.narratableVideo(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, g.prepareNarrated(r.Context(), passKey{v.GetId(), g.requestedVoice(r)}, narrationStartAt(r)))
}

// narratableVideo reads the video a narrated-sound request names, or
// answers the request itself: a bad id, the catalogue's error, or 422 for a
// broadcast, which has no end to mix to.
func (g *Gateway) narratableVideo(w http.ResponseWriter, r *http.Request) (*catalogv1.Video, bool) {
	videoID := r.PathValue("id")
	if _, err := safeVideoDir(g.mediaRoot, videoID); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad video id"})
		return nil, false
	}
	resp, err := g.catalog.GetVideo(r.Context(), connect.NewRequest(&catalogv1.GetVideoRequest{VideoId: videoID}))
	if err != nil {
		g.writeErr(w, r, err)
		return nil, false
	}
	v := resp.Msg.GetVideo()
	if decideLive(v.GetLiveStatus(), v.GetIsLiveNow()) == liveYes || v.GetLiveStatus() == "is_upcoming" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"code": "live"})
		return nil, false
	}
	return v, true
}

// narratedSource is where the song's own sound is read from: its audio.m4a
// when the video is on disk, ingest's stream of YouTube's track otherwise.
// An error means the cut failed, and the stream fails with it.
func (g *Gateway) narratedSource(ctx context.Context, v *catalogv1.Video) func() (string, error) {
	return func() (string, error) {
		if v.GetMediaState() == catalogv1.MediaState_MEDIA_STATE_READY && v.GetMediaPath() != "" &&
			checkMedia(g.mediaRoot, v.GetMediaPath()) == mediaPresent {
			return g.cutAudio(ctx, v.GetId(), filepath.Join(g.mediaRoot, v.GetMediaPath()))
		}
		return g.ingestBaseURL + "/audio/" + url.PathEscape(v.GetId()), nil
	}
}

// streamAnswer is whether a pass has a narrated stream to offer: ready once
// a line has been spoken, none when it ended with nothing said. Not on the
// pass merely running — a song with no captions, or none translated, would be
// handed to the speaker as narrated and the remote would say so, for good,
// over a song nothing is spoken in. Read under g.narration.mu.
func streamAnswer(pass *narrationPass) string {
	switch {
	case pass == nil:
		return "preparing"
	case len(pass.Clips) > 0:
		return "ready"
	case pass.Status == narrationRunning || pass.Status == narrationIdle:
		return "preparing"
	}
	return "none"
}

// prepareNarrated answers whether the song's narrated stream can be offered,
// and starts the narration pass, from where the speaker is (`from`), when
// none is running.
func (g *Gateway) prepareNarrated(ctx context.Context, key passKey, from float64) narratedAnswer {
	g.narration.mu.Lock()
	pass := g.narration.passes[key]
	var status narrationStatus
	var done, total int
	stream := streamAnswer(pass)
	if pass != nil {
		status, done, total = pass.Status, pass.Done, pass.Total
	}
	g.narration.mu.Unlock()

	switch {
	case pass == nil || status == narrationIdle:
		// Not running, or cancelled part way (the phone's close button). A
		// pass over lines already on disk is a read, so this is cheap when
		// the phone has narrated it before.
		g.startNarrationPass(context.WithoutCancel(ctx), key, from, readVideoStyle(g.mediaRoot, key.video))
		// A moment for its first line, so the stream can be offered on this
		// answer rather than one reload later. A second at most: the cast
		// service asks inside its tick.
		stream = "preparing"
		for wait := 0; wait < 10 && stream == "preparing" && sleepCtx(ctx, 100*time.Millisecond); wait++ {
			g.narration.mu.Lock()
			stream = streamAnswer(g.narration.passes[key])
			g.narration.mu.Unlock()
		}
		return narratedAnswer{Stream: stream}
	case status == narrationFailed:
		return narratedAnswer{Done: done, Total: total, Stream: "none"}
	}
	return narratedAnswer{Done: done, Total: total, Stream: stream}
}

// ---- the mix ----

// narratedLine is one spoken line: its clip, the moment it belongs at and
// the slot the song is turned down for. Pcm is read when the line is reached.
type narratedLine struct {
	At, Slot float64
	Path     string
	Pcm      []float32 // mono, narratedRate
}

func (l narratedLine) end() float64 {
	return l.At + math.Max(l.Slot, float64(len(l.Pcm))/narratedRate)
}

// narrationMixer turns the song down under each line's slot and adds the
// line, frame by frame, as the song streams through.
type narrationMixer struct {
	lines  []narratedLine
	read   func(path string) ([]float32, error)
	next   int
	active []narratedLine
	gain   float64
	frame  int64
	// The latest line taken in, so lines handed in again are not spoken twice.
	admittedAt float64
}

func newNarrationMixer(lines []narratedLine, read func(string) ([]float32, error)) *narrationMixer {
	m := &narrationMixer{read: read, gain: 1, admittedAt: math.Inf(-1)}
	m.refresh(lines)
	return m
}

// refresh hands the mixer the lines known now, for a stream whose lines are
// still arriving. Those already taken in keep sounding; the rest are picked
// up as the song reaches them.
func (m *narrationMixer) refresh(lines []narratedLine) {
	sorted := append([]narratedLine(nil), lines...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].At < sorted[j].At })
	m.lines = sorted
	m.next = sort.Search(len(sorted), func(i int) bool { return sorted[i].At > m.admittedAt })
}

// run mixes interleaved s16le stereo from r to w until r ends.
func (m *narrationMixer) run(r io.Reader, w io.Writer) error {
	const frames = narratedRate / 10
	buf := make([]byte, frames*narratedChannels*2)
	for {
		n, err := io.ReadFull(r, buf)
		if n > 0 {
			n -= n % (narratedChannels * 2)
			m.mix(buf[:n])
			if _, werr := w.Write(buf[:n]); werr != nil {
				return werr
			}
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// mix works on a block of interleaved s16le stereo in place.
func (m *narrationMixer) mix(block []byte) {
	step := 1 / (narratedRampSeconds * narratedRate)
	for i := 0; i+narratedChannels*2 <= len(block); i += narratedChannels * 2 {
		t := float64(m.frame) / narratedRate
		m.admit(t)

		target, voice := 1.0, 0.0
		for _, l := range m.active {
			if t < l.At+l.Slot {
				target = narratedDuckLevel
			}
			if k := int((t - l.At) * narratedRate); k >= 0 && k < len(l.Pcm) {
				voice += float64(l.Pcm[k]) * narratedVoiceLevel
			}
		}
		switch {
		case m.gain > target:
			m.gain = math.Max(target, m.gain-step)
		case m.gain < target:
			m.gain = math.Min(target, m.gain+step)
		}

		for c := 0; c < narratedChannels; c++ {
			at := i + c*2
			song := float64(int16(binary.LittleEndian.Uint16(block[at:]))) / 32768
			v := math.Max(-1, math.Min(1, song*m.gain+voice))
			binary.LittleEndian.PutUint16(block[at:], uint16(int16(math.Round(v*32767))))
		}
		m.frame++
	}
}

// admit brings in the lines that have begun by t and lets go of those over.
// A clip that cannot be read costs its line, not the song; its slot still
// turns the song down, as on the phone, where the line is only silent.
func (m *narrationMixer) admit(t float64) {
	kept := m.active[:0]
	for _, l := range m.active {
		if t < l.end() {
			kept = append(kept, l)
		}
	}
	m.active = kept
	for m.next < len(m.lines) && m.lines[m.next].At <= t {
		l := m.lines[m.next]
		m.next++
		m.admittedAt = l.At
		// Over before the song got here: a stream begun past it.
		if l.At+l.Slot <= t-narratedRampSeconds {
			continue
		}
		if l.Pcm == nil && l.Path != "" {
			l.Pcm, _ = m.read(l.Path)
		}
		m.active = append(m.active, l)
	}
}

// decodePCM is ffmpeg reading `src` from `from` seconds as s16le at
// narratedRate, to its stdout.
func decodePCM(ctx context.Context, src string, from float64, channels int) *exec.Cmd {
	args := []string{"-v", "error"}
	if from > 0 {
		args = append(args, "-ss", strconv.FormatFloat(from, 'f', 3, 64))
	}
	args = append(args, "-i", src, "-vn", "-f", "s16le", "-ac", fmt.Sprint(channels), "-ar", fmt.Sprint(narratedRate), "pipe:1")
	return exec.CommandContext(ctx, "ffmpeg", args...)
}

// readClip reads a line's WAV as mono at narratedRate. The synthesiser's
// clips are 16-bit PCM at that rate already (ffprobed 40 of 40); anything
// else is handed to ffmpeg.
func readClip(path string) ([]float32, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if pcm, ok := wavPCM16(raw); ok {
		return pcm, nil
	}
	out, err := decodePCM(context.Background(), path, 0, 1).Output()
	if err != nil {
		return nil, err
	}
	pcm := make([]float32, len(out)/2)
	for i := range pcm {
		pcm[i] = float32(int16(binary.LittleEndian.Uint16(out[i*2:]))) / 32768
	}
	return pcm, nil
}

// wavPCM16 reads a WAV that is 16-bit PCM at narratedRate, folded to mono.
// False for anything else.
func wavPCM16(wav []byte) ([]float32, bool) {
	format, data, ok := wavChunks(wav)
	if !ok || len(format) < 16 || binary.LittleEndian.Uint16(format) != 1 {
		return nil, false
	}
	channels := int(binary.LittleEndian.Uint16(format[2:]))
	rate := binary.LittleEndian.Uint32(format[4:])
	bits := binary.LittleEndian.Uint16(format[14:])
	if channels < 1 || bits != 16 || rate != narratedRate {
		return nil, false
	}
	frames := len(data) / (2 * channels)
	pcm := make([]float32, frames)
	for f := 0; f < frames; f++ {
		var sum float32
		for c := 0; c < channels; c++ {
			sum += float32(int16(binary.LittleEndian.Uint16(data[(f*channels+c)*2:])))
		}
		pcm[f] = sum / float32(channels) / 32768
	}
	return pcm, true
}
