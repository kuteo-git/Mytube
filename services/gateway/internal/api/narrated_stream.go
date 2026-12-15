package api

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The narrated sound as a stream, for every speaker: made as it is fetched,
// so the voice is there seconds after narration is switched on rather than
// when the whole pass is done — minutes for a video
// never narrated before (130 lines took past a minute and the listener gave
// up, 2026-11-01).
//
//	GET /api/videos/{id}/audio/narrated.wav
//
// WAV because its bytes are its time: 44 bytes of header, then four bytes a
// frame. So the stream has a length before a sample is made, and a range is a
// place in the song — the speaker seeks, shows the song's length and reports
// where it is, exactly as with a file. A block is mixed only once the pass has
// been through every line that starts in it; the pass runs about three times
// faster than the song plays, so after the first seconds that wait is rare.
// A seek far from where the pass is working moves the pass there.
//
// Every speaker is handed this stream: the R1 too, since it reads a song as
// it plays (2026-12-07).

// How long a stream may wait for the pass in all, before blocks are sent
// without the lines they are missing: a pass that has stopped moving (the
// synthesiser hung) must not hold the song. Over the whole stream, not per
// block — per block, every line held it again. A variable for the tests.
var streamLineWait = 20 * time.Second

const (
	wavHeaderBytes = 44
	wavFrameBytes  = narratedChannels * 2

	// How long a block waits before the pass is asked to work from here.
	streamRetargetAfter = 3 * time.Second
)

func (g *Gateway) handleNarratedStream(w http.ResponseWriter, r *http.Request) {
	v, ok := g.narratableVideo(w, r)
	if !ok {
		return
	}
	videoID := v.GetId()
	src, err := g.narratedSource(r.Context(), v)()
	if err != nil {
		g.logger.Error("narrated stream source", "video", videoID, "error", err)
		http.Error(w, "cannot prepare audio", http.StatusInternalServerError)
		return
	}
	seconds, err := g.audioDuration(r.Context(), videoID, src)
	if err != nil {
		g.logger.Error("narrated stream length", "video", videoID, "error", err)
		http.Error(w, "cannot read audio", http.StatusBadGateway)
		return
	}
	frames := int64(math.Round(seconds * narratedRate))
	total := wavHeaderBytes + frames*wavFrameBytes

	first, last, partial, ok := byteRange(r.Header.Get("Range"), total)
	if !ok {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", total))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "audio/wav")
	h.Set("Accept-Ranges", "bytes")
	h.Set("Content-Length", strconv.FormatInt(last-first+1, 10))
	if partial {
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", first, last, total))
		w.WriteHeader(http.StatusPartialContent)
	} else {
		w.WriteHeader(http.StatusOK)
	}
	if r.Method == http.MethodHead {
		return
	}
	if err := g.streamNarrated(r.Context(), w, passKey{videoID, g.requestedVoice(r)}, src, frames, first, last); err != nil &&
		!errors.Is(err, context.Canceled) {
		g.logger.Warn("narrated stream", "video", videoID, "from", first, "error", err)
	}
}

// byteRange reads a single "bytes=a-b" range against a body of `total`
// bytes. No header is the whole body; a range it cannot serve is !ok.
func byteRange(header string, total int64) (first, last int64, partial, ok bool) {
	if header == "" {
		return 0, total - 1, false, true
	}
	spec, found := strings.CutPrefix(header, "bytes=")
	if !found || strings.Contains(spec, ",") {
		return 0, 0, false, false
	}
	a, b, found := strings.Cut(spec, "-")
	if !found {
		return 0, 0, false, false
	}
	var err error
	switch {
	case a == "":
		// The last b bytes.
		n, err := strconv.ParseInt(b, 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, false, false
		}
		first, last = max(total-n, 0), total-1
	default:
		if first, err = strconv.ParseInt(a, 10, 64); err != nil || first < 0 || first >= total {
			return 0, 0, false, false
		}
		last = total - 1
		if b != "" {
			if last, err = strconv.ParseInt(b, 10, 64); err != nil || last < first {
				return 0, 0, false, false
			}
			last = min(last, total-1)
		}
	}
	return first, last, true, true
}

// wavHeader is the 44 bytes before `frames` frames of 16-bit stereo PCM.
func wavHeader(frames int64) []byte {
	data := uint32(frames * wavFrameBytes)
	h := make([]byte, wavHeaderBytes)
	copy(h[0:], "RIFF")
	binary.LittleEndian.PutUint32(h[4:], 36+data)
	copy(h[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	binary.LittleEndian.PutUint16(h[20:], 1)
	binary.LittleEndian.PutUint16(h[22:], narratedChannels)
	binary.LittleEndian.PutUint32(h[24:], narratedRate)
	binary.LittleEndian.PutUint32(h[28:], narratedRate*wavFrameBytes)
	binary.LittleEndian.PutUint16(h[32:], wavFrameBytes)
	binary.LittleEndian.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], data)
	return h
}

// streamNarrated writes bytes first..last of the narrated WAV.
func (g *Gateway) streamNarrated(ctx context.Context, w io.Writer, key passKey, src string, frames, first, last int64) error {
	flusher, _ := w.(http.Flusher)
	if first < wavHeaderBytes {
		head := wavHeader(frames)[first:min(last+1, wavHeaderBytes)]
		if _, err := w.Write(head); err != nil {
			return err
		}
		if last < wavHeaderBytes {
			return nil
		}
		first = wavHeaderBytes
	}
	offset := first - wavHeaderBytes
	frame, skip := offset/wavFrameBytes, offset%wavFrameBytes
	remaining := last + 1 - first
	at := float64(frame) / narratedRate

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	dec := decodePCM(ctx, src, at, narratedChannels)
	out, err := dec.StdoutPipe()
	if err != nil {
		return err
	}
	if err := dec.Start(); err != nil {
		return err
	}
	defer func() { cancel(); _ = dec.Wait() }()
	song := bufio.NewReaderSize(out, 1<<16)

	m := newNarrationMixer(nil, readClip)
	m.frame = frame
	var seen linesSeen
	buf := make([]byte, narratedRate/10*wavFrameBytes)
	patience := streamLineWait
	for remaining > 0 {
		blockStart := float64(m.frame) / narratedRate
		asked := time.Now()
		lines, now, err := g.linesUntil(ctx, key, blockStart, blockStart+0.1, asked.Add(patience), seen)
		patience = max(patience-time.Since(asked), 0)
		if err != nil {
			return err
		}
		if now != seen {
			m.refresh(lines)
			seen = now
		}
		n, err := io.ReadFull(song, buf)
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return err
		}
		// The song shorter than it said it was: the header is already sent,
		// so the rest is silence.
		clear(buf[n:])
		m.mix(buf)
		chunk := buf[skip:]
		skip = 0
		if int64(len(chunk)) > remaining {
			chunk = chunk[:remaining]
		}
		if _, err := w.Write(chunk); err != nil {
			return err
		}
		if flusher != nil {
			flusher.Flush()
		}
		remaining -= int64(len(chunk))
	}
	return nil
}

// linesSeen is which lines a stream has: the pass and its revision.
type linesSeen struct {
	pass *narrationPass
	rev  int
}

// linesUntil waits until the pass has been through every line that starts
// in the block [from, until), and answers the lines it has — nil when they
// are still the ones `seen`. Only the block: a pass working from where the
// speaker is leaves the start for last, and a stream that waited on it sent
// 0.1s of sound in 40s. It starts a pass when there is none, moves it here
// when it is working somewhere else, and gives up waiting at `deadline`.
func (g *Gateway) linesUntil(ctx context.Context, key passKey, from, until float64, deadline time.Time, seen linesSeen) ([]narratedLine, linesSeen, error) {
	started := time.Now()
	asked := false
	for {
		g.narration.mu.Lock()
		pass := g.narration.passes[key]
		var status narrationStatus
		var now linesSeen
		ready := false
		if pass != nil {
			pass.watchedAt = time.Now()
			status, now = pass.Status, linesSeen{pass, pass.rev}
			ready = status == narrationDone || status == narrationFailed ||
				(pass.Total > 0 && spokenIn(pass.cues, from, until))
		}
		waited := time.Since(started)
		if ready || !time.Now().Before(deadline) {
			var clips []narrationClip
			if now != seen && pass != nil {
				clips = append(clips, pass.Clips...)
			}
			g.narration.mu.Unlock()
			return g.linesOf(clips), now, nil
		}
		g.narration.mu.Unlock()

		if pass == nil || status == narrationIdle || (!asked && waited > streamRetargetAfter) {
			g.startNarrationPass(context.WithoutCancel(ctx), key, math.Max(until-0.1, 0), readVideoStyle(g.mediaRoot, key.video))
			asked = true
		}
		if !sleepCtx(ctx, 150*time.Millisecond) {
			return nil, seen, ctx.Err()
		}
	}
}

// spokenIn reports whether every cue starting in [from, until) is spoken.
func spokenIn(cues []passCue, from, until float64) bool {
	for _, c := range cues {
		if c.start >= from && c.start < until && !c.spoken {
			return false
		}
	}
	return true
}

func (g *Gateway) linesOf(clips []narrationClip) []narratedLine {
	lines := make([]narratedLine, 0, len(clips))
	for _, c := range clips {
		if c.StartsAtUnixMillis != 0 || !strings.HasPrefix(c.ClipURL, "/media/") {
			continue
		}
		lines = append(lines, narratedLine{
			At: c.StartSeconds, Slot: c.DurationSeconds,
			Path: filepath.Join(g.mediaRoot, filepath.FromSlash(strings.TrimPrefix(c.ClipURL, "/media/"))),
		})
	}
	return lines
}

// audioDuration is the song's length, asked of ffprobe once per video.
func (g *Gateway) audioDuration(ctx context.Context, videoID, src string) (float64, error) {
	g.streamDurations.mu.Lock()
	known, ok := g.streamDurations.byVideo[videoID]
	g.streamDurations.mu.Unlock()
	if ok {
		return known, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_entries", "format=duration",
		"-of", "default=nw=1:nk=1", src).Output()
	if err != nil {
		return 0, fmt.Errorf("ffprobe: %w", err)
	}
	seconds, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
	if err != nil || seconds <= 0 {
		return 0, fmt.Errorf("ffprobe answered %q", strings.TrimSpace(string(raw)))
	}
	g.streamDurations.mu.Lock()
	g.streamDurations.byVideo[videoID] = seconds
	g.streamDurations.mu.Unlock()
	return seconds, nil
}
