package ytdlp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/lucnguyen/local-youtube/services/ingest/internal/adapter/proxycfg"
)

// Resolving a stream in one request to YouTube rather than three.
//
// Opening a video that nobody has opened in the last hour and a half waits on
// ResolveTracks, and ResolveTracks waits on yt-dlp. Measured on 2026-12-15
// against the pinned 2026.08.19, over six videos run alternately: yt-dlp's own
// path took 1.58–2.95 s (median about 1.7 s), and of a typical 1.7 s, 1.0 s was
// downloading the watch page and 0.4 s two API calls whose answers this file
// never reads. The formats ResolveTracks takes all come from one of them, the
// visionOS client's player response.
//
// So the fast path asks for that response alone: the visionOS client, with the
// webpage, the player's JavaScript, the initial data and the HLS manifests
// skipped. Same six videos: 0.44–1.28 s (median about 0.5 s), the same
// heights, the same audio tracks in the same languages, every URL serving.
//
// Skipping the webpage needs a visitor_data, the identity YouTube gives a
// browser on its first visit; without one the player request is answered with
// "confirm you're not a bot". One is read from YouTube's home page and reused
// for hours, as a browser keeps its own, and dropped the moment the fast path
// fails.
//
// yt-dlp's own documentation calls skipping the webpage less stable, and the
// visionOS client is YouTube's to change. Three things keep that from ever
// being the household's problem:
//
//  1. Every fast resolve that fails is followed, in the same request, by the
//     full one it replaced. Somebody waits as long as they did before.
//  2. It is counted as a failure only when the full resolve then succeeds:
//     both failing says something about the video (removed, private), not
//     about the fast path, and so is a URL it issued that is refused within
//     fastIssuedFor. fastTripAfter such failures within fastPause pause it
//     for fastPause, so a YouTube change does not make every open pay for
//     both.
//  3. ytdlp-fast.json in the config directory switches it off, read on every
//     resolve: {"enabled": false}. No restart.
//
// It never runs through the bot-check cooldown. A refusal of this path's
// request is not a refusal of the address (measured: the same minute, the full
// path answered), and the cooldown stops every yt-dlp call for two minutes,
// the full resolve that is about to rescue this one included. Nor does it wait
// one out: the cooldown is started by the full path's refusals, a comment
// thread's most often, and measured on 2026-12-21 the fast path answered every
// open between four of them while each stopped the household's videos for two
// minutes. Failing inside a cooldown, it falls back to the full path, which the
// cooldown refuses without asking YouTube.

// fastTripAfter failures within fastPause pause the fast path for fastPause.
const (
	fastTripAfter = 5
	fastPause     = time.Hour
)

// A visitor_data is reused for visitorMaxAge, and after a failed read of the
// home page none is asked for again for visitorRetryAfter.
const (
	visitorMaxAge       = 3 * time.Hour
	visitorRefreshAhead = 15 * time.Minute
	visitorRetryAfter   = 5 * time.Minute
	visitorTimeout      = 5 * time.Second
	homePageMaxBytes    = 4 << 20
)

const fastSwitchFile = "ytdlp-fast.json"

// fastClient is the YouTube client the fast path asks as. The full path is told
// the same one (YTDLP_PLAYER_CLIENT in scripts/dev.sh).
const fastClient = "visionos"

// fastExtractorArgs is the single extractor-args value of the fast path.
func fastExtractorArgs(visitor string) string {
	return "youtube:player_client=" + fastClient + ";player_skip=webpage,configs,js,initial_data;skip=hls;visitor_data=" + visitor
}

// A visitor_data goes into an extractor-args value, where ';' and ',' are
// separators; anything outside this set is refused rather than passed on.
var visitorShape = regexp.MustCompile(`^[A-Za-z0-9%_=-]+$`)

// validVisitor reports whether v is safe to put in the extractor args. One read
// on 2026-12-15 was 450 characters.
func validVisitor(v string) bool {
	return len(v) >= 8 && len(v) <= 2048 && visitorShape.MatchString(v)
}

var visitorInPage = regexp.MustCompile(`"VISITOR_DATA":"([^"]+)"`)

// fastPath is the state of the fast resolve: its visitor_data, its failures in
// a row and its pause. One per process, like the bot-check cooldown.
type fastPath struct {
	mu sync.Mutex

	now   func() time.Time
	fetch func(ctx context.Context) (string, error)
	// switchPath is the switch file, or "" when none was configured.
	switchPath string

	visitor       string
	visitorAt     time.Time
	visitorFailAt time.Time
	// fetching is true while the home page is being read.
	fetching bool
	reading  sync.WaitGroup

	// issued holds videos whose tracks the fast path found lately, so that a
	// refusal of one of their URLs can be told apart (ResolveTracks).
	issued map[string]time.Time

	// shortAgreed holds videos whose fast ladder stopped below 720p and the
	// full resolve agreed, with when that was learned.
	shortAgreed videoMemory

	// fullOnly holds videos YouTube refused the fast path without a reason and
	// gave the full resolve. They skip the fast path, so that one of them
	// opened again and again is not taken for the fast path failing.
	fullOnly videoMemory

	failures    []time.Time
	pausedUntil time.Time
}

var fast = &fastPath{now: time.Now, fetch: fetchVisitorData}

// SetFastResolveSwitch names the directory holding ytdlp-fast.json. Called once
// at start-up by cmd/ingest; without it the fast path is on.
func SetFastResolveSwitch(configDir string) {
	fast.mu.Lock()
	defer fast.mu.Unlock()
	fast.switchPath = filepath.Join(configDir, fastSwitchFile)
}

// WarmFastResolve reads a visitor_data in the background, so the first video
// opened after a restart does not wait for YouTube's home page (about a
// second, measured 2026-12-15).
func WarmFastResolve() {
	fast.prepare(loadConfig(), proxyFor(proxycfg.Media))
}

// switchedOn reads the switch file. Absent is on. Present and unreadable is
// off: somebody wrote that file to say something, and the full resolve is the
// one known to work.
func switchedOn(path string) (bool, string) {
	if path == "" {
		return true, ""
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return true, ""
	}
	if err != nil {
		return false, "switch file unreadable"
	}
	var s struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.Unmarshal(raw, &s); err != nil || s.Enabled == nil {
		return false, "switch file not understood"
	}
	if !*s.Enabled {
		return false, "switched off"
	}
	return true, ""
}

// prepare answers whether the fast path may run now and with which
// visitor_data. why says why not, for the log. It never waits on YouTube: a
// visitor_data missing or near its age is read in the background, and the
// resolve that found it missing takes the full path.
func (f *fastPath) prepare(cfg ytdlpConfig, proxy string) (visitor string, why string, ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if on, reason := switchedOn(f.switchPath); !on {
		return "", reason, false
	}
	// Any of these changes what yt-dlp is asked as, and the fast path was
	// measured with none of them.
	switch {
	case cfg.cookiesFile != "":
		return "", "cookies configured", false
	case cfg.playerClient != "" && cfg.playerClient != fastClient:
		return "", "player client configured", false
	case proxy != "":
		return "", "media proxy configured", false
	}
	now := f.now()
	if now.Before(f.pausedUntil) {
		return "", "paused after failures", false
	}
	if f.visitor != "" && now.Sub(f.visitorAt) < visitorMaxAge {
		if now.Sub(f.visitorAt) >= visitorMaxAge-visitorRefreshAhead {
			f.refreshLocked(now)
		}
		return f.visitor, "", true
	}
	f.visitor = ""
	f.refreshLocked(now)
	return "", "no visitor data yet", false
}

// refreshLocked starts reading a visitor_data unless one read is running or
// the last one failed a moment ago. f.mu is held.
func (f *fastPath) refreshLocked(now time.Time) {
	if f.fetching || (!f.visitorFailAt.IsZero() && now.Sub(f.visitorFailAt) < visitorRetryAfter) {
		return
	}
	f.fetching = true
	f.reading.Add(1)
	go func() {
		defer f.reading.Done()
		ctx, cancel := context.WithTimeout(context.Background(), visitorTimeout)
		v, err := f.fetch(ctx)
		cancel()
		f.mu.Lock()
		defer f.mu.Unlock()
		f.fetching = false
		if err != nil || !validVisitor(v) {
			f.visitorFailAt = f.now()
			return
		}
		f.visitor, f.visitorAt, f.visitorFailAt = v, f.now(), time.Time{}
	}()
}

// failed records a fast resolve that failed where the full one then worked.
// The visitor_data goes with it: it is the one part of the request that is
// ours rather than yt-dlp's. Reports whether this failure paused the path.
func (f *fastPath) failed() (paused bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.visitor = ""
	now := f.now()
	// The failures of the last hour.
	kept := f.failures[:0]
	for _, at := range f.failures {
		if now.Sub(at) < fastPause {
			kept = append(kept, at)
		}
	}
	f.failures = append(kept, now)
	if len(f.failures) >= fastTripAfter {
		f.failures = nil
		f.pausedUntil = now.Add(fastPause)
		return true
	}
	return false
}

// scrub takes a visitor_data out of text bound for the log.
func scrub(text, visitor string) string {
	if visitor == "" {
		return text
	}
	return strings.ReplaceAll(text, visitor, "<visitor>")
}

var homePageClient = &http.Client{Timeout: visitorTimeout}

// fetchVisitorData reads the visitor_data YouTube's home page gives a new
// browser.
func fetchVisitorData(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.youtube.com/", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	resp, err := homePageClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("home page answered %d", resp.StatusCode)
	}
	page, err := io.ReadAll(io.LimitReader(resp.Body, homePageMaxBytes))
	if err != nil {
		return "", err
	}
	m := visitorInPage.FindSubmatch(page)
	if m == nil {
		return "", errors.New("no visitor data in the home page")
	}
	return string(m[1]), nil
}

func (d *Downloader) fastPath() *fastPath {
	if d.fast != nil {
		return d.fast
	}
	return fast
}

// log is the Downloader's logger, or one that discards for a Downloader built
// without one.
func (d *Downloader) log() *slog.Logger {
	if d.logger != nil {
		return d.logger
	}
	return slog.New(slog.DiscardHandler)
}

// rememberedFor is how long a video is remembered, and rememberedMax how many.
const (
	rememberedFor = 24 * time.Hour
	rememberedMax = 4096
)

// videoMemory is videos, by address, with when each was learned.
type videoMemory map[string]time.Time

func (f *fastPath) remembers(m *videoMemory, videoURL string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	at, ok := (*m)[videoURL]
	return ok && f.now().Sub(at) < rememberedFor
}

func (f *fastPath) remember(m *videoMemory, videoURL string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.now()
	if len(*m) >= rememberedMax {
		maps.DeleteFunc(*m, func(_ string, at time.Time) bool { return now.Sub(at) >= rememberedFor })
	}
	if *m == nil || len(*m) >= rememberedMax {
		*m = videoMemory{}
	}
	(*m)[videoURL] = now
}

// fastIssuedFor is how long after the fast path found a video's tracks a
// refusal of one of them is taken as the fast path's.
const fastIssuedFor = 10 * time.Minute

func (f *fastPath) markIssued(videoURL string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.now()
	if f.issued == nil {
		f.issued = map[string]time.Time{}
	}
	for k, at := range f.issued {
		if now.Sub(at) >= fastIssuedFor {
			delete(f.issued, k)
		}
	}
	f.issued[videoURL] = now
}

// takeIssued reports whether the fast path found this video's tracks within
// fastIssuedFor, and forgets it, so that one refusal counts once.
func (f *fastPath) takeIssued(videoURL string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	at, ok := f.issued[videoURL]
	delete(f.issued, videoURL)
	return ok && f.now().Sub(at) < fastIssuedFor
}
