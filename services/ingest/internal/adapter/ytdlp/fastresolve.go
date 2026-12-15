package ytdlp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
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
//     about the fast path. fastTripAfter such failures within fastPause, with
//     no verified fast resolve between them, pause it for fastPause, so a
//     YouTube change does not make every open pay for both.
//  3. ytdlp-fast.json in the config directory switches it off, read on every
//     resolve: {"enabled": false}. No restart.
//
// It never runs through the bot-check cooldown. A refusal of this path's
// request is not a refusal of the address (measured: the same minute, the full
// path answered), and the cooldown stops every yt-dlp call for two minutes,
// the full resolve that is about to rescue this one included. It does respect
// a cooldown already running.

// fastTripAfter failures within fastPause pause the fast path for fastPause.
const (
	fastTripAfter = 5
	fastPause     = time.Hour
)

// A visitor_data is reused for visitorMaxAge, and after a failed read of the
// home page none is asked for again for visitorRetryAfter.
const (
	visitorMaxAge     = 3 * time.Hour
	visitorRetryAfter = 5 * time.Minute
	visitorTimeout    = 5 * time.Second
	homePageMaxBytes  = 4 << 20
)

const fastSwitchFile = "ytdlp-fast.json"

// fastExtractorArgs is the single extractor-args value of the fast path.
func fastExtractorArgs(visitor string) string {
	return "youtube:player_client=visionos;player_skip=webpage,configs,js,initial_data;skip=hls;visitor_data=" + visitor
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
	// fetching is true while one caller reads the home page; the others take
	// the full resolve rather than wait on it.
	fetching bool

	failures    int
	lastFailure time.Time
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
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), visitorTimeout)
		defer cancel()
		fast.prepare(ctx, loadConfig(), proxyFor(proxycfg.Media))
	}()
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
// visitor_data. why says why not, for the log.
func (f *fastPath) prepare(ctx context.Context, cfg ytdlpConfig, proxy string) (visitor string, why string, ok bool) {
	f.mu.Lock()
	if on, reason := switchedOn(f.switchPath); !on {
		f.mu.Unlock()
		return "", reason, false
	}
	// Any of these changes what yt-dlp is asked as, and the fast path was
	// measured with none of them.
	switch {
	case cfg.cookiesFile != "":
		f.mu.Unlock()
		return "", "cookies configured", false
	case cfg.playerClient != "":
		f.mu.Unlock()
		return "", "player client configured", false
	case proxy != "":
		f.mu.Unlock()
		return "", "media proxy configured", false
	}
	now := f.now()
	switch {
	case botCheck.holds():
		f.mu.Unlock()
		return "", "bot check cooldown", false
	case now.Before(f.pausedUntil):
		f.mu.Unlock()
		return "", "paused after failures", false
	case f.visitor != "" && now.Sub(f.visitorAt) < visitorMaxAge:
		v := f.visitor
		f.mu.Unlock()
		return v, "", true
	case f.fetching:
		f.mu.Unlock()
		return "", "visitor data on its way", false
	case !f.visitorFailAt.IsZero() && now.Sub(f.visitorFailAt) < visitorRetryAfter:
		f.mu.Unlock()
		return "", "no visitor data", false
	}
	f.fetching = true
	f.mu.Unlock()

	fetchCtx, cancel := context.WithTimeout(ctx, visitorTimeout)
	v, err := f.fetch(fetchCtx)
	cancel()

	f.mu.Lock()
	defer f.mu.Unlock()
	f.fetching = false
	if err != nil || !validVisitor(v) {
		f.visitor = ""
		// A read cut short because its caller left says nothing about YouTube.
		if ctx.Err() == nil {
			f.visitorFailAt = f.now()
		}
		return "", "no visitor data", false
	}
	f.visitor, f.visitorAt, f.visitorFailAt = v, f.now(), time.Time{}
	return v, "", true
}

// failed records a fast resolve that failed where the full one then worked.
// The visitor_data goes with it: it is the one part of the request that is
// ours rather than yt-dlp's. Reports whether this failure paused the path.
func (f *fastPath) failed() (paused bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.visitor = ""
	now := f.now()
	// Failures in a row within the hour: a verified fast resolve clears the
	// count, and so does an hour without a failure, because the player's
	// path (FindTracks) never verifies and so never clears it.
	if now.Sub(f.lastFailure) >= fastPause {
		f.failures = 0
	}
	f.lastFailure = now
	f.failures++
	if f.failures >= fastTripAfter {
		f.failures = 0
		f.pausedUntil = now.Add(fastPause)
		return true
	}
	return false
}

// succeeded clears the count of failures in a row.
func (f *fastPath) succeeded() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failures = 0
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
