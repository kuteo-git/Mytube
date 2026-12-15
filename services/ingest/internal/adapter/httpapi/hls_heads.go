package httpapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// A track's first megabyte, read once and used three times.
//
// Every track URL is probed before a player is let near it, because YouTube
// issues URLs that refuse (ytdlp/verify.go has the measurement). The probe asks
// for the first megabyte, and until 2026-12-15 it threw that megabyte away; the
// media playlist then asked googlevideo for the first 64 KiB again to find the
// segment index, and the player then asked for the init segment and the first
// segments, all inside that same megabyte. Measured on a cold open, each of
// those was another 0.1–1.1 s round trip to googlevideo, one after another.
//
// So the probe keeps what it read. The media playlist is written from it, and
// a range that lies inside it is answered from memory. Kept for hlsHeadKeep,
// which is long enough for one sitting to start and short enough that a
// megabyte per track does not pile up: a ladder is up to seven tracks.
//
// Probes are started as soon as the tracks are known, all at once and on their
// own context, so the master playlist goes out without waiting for them and a
// media playlist waits only for its own track's.

// hlsProbeBytes is the range the probe asks for. It is verify.go's range, for
// verify.go's reason: a probe must ask for what the reader will ask for.
const hlsProbeBytes = 1 << 20

const (
	hlsHeadKeep    = 10 * time.Minute
	hlsProbeWithin = 15 * time.Second
)

// trackHead is the start of a track as upstream served it.
type trackHead struct {
	bytes       []byte
	size        int64 // the whole file; 0 when upstream did not say
	contentType string
}

// covers reports whether the range start..end lies inside the head.
func (h trackHead) covers(start, end int64) bool {
	return start >= 0 && end >= start && end < int64(len(h.bytes))
}

type headProbe struct {
	done chan struct{}
	head trackHead
	err  error
}

// headStore holds one probe per track URL: running, or done and kept.
type headStore struct {
	mu     sync.Mutex
	probes map[string]*headProbe
	// read stands in for upstream in tests; nil reads it.
	read func(ctx context.Context, url string) (trackHead, error)
}

// start returns the probe of url, starting one if there is none.
func (s *headStore) start(url string) *headProbe {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.probes[url]; ok {
		return p
	}
	if s.probes == nil {
		s.probes = map[string]*headProbe{}
	}
	p := &headProbe{done: make(chan struct{})}
	s.probes[url] = p
	read := s.read
	if read == nil {
		read = readHead
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), hlsProbeWithin)
		p.head, p.err = read(ctx, url)
		cancel()
		close(p.done)
		if p.err != nil {
			// A failed probe is not kept: whoever waited on it has the error,
			// and the next to ask should ask upstream again.
			s.drop(url, p)
			return
		}
		time.AfterFunc(hlsHeadKeep, func() { s.drop(url, p) })
	}()
	return p
}

func (s *headStore) drop(url string, p *headProbe) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.probes[url] == p {
		delete(s.probes, url)
	}
}

// wait is the head of url, probing it if nobody has.
func (s *headStore) wait(ctx context.Context, url string) (trackHead, error) {
	p := s.start(url)
	select {
	case <-p.done:
		return p.head, p.err
	case <-ctx.Done():
		return trackHead{}, ctx.Err()
	}
}

// ready is the head of url if a probe has already read it, without waiting.
func (s *headStore) ready(url string) (trackHead, bool) {
	s.mu.Lock()
	p, ok := s.probes[url]
	s.mu.Unlock()
	if !ok {
		return trackHead{}, false
	}
	select {
	case <-p.done:
		return p.head, p.err == nil
	default:
		return trackHead{}, false
	}
}

var headClient = &http.Client{Timeout: hlsProbeWithin}

// readHead asks upstream for the first hlsProbeBytes of url. Anything but 206
// is a refusal, as in verify.go: a 200 is the whole file, which is not what was
// asked and not what the player will be given.
func readHead(ctx context.Context, url string) (trackHead, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return trackHead{}, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", hlsProbeBytes-1))
	resp, err := headClient.Do(req)
	if err != nil {
		return trackHead{}, fmt.Errorf("probe: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusPartialContent {
		return trackHead{}, fmt.Errorf("probe: %w", upstreamStatus{code: resp.StatusCode})
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, hlsProbeBytes))
	if err != nil {
		return trackHead{}, fmt.Errorf("probe: %w", err)
	}
	size, _ := totalOf(resp.Header.Get("Content-Range"))
	return trackHead{bytes: body, size: size, contentType: resp.Header.Get("Content-Type")}, nil
}
