package ytdlp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/lrstanley/go-ytdlp"
)

const goodVisitor = "CgtBYmNEZWZHaElqSyiAgICABg%3D%3D"

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newFast(c *clock, fetch func(context.Context) (string, error)) *fastPath {
	return &fastPath{now: c.now, fetch: fetch}
}

func countingFetch(visitor string, err error) (func(context.Context) (string, error), *int) {
	n := 0
	return func(context.Context) (string, error) { n++; return visitor, err }, &n
}

func TestFastExtractorArgsAskForTheVisionOSResponseAlone(t *testing.T) {
	got := fastExtractorArgs(goodVisitor)
	want := "youtube:player_client=visionos;player_skip=webpage,configs,js,initial_data;skip=hls;visitor_data=" + goodVisitor
	if got != want {
		t.Fatalf("extractor args\n got %s\nwant %s", got, want)
	}
}

func TestTheSwitchFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, fastSwitchFile)
	for _, tc := range []struct {
		name    string
		content *string
		wantOn  bool
	}{
		{"absent is on", nil, true},
		{"enabled true is on", ptr(`{"enabled": true}`), true},
		{"enabled false is off", ptr(`{"enabled": false}`), false},
		{"not JSON is off", ptr(`enabled=false`), false},
		{"no enabled key is off", ptr(`{}`), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.Remove(path)
			if tc.content != nil {
				if err := os.WriteFile(path, []byte(*tc.content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if on, _ := switchedOn(path); on != tc.wantOn {
				t.Fatalf("on = %v, want %v", on, tc.wantOn)
			}
		})
	}
	if on, _ := switchedOn(""); !on {
		t.Fatal("no switch configured should be on")
	}
}

func TestPrepareStaysOffWhenYtdlpIsAskedAsSomebodyElse(t *testing.T) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	fetch, n := countingFetch(goodVisitor, nil)
	f := newFast(c, fetch)
	for _, tc := range []struct {
		name  string
		cfg   ytdlpConfig
		proxy string
	}{
		{"cookies", ytdlpConfig{cookiesFile: "/tmp/cookies.txt"}, ""},
		{"a player client", ytdlpConfig{playerClient: "mweb"}, ""},
		{"a media proxy", ytdlpConfig{}, "http://proxy.example:8080"},
	} {
		if _, why, ok := f.prepare(tc.cfg, tc.proxy); ok || why == "" {
			t.Errorf("%s: ok=%v why=%q, want off with a reason", tc.name, ok, why)
		}
	}
	if *n != 0 {
		t.Fatalf("home page read %d times while off, want 0", *n)
	}
}

// The live service asks as this client by name, and that must not cost every
// video its fast opening.
func TestTheFastPathsOwnClientKeepsItOn(t *testing.T) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	fetch, _ := countingFetch(goodVisitor, nil)
	f := newFast(c, fetch)
	settle(f)
	if _, why, ok := f.prepare(ytdlpConfig{playerClient: "visionos"}, ""); !ok {
		t.Fatalf("off: %q", why)
	}
}

func TestFailuresInARowPauseTheFastPathForAnHour(t *testing.T) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	fetch, _ := countingFetch(goodVisitor, nil)
	f := newFast(c, fetch)
	for i := 1; i < fastTripAfter; i++ {
		if f.failed() {
			t.Fatalf("paused after %d failures, want %d", i, fastTripAfter)
		}
	}
	if !f.failed() {
		t.Fatalf("not paused after %d failures", fastTripAfter)
	}
	if _, why, ok := f.prepare(ytdlpConfig{}, ""); ok || why != "paused after failures" {
		t.Fatalf("prepare while paused = %v %q", ok, why)
	}
	c.advance(fastPause)
	if _, ok := settle(f); !ok {
		t.Fatal("still paused after the pause")
	}
}

func TestAFailureDropsTheVisitor(t *testing.T) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	fetch, n := countingFetch(goodVisitor, nil)
	f := newFast(c, fetch)
	settle(f)
	f.failed()
	if _, _, ok := f.prepare(ytdlpConfig{}, ""); ok {
		t.Fatal("the failed visitor was used again")
	}
	f.reading.Wait()
	if *n != 2 {
		t.Fatalf("home page read %d times, want a fresh visitor after a failure", *n)
	}
}

func TestScrubTakesTheVisitorOutOfALogLine(t *testing.T) {
	got := scrub("exit code 1: ERROR visitor_data="+goodVisitor+" refused", goodVisitor)
	if got != "exit code 1: ERROR visitor_data=<visitor> refused" {
		t.Fatalf("scrub = %q", got)
	}
}

// --- ResolveTracks through both paths ---

// trackServer serves every track: 206, or 403 for paths in refused.
func trackServer(t *testing.T, refused map[string]bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if refused[r.URL.Path] {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte{0})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// infoWith is yt-dlp's answer, as JSON, naming tracks under base+prefix.
func infoWith(t *testing.T, base, prefix string) *ytdlp.ExtractedInfo {
	t.Helper()
	raw := fmt.Sprintf(`{"id":"v","formats":[
		{"url":"%[1]s/%[2]s-720","protocol":"https","vcodec":"avc1.4d401f","acodec":"none","ext":"mp4","height":720,"width":1280,"tbr":1500},
		{"url":"%[1]s/%[2]s-480","protocol":"https","vcodec":"avc1.4d401e","acodec":"none","ext":"mp4","height":480,"width":854,"tbr":800},
		{"url":"%[1]s/%[2]s-audio","protocol":"https","vcodec":"none","acodec":"mp4a.40.2","ext":"m4a","tbr":128,"language":"vi"}
	]}`, base, prefix)
	var info ytdlp.ExtractedInfo
	if err := json.Unmarshal([]byte(raw), &info); err != nil {
		t.Fatal(err)
	}
	return &info
}

type calls struct {
	mu         sync.Mutex
	fast, full int
}

func (c *calls) count(visitor string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if visitor != "" {
		c.fast++
	} else {
		c.full++
	}
}

func downloaderWith(f *fastPath, extract func(ctx context.Context, url, visitor string) (*ytdlp.ExtractedInfo, error)) *Downloader {
	return &Downloader{extractInfo: extract, fast: f}
}

func readyFast(t *testing.T) (*fastPath, *clock) {
	t.Helper()
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	fetch, _ := countingFetch(goodVisitor, nil)
	f := newFast(c, fetch)
	f.prepare(ytdlpConfig{}, "")
	f.reading.Wait()
	return f, c
}

func TestAFastResolveIsTheOnlyCallWhenItWorks(t *testing.T) {
	srv := trackServer(t, nil)
	f, _ := readyFast(t)
	var n calls
	d := downloaderWith(f, func(_ context.Context, _, visitor string) (*ytdlp.ExtractedInfo, error) {
		n.count(visitor)
		return infoWith(t, srv.URL, "fast"), nil
	})
	tracks, err := d.FindTracks(context.Background(), "https://www.youtube.com/watch?v=v", 720)
	if err != nil {
		t.Fatal(err)
	}
	if n.fast != 1 || n.full != 0 {
		t.Fatalf("calls fast=%d full=%d, want 1 and 0", n.fast, n.full)
	}
	if tracks.Audio.URL != srv.URL+"/fast-audio" || len(tracks.Videos) != 2 {
		t.Fatalf("tracks = %+v", tracks)
	}
}

func TestAFailedFastResolveIsFollowedByTheFullOneInTheSameCall(t *testing.T) {
	srv := trackServer(t, nil)
	f, _ := readyFast(t)
	var n calls
	d := downloaderWith(f, func(_ context.Context, _, visitor string) (*ytdlp.ExtractedInfo, error) {
		n.count(visitor)
		if visitor != "" {
			return nil, errors.New("Sign in to confirm you're not a bot")
		}
		return infoWith(t, srv.URL, "full"), nil
	})
	tracks, err := d.FindTracks(context.Background(), "https://www.youtube.com/watch?v=v", 720)
	if err != nil {
		t.Fatal(err)
	}
	if n.fast != 1 || n.full != 1 {
		t.Fatalf("calls fast=%d full=%d, want 1 and 1", n.fast, n.full)
	}
	if tracks.Audio.URL != srv.URL+"/full-audio" {
		t.Fatalf("audio from %s, want the full resolve's", tracks.Audio.URL)
	}
	if len(f.failures) != 1 {
		t.Fatalf("failures = %d, want 1", len(f.failures))
	}
	if botCheck.holds("") {
		t.Fatal("the fast path's bot check started the address-wide cooldown")
	}
}

// FYbbOr8ytPI, 2026-12-27: refused as visionos without its page, answered with
// it. Opened five times, it would have slowed every other video for an hour.
func TestAVideoOnlyTheFullPathIsGivenGoesStraightToIt(t *testing.T) {
	srv := trackServer(t, nil)
	f, _ := readyFast(t)
	var n calls
	d := downloaderWith(f, func(_ context.Context, _, visitor string) (*ytdlp.ExtractedInfo, error) {
		n.count(visitor)
		if visitor != "" {
			return nil, errors.New("ERROR: [youtube] FYbbOr8ytPI: This video is not available")
		}
		return infoWith(t, srv.URL, "full"), nil
	})
	for range fastTripAfter {
		settle(f)
		if _, err := d.FindTracks(context.Background(), "https://www.youtube.com/watch?v=FYbbOr8ytPI", 720); err != nil {
			t.Fatal(err)
		}
	}
	if n.fast != 1 || n.full != fastTripAfter || len(f.failures) != 1 {
		t.Fatalf("fast=%d full=%d failures=%d, want 1, %d and 1", n.fast, n.full, len(f.failures), fastTripAfter)
	}
}

func TestBothPathsFailingIsTheVideoAndNotCountedAgainstTheFastPath(t *testing.T) {
	f, _ := readyFast(t)
	d := downloaderWith(f, func(_ context.Context, _, _ string) (*ytdlp.ExtractedInfo, error) {
		return nil, errors.New("Video unavailable. This video is private")
	})
	if _, err := d.FindTracks(context.Background(), "https://www.youtube.com/watch?v=v", 720); err == nil {
		t.Fatal("a private video resolved")
	}
	if len(f.failures) != 0 {
		t.Fatalf("failures = %d, want 0: the video failed, not the fast path", len(f.failures))
	}
}

func TestFiveFastFailuresInARowStopTheFastPathBeingTried(t *testing.T) {
	srv := trackServer(t, nil)
	f, c := readyFast(t)
	var n calls
	d := downloaderWith(f, func(_ context.Context, _, visitor string) (*ytdlp.ExtractedInfo, error) {
		n.count(visitor)
		if visitor != "" {
			return nil, errors.New("no formats")
		}
		return infoWith(t, srv.URL, "full"), nil
	})
	for range fastTripAfter + 3 {
		settle(f)
		if _, err := d.FindTracks(context.Background(), "https://www.youtube.com/watch?v=v", 720); err != nil {
			t.Fatal(err)
		}
		c.advance(time.Minute)
	}
	if n.fast != fastTripAfter {
		t.Fatalf("fast tried %d times, want %d before the pause", n.fast, fastTripAfter)
	}
	if n.full != fastTripAfter+3 {
		t.Fatalf("full ran %d times, want every resolve", n.full)
	}
}

func TestTheSwitchFileKeepsEveryResolveOnTheFullPath(t *testing.T) {
	srv := trackServer(t, nil)
	f, _ := readyFast(t)
	f.switchPath = filepath.Join(t.TempDir(), fastSwitchFile)
	if err := os.WriteFile(f.switchPath, []byte(`{"enabled": false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var n calls
	d := downloaderWith(f, func(_ context.Context, _, visitor string) (*ytdlp.ExtractedInfo, error) {
		n.count(visitor)
		return infoWith(t, srv.URL, "full"), nil
	})
	if _, err := d.FindTracks(context.Background(), "https://www.youtube.com/watch?v=v", 720); err != nil {
		t.Fatal(err)
	}
	if n.fast != 0 || n.full != 1 {
		t.Fatalf("calls fast=%d full=%d, want 0 and 1", n.fast, n.full)
	}
}

// armCooldown starts the address-wide cooldown as a refused comment thread
// does, and puts it back when the test ends.
func armCooldown(t *testing.T) {
	t.Helper()
	botCheck.mu.Lock()
	saved := botCheck.until
	botCheck.until = map[string]time.Time{"": time.Now().Add(time.Minute)}
	botCheck.mu.Unlock()
	t.Cleanup(func() {
		botCheck.mu.Lock()
		botCheck.until = saved
		botCheck.mu.Unlock()
	})
}

// Measured on 2026-12-21: four comment threads refused in twenty minutes, each
// stopping every open for two, while all fifteen fast resolves asked between
// them answered on the first try.
func TestAVideoOpensByTheFastPathWhileTheCooldownHolds(t *testing.T) {
	armCooldown(t)
	srv := trackServer(t, nil)
	f, _ := readyFast(t)
	var n calls
	d := downloaderWith(f, func(_ context.Context, _, visitor string) (*ytdlp.ExtractedInfo, error) {
		n.count(visitor)
		return infoWith(t, srv.URL, "fast"), nil
	})
	tracks, err := d.FindTracks(context.Background(), "https://www.youtube.com/watch?v=v", 720)
	if err != nil {
		t.Fatalf("a video the fast path answers was refused: %v", err)
	}
	if n.fast != 1 || n.full != 0 {
		t.Fatalf("calls fast=%d full=%d, want 1 and 0", n.fast, n.full)
	}
	if tracks.Audio.URL != srv.URL+"/fast-audio" {
		t.Fatalf("audio from %s, want the fast resolve's", tracks.Audio.URL)
	}
}

func TestACancelledResolveStopsWithoutTheFullPath(t *testing.T) {
	f, _ := readyFast(t)
	ctx, cancel := context.WithCancel(context.Background())
	var n calls
	d := downloaderWith(f, func(_ context.Context, _, visitor string) (*ytdlp.ExtractedInfo, error) {
		n.count(visitor)
		cancel()
		return nil, context.Canceled
	})
	if _, err := d.FindTracks(ctx, "https://www.youtube.com/watch?v=v", 720); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want cancelled", err)
	}
	if n.full != 0 || len(f.failures) != 0 {
		t.Fatalf("full=%d failures=%d after the caller left, want 0 and 0", n.full, len(f.failures))
	}
}

func TestFailuresAnHourApartDoNotPauseTheFastPath(t *testing.T) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	fetch, _ := countingFetch(goodVisitor, nil)
	f := newFast(c, fetch)
	for range fastTripAfter * 3 {
		if f.failed() {
			t.Fatal("paused by failures spread over hours")
		}
		c.advance(fastPause)
	}
}

func TestFindTracksTakesTheFastPathAndProbesNothing(t *testing.T) {
	probes := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probes++
		w.WriteHeader(http.StatusPartialContent)
	}))
	t.Cleanup(srv.Close)
	f, _ := readyFast(t)
	var n calls
	d := downloaderWith(f, func(_ context.Context, _, visitor string) (*ytdlp.ExtractedInfo, error) {
		n.count(visitor)
		return infoWith(t, srv.URL, "fast"), nil
	})
	tracks, err := d.FindTracks(context.Background(), "https://www.youtube.com/watch?v=v", 720)
	if err != nil {
		t.Fatal(err)
	}
	if n.fast != 1 || n.full != 0 || probes != 0 {
		t.Fatalf("fast=%d full=%d probes=%d, want 1, 0 and 0", n.fast, n.full, probes)
	}
	if len(tracks.Videos) != 2 || tracks.Audio.URL == "" {
		t.Fatalf("tracks = %+v", tracks)
	}
}

func TestFindTracksFallsBackInFullAndCountsIt(t *testing.T) {
	f, _ := readyFast(t)
	var n calls
	d := downloaderWith(f, func(_ context.Context, _, visitor string) (*ytdlp.ExtractedInfo, error) {
		n.count(visitor)
		if visitor != "" {
			return nil, errors.New("This video is not available on this client")
		}
		return infoWith(t, "https://full.example", "full"), nil
	})
	tracks, err := d.FindTracks(context.Background(), "https://www.youtube.com/watch?v=v", 720)
	if err != nil {
		t.Fatal(err)
	}
	if n.fast != 1 || n.full != 1 || len(f.failures) != 1 {
		t.Fatalf("fast=%d full=%d failures=%d, want 1, 1 and 1", n.fast, n.full, len(f.failures))
	}
	if tracks.Audio.URL != "https://full.example/full-audio" {
		t.Fatalf("audio = %s", tracks.Audio.URL)
	}
}

// infoUpTo is yt-dlp's answer with one video track at each of heights.
func infoUpTo(t *testing.T, base, prefix string, heights ...int) *ytdlp.ExtractedInfo {
	t.Helper()
	formats := fmt.Sprintf(`{"url":"%s/%s-audio","protocol":"https","vcodec":"none","acodec":"mp4a.40.2","ext":"m4a","tbr":128,"language":"vi"}`, base, prefix)
	for _, h := range heights {
		formats += fmt.Sprintf(`,{"url":"%s/%s-%d","protocol":"https","vcodec":"avc1.4d401f","acodec":"none","ext":"mp4","height":%d,"width":%d,"tbr":%d}`,
			base, prefix, h, h, h*16/9, h*2)
	}
	var info ytdlp.ExtractedInfo
	if err := json.Unmarshal([]byte(`{"id":"v","formats":[`+formats+`]}`), &info); err != nil {
		t.Fatal(err)
	}
	return &info
}

func TestAFastLadderShortOfHDIsCheckedAgainstTheFullOne(t *testing.T) {
	for _, tc := range []struct {
		name         string
		fast, full   []int
		wantTop      int
		wantFailures int
	}{
		{"the full one is taller", []int{480, 360}, []int{1080, 720, 480}, 1080, 1},
		{"an old upload is short on both", []int{480, 360}, []int{480, 360}, 480, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _ := readyFast(t)
			var n calls
			d := downloaderWith(f, func(_ context.Context, _, visitor string) (*ytdlp.ExtractedInfo, error) {
				n.count(visitor)
				if visitor != "" {
					return infoUpTo(t, "https://x.example", "fast", tc.fast...), nil
				}
				return infoUpTo(t, "https://x.example", "full", tc.full...), nil
			})
			tracks, err := d.FindTracks(context.Background(), "https://www.youtube.com/watch?v=v", 1080)
			if err != nil {
				t.Fatal(err)
			}
			if got := tracks.Best().Height; got != tc.wantTop {
				t.Fatalf("top = %d, want %d", got, tc.wantTop)
			}
			if n.fast != 1 || n.full != 1 || len(f.failures) != tc.wantFailures {
				t.Fatalf("fast=%d full=%d failures=%d, want 1, 1, %d", n.fast, n.full, len(f.failures), tc.wantFailures)
			}
		})
	}
}

func TestAFastLadderUnderAPhonesCapIsNotCheckedAgain(t *testing.T) {
	f, _ := readyFast(t)
	var n calls
	d := downloaderWith(f, func(_ context.Context, _, visitor string) (*ytdlp.ExtractedInfo, error) {
		n.count(visitor)
		return infoUpTo(t, "https://x.example", "fast", 480, 360), nil
	})
	if _, err := d.FindTracks(context.Background(), "https://www.youtube.com/watch?v=v", 480); err != nil {
		t.Fatal(err)
	}
	if n.full != 0 {
		t.Fatalf("full ran %d times under a 480 cap", n.full)
	}
}

// settle runs prepare and waits for any home page read it started.
func settle(f *fastPath) (string, bool) {
	f.prepare(ytdlpConfig{}, "")
	f.reading.Wait()
	v, _, ok := f.prepare(ytdlpConfig{}, "")
	return v, ok
}

func TestTheFirstResolveTakesTheFullPathWhileTheVisitorIsRead(t *testing.T) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	fetch, n := countingFetch(goodVisitor, nil)
	f := newFast(c, fetch)
	if _, why, ok := f.prepare(ytdlpConfig{}, ""); ok || why == "" {
		t.Fatalf("ok=%v why=%q before any visitor was read", ok, why)
	}
	f.reading.Wait()
	if v, _, ok := f.prepare(ytdlpConfig{}, ""); !ok || v != goodVisitor {
		t.Fatalf("prepare after the read = %q %v", v, ok)
	}
	if *n != 1 {
		t.Fatalf("home page read %d times, want 1", *n)
	}
}

func TestAVisitorIsReadAgainBeforeItIsOldWithoutAnyoneWaiting(t *testing.T) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	fetch, n := countingFetch(goodVisitor, nil)
	f := newFast(c, fetch)
	settle(f)
	c.advance(visitorMaxAge - visitorRefreshAhead - time.Minute)
	if _, _, ok := f.prepare(ytdlpConfig{}, ""); !ok {
		t.Fatal("a young visitor was not used")
	}
	f.reading.Wait()
	if *n != 1 {
		t.Fatalf("home page read %d times while young, want 1", *n)
	}
	c.advance(2 * time.Minute)
	if _, _, ok := f.prepare(ytdlpConfig{}, ""); !ok {
		t.Fatal("a visitor near its age was not used while the next was read")
	}
	f.reading.Wait()
	if *n != 2 {
		t.Fatalf("home page read %d times near the age, want 2", *n)
	}
	c.advance(visitorMaxAge - time.Minute)
	if _, _, ok := f.prepare(ytdlpConfig{}, ""); !ok {
		t.Fatal("the refreshed visitor was not used")
	}
}

func TestAFailedHomePageIsNotAskedAgainAtOnce(t *testing.T) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	fetch, n := countingFetch("", errors.New("timeout"))
	f := newFast(c, fetch)
	for range 3 {
		if _, ok := settle(f); ok {
			t.Fatal("prepare ok without a visitor")
		}
	}
	if *n != 1 {
		t.Fatalf("home page read %d times inside the retry window, want 1", *n)
	}
	c.advance(visitorRetryAfter)
	settle(f)
	if *n != 2 {
		t.Fatalf("home page read %d times after the window, want 2", *n)
	}
}

func TestAVisitorThatWouldBreakTheExtractorArgsIsRefused(t *testing.T) {
	for _, bad := range []string{"abc;def,ghi", "short", "has space in it", "quo\"te12345"} {
		c := &clock{t: time.Unix(1_800_000_000, 0)}
		fetch, _ := countingFetch(bad, nil)
		f := newFast(c, fetch)
		if v, ok := settle(f); ok {
			t.Errorf("visitor %q accepted as %q", bad, v)
		}
	}
}

func TestPrepareNeverWaitsOnTheHomePage(t *testing.T) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	release := make(chan struct{})
	calls := 0
	var mu sync.Mutex
	f := newFast(c, func(context.Context) (string, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		<-release
		return goodVisitor, nil
	})
	done := make(chan struct{})
	go func() {
		for range 5 {
			f.prepare(ytdlpConfig{}, "")
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("prepare waited on the home page")
	}
	close(release)
	f.reading.Wait()
	mu.Lock()
	defer mu.Unlock()
	if calls != 1 {
		t.Fatalf("home page read %d times at once, want 1", calls)
	}
}

func TestAnAgreedShortLadderIsNotCheckedAgain(t *testing.T) {
	f, _ := readyFast(t)
	var n calls
	d := downloaderWith(f, func(_ context.Context, _, visitor string) (*ytdlp.ExtractedInfo, error) {
		n.count(visitor)
		return infoUpTo(t, "https://x.example", "p", 480, 360), nil
	})
	for range 3 {
		if _, err := d.FindTracks(context.Background(), "https://www.youtube.com/watch?v=old", 1080); err != nil {
			t.Fatal(err)
		}
	}
	if n.fast != 3 || n.full != 1 {
		t.Fatalf("fast=%d full=%d, want 3 and 1", n.fast, n.full)
	}
}

func TestOnlyFailuresWithinTheHourPause(t *testing.T) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	fetch, _ := countingFetch(goodVisitor, nil)
	f := newFast(c, fetch)
	for i := range 3 * fastTripAfter {
		if f.failed() {
			t.Fatalf("paused at failure %d though they were 59 minutes apart", i+1)
		}
		c.advance(59 * time.Minute)
	}
	for i := 1; i < fastTripAfter; i++ {
		c.advance(10 * time.Minute)
		if f.failed() {
			t.Fatalf("paused at %d failures within the hour", i+1)
		}
	}
}

func TestResolveTracksIsTheFullPathVerified(t *testing.T) {
	srv := trackServer(t, nil)
	f, _ := readyFast(t)
	var n calls
	d := downloaderWith(f, func(_ context.Context, _, visitor string) (*ytdlp.ExtractedInfo, error) {
		n.count(visitor)
		return infoWith(t, srv.URL, "full"), nil
	})
	tracks, err := d.ResolveTracks(context.Background(), "https://www.youtube.com/watch?v=v", 720)
	if err != nil {
		t.Fatal(err)
	}
	if n.fast != 0 || n.full != 1 || tracks.Audio.URL != srv.URL+"/full-audio" {
		t.Fatalf("fast=%d full=%d audio=%s, want the full path alone", n.fast, n.full, tracks.Audio.URL)
	}
}

func TestARefusalOfAURLTheFastPathJustIssuedCountsOnce(t *testing.T) {
	srv := trackServer(t, nil)
	f, c := readyFast(t)
	d := downloaderWith(f, func(_ context.Context, _, visitor string) (*ytdlp.ExtractedInfo, error) {
		return infoWith(t, srv.URL, "x"), nil
	})
	const video = "https://www.youtube.com/watch?v=v"
	if _, err := d.FindTracks(context.Background(), video, 720); err != nil {
		t.Fatal(err)
	}
	c.advance(time.Minute)
	for range 2 {
		if _, err := d.ResolveTracks(context.Background(), video, 720); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(f.failures); got != 1 {
		t.Fatalf("failures = %d, want 1", got)
	}
}

func TestARefusalLongAfterTheFastPathIsNotItsFault(t *testing.T) {
	srv := trackServer(t, nil)
	f, c := readyFast(t)
	d := downloaderWith(f, func(_ context.Context, _, visitor string) (*ytdlp.ExtractedInfo, error) {
		return infoWith(t, srv.URL, "x"), nil
	})
	const video = "https://www.youtube.com/watch?v=v"
	if _, err := d.FindTracks(context.Background(), video, 720); err != nil {
		t.Fatal(err)
	}
	c.advance(fastIssuedFor)
	if _, err := d.ResolveTracks(context.Background(), video, 720); err != nil {
		t.Fatal(err)
	}
	if got := len(f.failures); got != 0 {
		t.Fatalf("failures = %d, want 0 for a URL that had time to expire", got)
	}
}
