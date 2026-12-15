package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/lucnguyen/local-youtube/services/ingest/internal/domain"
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
// own context, so the master playlist goes out without waiting for them. A
// media playlist waits only for its own track's, and only until upstream has
// answered 206 and the segment index (a few kilobytes in) has arrived: reading
// the whole megabyte first cost up to two seconds on a slow googlevideo host
// (measured 2026-12-15) for bytes the playlist does not need.

// hlsProbeBytes is the range the probe asks for. It is verify.go's range, for
// verify.go's reason: a probe must ask for what the reader will ask for.
const hlsProbeBytes = 1 << 20

const (
	hlsHeadKeep    = 10 * time.Minute
	hlsProbeWithin = 15 * time.Second
	// hlsProbeStall is how long a range waits on a probe that has stopped
	// bringing bytes before it is asked of upstream itself.
	hlsProbeStall = 500 * time.Millisecond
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

// headProbe is one read of a track's head, as it arrives. Waiters are told
// of every change by the closing of changed, which is then replaced.
type headProbe struct {
	mu          sync.Mutex
	changed     chan struct{}
	statusKnown bool // upstream has answered, with 206 or otherwise
	served      bool // it answered 206
	head        trackHead
	done        bool
	err         error
}

func newProbe() *headProbe {
	return &headProbe{changed: make(chan struct{})}
}

// update changes the probe under its lock and wakes every waiter.
func (p *headProbe) update(change func()) {
	p.mu.Lock()
	change()
	close(p.changed)
	p.changed = make(chan struct{})
	p.mu.Unlock()
}

// until waits for ready to hold, or for the probe to end, or for ctx. ready
// runs under the probe's lock.
func (p *headProbe) until(ctx context.Context, ready func() bool) error {
	for {
		p.mu.Lock()
		if ready() || p.done {
			p.mu.Unlock()
			return nil
		}
		changed := p.changed
		p.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// headStore holds one probe per track URL: running, or done and kept.
type headStore struct {
	mu     sync.Mutex
	probes map[string]*headProbe
	// read stands in for upstream in tests, answering all at once; nil
	// reads upstream as it arrives.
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
	p := newProbe()
	s.probes[url] = p
	read := s.read
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), hlsProbeWithin)
		defer cancel()
		var err error
		if read != nil {
			var head trackHead
			head, err = read(ctx, url)
			p.update(func() {
				p.statusKnown, p.served, p.head, p.err = true, err == nil, head, err
			})
		} else {
			err = streamHead(ctx, url, p)
		}
		p.update(func() { p.done, p.err = true, err })
		if err != nil {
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

// served waits until upstream has answered the probe of url, and is nil when
// it answered 206: the verification the old resolve made of every URL.
func (s *headStore) served(ctx context.Context, url string) error {
	p := s.start(url)
	if err := p.until(ctx, func() bool { return p.statusKnown }); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case p.served:
		return nil
	case p.err != nil:
		return p.err
	}
	return errors.New("probe: no answer")
}

// index waits for the probe of url to reach the track's segment index, which
// is a few kilobytes into a megabyte, and reads it.
func (s *headStore) index(ctx context.Context, url string) (domain.Track, error) {
	p := s.start(url)
	var indexed domain.Track
	var indexErr error
	err := p.until(ctx, func() bool {
		if !p.served {
			return false
		}
		indexed, indexErr = domain.IndexTrack(p.head.bytes)
		return indexErr != domain.ErrNoSegmentIndex
	})
	if err != nil {
		return domain.Track{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case !p.served && p.err == nil:
		return domain.Track{}, errors.New("probe: no answer")
	case !p.served:
		return domain.Track{}, p.err
	case indexErr == domain.ErrNoSegmentIndex && p.err != nil:
		return domain.Track{}, p.err
	case indexErr == domain.ErrNoSegmentIndex:
		return domain.Track{}, fmt.Errorf("no segment index in the first %d bytes", len(p.head.bytes))
	}
	return indexed, indexErr
}

// within answers the range start..end from the probe of url when the probe
// served and the range lies inside what it is reading, waiting for those bytes
// to arrive on the probe's connection rather than asking for them again. False
// when there is no such probe or it ended short of the range.
func (s *headStore) within(ctx context.Context, url string, start, end int64) (trackHead, bool) {
	s.mu.Lock()
	p, ok := s.probes[url]
	s.mu.Unlock()
	if !ok || end >= hlsProbeBytes {
		return trackHead{}, false
	}
	// Only while the probe keeps moving: a connection that has stalled would
	// otherwise hold the range to the probe's deadline, where a fresh request
	// answers at once.
	for {
		p.mu.Lock()
		if p.done || (p.statusKnown && (!p.served || p.head.covers(start, end))) {
			p.mu.Unlock()
			break
		}
		changed := p.changed
		p.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return trackHead{}, false
		case <-time.After(hlsProbeStall):
			return trackHead{}, false
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.served || !p.head.covers(start, end) {
		return trackHead{}, false
	}
	return p.head, true
}

var headClient = &http.Client{Timeout: hlsProbeWithin}

// streamHead asks upstream for the first hlsProbeBytes of url and hands the
// probe each piece as it arrives. Anything but 206 is a refusal, as in
// verify.go: a 200 is the whole file, which is not what was asked and not what
// the player will be given.
func streamHead(ctx context.Context, url string, p *headProbe) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", hlsProbeBytes-1))
	resp, err := headClient.Do(req)
	if err != nil {
		return fmt.Errorf("probe: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusPartialContent {
		err := fmt.Errorf("probe: %w", upstreamStatus{code: resp.StatusCode})
		p.update(func() { p.statusKnown, p.err = true, err })
		return err
	}
	size, _ := totalOf(resp.Header.Get("Content-Range"))
	contentType := resp.Header.Get("Content-Type")
	buf := make([]byte, 0, hlsProbeBytes)
	p.update(func() {
		p.statusKnown, p.served = true, true
		p.head = trackHead{bytes: buf, size: size, contentType: contentType}
	})
	body := io.LimitReader(resp.Body, hlsProbeBytes)
	piece := make([]byte, 32*1024)
	for {
		n, readErr := body.Read(piece)
		if n > 0 {
			buf = append(buf, piece[:n]...)
			head := buf
			p.update(func() { p.head.bytes = head })
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return fmt.Errorf("probe: %w", readErr)
		}
	}
}
