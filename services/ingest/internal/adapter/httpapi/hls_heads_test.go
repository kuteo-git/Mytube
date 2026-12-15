package httpapi

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lucnguyen/local-youtube/services/ingest/internal/domain"
)

// upstream serves several tracks by path, as googlevideo does, refusing the
// paths in refused, and keeps every request it was sent.
type upstream struct {
	mu      sync.Mutex
	bodies  map[string][]byte
	refused map[string]bool
	asked   []string // "path range"
	srv     *httptest.Server
}

func newUpstream(t *testing.T, bodies map[string][]byte) *upstream {
	t.Helper()
	u := &upstream{bodies: bodies, refused: map[string]bool{}}
	u.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.mu.Lock()
		u.asked = append(u.asked, r.URL.Path+" "+r.Header.Get("Range"))
		refused := u.refused[r.URL.Path]
		body, ok := u.bodies[r.URL.Path]
		u.mu.Unlock()
		if refused || !ok {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		start, end, ok := parseByteRange(r.Header.Get("Range"))
		if !ok || start >= int64(len(body)) {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		end = min(end, int64(len(body))-1)
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(body)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(body[start : end+1])
	}))
	t.Cleanup(u.srv.Close)
	return u
}

func (u *upstream) url(path string) string { return u.srv.URL + path }

func (u *upstream) refuse(path string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.refused[path] = true
}

func (u *upstream) requests(path string) []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	var out []string
	for _, a := range u.asked {
		if strings.HasPrefix(a, path+" ") {
			out = append(out, a)
		}
	}
	return out
}

// twoPaths is a resolver whose FindTracks and ResolveTracks answer with
// different URLs, as a second resolve does.
type twoPaths struct {
	mu              sync.Mutex
	found, resolved int
	first, verified domain.MediaTracks
	resolveGate     chan struct{}
}

func (r *twoPaths) ResolveRemuxURLs(context.Context, string, int32) ([]string, error) {
	return nil, nil
}

func (r *twoPaths) OpenRemux(context.Context, []string, float64, float64) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("")), nil
}

func (r *twoPaths) ProbeKeyframe(context.Context, string, float64) (float64, error) { return 0, nil }

func (r *twoPaths) FindTracks(context.Context, string, int32) (domain.MediaTracks, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.found++
	return r.first, nil
}

func (r *twoPaths) ResolveTracks(context.Context, string, int32) (domain.MediaTracks, error) {
	r.mu.Lock()
	r.resolved++
	gate := r.resolveGate
	r.mu.Unlock()
	if gate != nil {
		<-gate
	}
	return r.verified, nil
}

func (r *twoPaths) counts() (found, resolved int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.found, r.resolved
}

func twoTrackLadder(u *upstream, video, audio string) domain.MediaTracks {
	return domain.MediaTracks{
		Videos: []domain.MediaTrack{{URL: u.url(video), Codec: "avc1.4d401f", Width: 1280, Height: 720, Bitrate: 900_000}},
		Audio:  domain.MediaTrack{URL: u.url(audio), Codec: "mp4a.40.2", Bitrate: 128_000},
	}
}

func headsRig(t *testing.T) (*Handler, *upstream, *twoPaths) {
	t.Helper()
	u := newUpstream(t, map[string][]byte{
		"/v1": syntheticTrack([]uint32{1000, 2000, 3000}),
		"/a1": syntheticTrack([]uint32{500, 500, 500}),
		"/v2": syntheticTrack([]uint32{1000, 2000, 3000}),
		"/a2": syntheticTrack([]uint32{500, 500, 500}),
	})
	r := &twoPaths{first: twoTrackLadder(u, "/v1", "/a1"), verified: twoTrackLadder(u, "/v2", "/a2")}
	return NewHandler(r, fixedSource{url: "https://youtu.be/abc"}, nil, 720, discardLogger()), u, r
}

func TestTheMasterPlaylistDoesNotWaitForTheProbes(t *testing.T) {
	h, _, _ := headsRig(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	h.heads.read = func(ctx context.Context, _ string) (trackHead, error) {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return trackHead{}, ctx.Err()
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- serve(t, h, "/hls/abc/master.m3u8", "") }()
	select {
	case rec := <-done:
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "video-720.m3u8") {
			t.Fatalf("master = %d:\n%s", rec.Code, rec.Body.String())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the master playlist waited on a probe")
	}
}

func TestAMediaPlaylistIsWrittenFromTheProbesHead(t *testing.T) {
	h, u, r := headsRig(t)
	rec := serve(t, h, "/hls/abc/video-720.m3u8", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "#EXT-X-MAP") {
		t.Fatalf("playlist = %d:\n%s", rec.Code, rec.Body.String())
	}
	if got := u.requests("/v1"); len(got) != 1 || got[0] != "/v1 bytes=0-1048575" {
		t.Fatalf("upstream asked %v, want the probe's one megabyte and nothing else", got)
	}
	if found, resolved := r.counts(); found != 1 || resolved != 0 {
		t.Fatalf("found=%d resolved=%d, want 1 and 0", found, resolved)
	}
}

func TestARangeInsideTheHeadIsServedWithoutAskingUpstream(t *testing.T) {
	h, u, _ := headsRig(t)
	serve(t, h, "/hls/abc/video-720.m3u8", "")
	want := u.bodies["/v1"][100:600]

	rec := serve(t, h, "/hls/abc/video-720", "bytes=100-599")

	if rec.Code != http.StatusPartialContent || !bytes.Equal(rec.Body.Bytes(), want) {
		t.Fatalf("segment = %d, %d bytes", rec.Code, rec.Body.Len())
	}
	wantRange := fmt.Sprintf("bytes 100-599/%d", len(u.bodies["/v1"]))
	if got := rec.Header().Get("Content-Range"); got != wantRange {
		t.Errorf("content range = %q, want %q", got, wantRange)
	}
	if got := rec.Header().Get("Content-Length"); got != "500" {
		t.Errorf("content length = %q", got)
	}
	if got := rec.Header().Get("Content-Type"); got != "video/mp4" {
		t.Errorf("content type = %q", got)
	}
	if got := u.requests("/v1"); len(got) != 1 {
		t.Fatalf("upstream asked %v, want only the probe", got)
	}
}

func TestARangePastTheHeadIsAskedOfUpstream(t *testing.T) {
	big := make([]byte, hlsProbeBytes+4096)
	copy(big, syntheticTrack([]uint32{1000}))
	for i := hlsProbeBytes; i < len(big); i++ {
		big[i] = byte(i % 251)
	}
	u := newUpstream(t, map[string][]byte{"/v1": big, "/a1": syntheticTrack([]uint32{500})})
	r := &twoPaths{first: twoTrackLadder(u, "/v1", "/a1")}
	h := NewHandler(r, fixedSource{url: "https://youtu.be/abc"}, nil, 720, discardLogger())
	serve(t, h, "/hls/abc/video-720.m3u8", "")

	start, end := int64(hlsProbeBytes-10), int64(hlsProbeBytes+9)
	rec := serve(t, h, "/hls/abc/video-720", fmt.Sprintf("bytes=%d-%d", start, end))

	if rec.Code != http.StatusPartialContent || !bytes.Equal(rec.Body.Bytes(), big[start:end+1]) {
		t.Fatalf("segment = %d, %d bytes", rec.Code, rec.Body.Len())
	}
	if got := u.requests("/v1"); len(got) != 2 {
		t.Fatalf("upstream asked %v, want the probe and this range", got)
	}
}

func TestARefusedProbeResolvesAgainVerifiedAndServesTheNewURL(t *testing.T) {
	h, u, r := headsRig(t)
	u.refuse("/v1")

	rec := serve(t, h, "/hls/abc/video-720.m3u8", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "#EXT-X-MAP") {
		t.Fatalf("playlist = %d:\n%s", rec.Code, rec.Body.String())
	}
	if found, resolved := r.counts(); found != 1 || resolved != 1 {
		t.Fatalf("found=%d resolved=%d, want 1 and 1", found, resolved)
	}
	if got := u.requests("/v2"); len(got) != 1 {
		t.Fatalf("the new URL was asked %v, want its probe", got)
	}
	// The segment that follows comes from the new resolve's head.
	seg := serve(t, h, "/hls/abc/video-720", "bytes=0-99")
	if seg.Code != http.StatusPartialContent || !bytes.Equal(seg.Body.Bytes(), u.bodies["/v2"][:100]) {
		t.Fatalf("segment = %d", seg.Code)
	}
	if got := u.requests("/v1"); len(got) != 1 {
		t.Fatalf("the refused URL was asked again: %v", got)
	}
}

func TestPlaylistsRefusedTogetherShareOneResolve(t *testing.T) {
	h, u, r := headsRig(t)
	u.refuse("/v1")
	u.refuse("/a1")
	gate := make(chan struct{})
	r.mu.Lock()
	r.resolveGate = gate
	r.mu.Unlock()

	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i, name := range []string{"video-720.m3u8", "audio.m3u8"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = serve(t, h, "/hls/abc/"+name, "").Code
		}()
	}
	// Both are waiting on the one resolve, or one has not reached it yet and
	// will find the replacement in the cache: either way, one resolve.
	time.Sleep(200 * time.Millisecond)
	close(gate)
	wg.Wait()

	for i, c := range codes {
		if c != http.StatusOK {
			t.Errorf("playlist %d = %d", i, c)
		}
	}
	if _, resolved := r.counts(); resolved != 1 {
		t.Fatalf("resolved %d times, want 1", resolved)
	}
}

func TestAPlaylistRefusedTwiceIsABadGateway(t *testing.T) {
	h, u, r := headsRig(t)
	u.refuse("/v1")
	u.refuse("/v2")
	if rec := serve(t, h, "/hls/abc/video-720.m3u8", ""); rec.Code != http.StatusBadGateway {
		t.Fatalf("playlist = %d, want 502", rec.Code)
	}
	if _, resolved := r.counts(); resolved != 1 {
		t.Fatalf("resolved %d times, want 1", resolved)
	}
}

func TestASpeakerIsGivenTheAudioOnlyOnceItsProbeServed(t *testing.T) {
	h, u, r := headsRig(t)
	u.refuse("/a1")
	rec := serve(t, h, "/audio/abc", "")
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), u.bodies["/a2"]) {
		t.Fatalf("audio = %d, %d bytes", rec.Code, rec.Body.Len())
	}
	if _, resolved := r.counts(); resolved != 1 {
		t.Fatalf("resolved %d times, want 1", resolved)
	}
}

func TestAPlayerThatLeavesDuringTheProbeIsNotAnswered(t *testing.T) {
	h, _, r := headsRig(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	h.heads.read = func(ctx context.Context, _ string) (trackHead, error) {
		<-release
		return trackHead{}, nil
	}
	mux := http.NewServeMux()
	h.Routes(mux)
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, "/hls/abc/video-720.m3u8", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { mux.ServeHTTP(rec, req); close(done) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the handler kept waiting after the player left")
	}
	if _, resolved := r.counts(); resolved != 0 {
		t.Fatalf("a player leaving resolved again (%d)", resolved)
	}
}

func TestAProbeIsKeptWhenItServedAndAskedAgainWhenItDidNot(t *testing.T) {
	var mu sync.Mutex
	calls := map[string]int{}
	s := &headStore{read: func(_ context.Context, url string) (trackHead, error) {
		mu.Lock()
		defer mu.Unlock()
		calls[url]++
		if url == "bad" {
			return trackHead{}, upstreamStatus{code: http.StatusForbidden}
		}
		return trackHead{bytes: []byte("head")}, nil
	}}
	for range 3 {
		if _, err := s.wait(context.Background(), "good"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.wait(context.Background(), "bad"); err == nil {
			t.Fatal("a refused probe passed")
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if calls["good"] != 1 || calls["bad"] != 3 {
		t.Fatalf("calls = %v, want good once and bad every time", calls)
	}
}

func TestReadHeadAcceptsOnlyARange(t *testing.T) {
	for _, tc := range []struct {
		status int
		ok     bool
	}{
		{http.StatusPartialContent, true},
		{http.StatusOK, false},
		{http.StatusForbidden, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if got := r.Header.Get("Range"); got != "bytes=0-1048575" {
				t.Errorf("probe asked %q", got)
			}
			w.Header().Set("Content-Range", "bytes 0-3/9000")
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte("head"))
		}))
		head, err := readHead(context.Background(), srv.URL)
		srv.Close()
		if (err == nil) != tc.ok {
			t.Fatalf("status %d: err = %v", tc.status, err)
		}
		if tc.ok && (string(head.bytes) != "head" || head.size != 9000) {
			t.Fatalf("head = %+v", head)
		}
	}
}

func TestTracksExpireBeforeTheirURLsDo(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	at := func(d time.Duration) string {
		return fmt.Sprintf("https://rr1.googlevideo.com/videoplayback?expire=%d&id=x", now.Add(d).Unix())
	}
	tracks := func(urls ...string) domain.MediaTracks {
		t := domain.MediaTracks{Audio: domain.MediaTrack{URL: urls[0]}}
		for _, u := range urls[1:] {
			t.Videos = append(t.Videos, domain.MediaTrack{URL: u})
		}
		return t
	}
	for _, tc := range []struct {
		name   string
		tracks domain.MediaTracks
		want   time.Duration
	}{
		{"six hours, less the margin", tracks(at(6*time.Hour), at(6*time.Hour)), 6*time.Hour - hlsExpiryMargin},
		{"the earliest URL decides", tracks(at(6*time.Hour), at(4*time.Hour)), 4*time.Hour - hlsExpiryMargin},
		{"no expire is the old window", tracks("https://x.example/a", "https://x.example/v"), hlsTrackTTL},
		{"an expire already near is not believed below the floor", tracks(at(10 * time.Minute)), hlsMinTTL},
		{"an expire days away is capped", tracks(at(72 * time.Hour)), hlsMaxTTL},
		{"a garbled expire is ignored", tracks("https://x.example/a?expire=soon", at(3*time.Hour)), 3*time.Hour - hlsExpiryMargin},
	} {
		if got := tracksExpireAt(tc.tracks, now).Sub(now); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}
