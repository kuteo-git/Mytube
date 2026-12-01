package api

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	ingestv1 "github.com/lucnguyen/local-youtube/gen/go/ingest/v1"
	recsysv1 "github.com/lucnguyen/local-youtube/gen/go/recsys/v1"
)

// Cold translation: translate a video's subtitles into Vietnamese the moment it
// is in the library, rather than the first time somebody opens it.
//
// It is the same work the narration pass does — read the caption file, batch it
// to the sidecar, write the ".vi-mt.vtt" track — with the speaking half removed.
// A viewer then finds the Vietnamese track already there, and the "hot" pass
// (narration opened on a video) only ever has to fill a gap the sweep has not
// reached yet.
//
// Hot and cold share one router (omniroute) and differ only in the model: hot
// keeps its cloud combo (sub_translation), cold routes to a local, free model
// through Ollama (sub_translation_cold -> gemma2:9b). So the base URL and key
// come from the hot config and only the model is cold's own — one place to
// point the router, two models behind it.

// defaultColdModel is the omniroute combo cold translation asks for. It routes
// to a local model; see the combo of the same name in the LAN router.
const defaultColdModel = "sub_translation_cold"

// coldSweepInterval is the pause between passes over the library. A sweep with
// nothing to do is a directory read and a handful of filename checks, so this
// is short enough that a freshly downloaded video is picked up within a minute.
const coldSweepInterval = 60 * time.Second

// coldSweepBackoff is the pause after a sweep that could not reach the translate
// service, indexed by how many have failed in a row. The first entry is the
// normal interval; a persistent outage stops the sweep from churning every video
// in the library against a wall every minute (the lesson narration pregen
// recorded). A healthy sweep resets to the first entry.
var coldSweepBackoff = []time.Duration{
	coldSweepInterval,
	5 * time.Minute,
	15 * time.Minute,
}

// coldFinishedCap bounds the finished log. The sweep runs forever; without a
// cap the log would grow for the life of the process.
const coldFinishedCap = 200

// coldHotGrace is how long after a viewer's last on-open ("hot") translation of
// a video the sweep keeps its hands off it.
//
// While somebody is watching, the browser translates the video a batch at a time
// and POSTs each batch to the narration cache; the sweep reads those POSTs as
// "hot is on this one" and skips the video, so the two never grind the same
// video against the one shared model at once — the reported "cold takes over
// hot". Long enough to span the gaps between a watching session's batches (they
// arrive every half-minute or so), short enough that a closed video gets its
// cold finish promptly.
const coldHotGrace = 5 * time.Minute

// hotActivity records, per video, when a client last translated it on open, so
// the cold sweep can leave actively-watched videos to the viewer's own pass.
//
// In memory, like the two registries beside it: the signal is only meaningful
// for the minutes around a live viewing, and a restart that forgets it costs at
// most one redundant sweep of a video the cache now makes cheap anyway.
type hotActivity struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

func newHotActivity() *hotActivity { return &hotActivity{seen: map[string]time.Time{}} }

// mark records that a video was just translated on open.
func (h *hotActivity) mark(videoID string) {
	now := time.Now()
	h.mu.Lock()
	h.seen[videoID] = now
	// Keep the map from growing for the life of the process: once it is large,
	// drop entries past the grace window, which can no longer exclude anything.
	if len(h.seen) > 256 {
		for id, t := range h.seen {
			if now.Sub(t) > coldHotGrace {
				delete(h.seen, id)
			}
		}
	}
	h.mu.Unlock()
}

// activeWithin reports whether the video was translated on open within d.
func (h *hotActivity) activeWithin(videoID string, d time.Duration) bool {
	h.mu.Lock()
	t, ok := h.seen[videoID]
	h.mu.Unlock()
	return ok && time.Since(t) < d
}

// hotActive reports whether a viewer is translating this video on open right
// now — either a browser pass (a recent hot cache write) or a server narration
// pass. The sweep leaves such videos alone: cold and hot share one model, and
// running both on the same video only makes each slower while the sweep redoes
// work the viewer is already paying for.
func (g *Gateway) hotActive(videoID string) bool {
	return g.hot.activeWithin(videoID, coldHotGrace) || g.narration.active(videoID)
}

// coldTranslateConfig is cold's half of the translation settings.
//
// Only the model and the on/off switch: everything else about where a batch
// goes is the hot config's, because both go through the same router.
type coldTranslateConfig struct {
	Model   string `json:"model"`
	Enabled bool   `json:"enabled"`
}

func (g *Gateway) coldConfigPath() string {
	return filepath.Join(g.configDir, "cold-translate-config.json")
}

// loadColdConfig reads the stored cold settings, defaulting to on with the
// local combo. A saved file is taken whole — the switch is written every time,
// so a stored "off" is a real choice and not an unset field.
func loadColdConfig(path string) coldTranslateConfig {
	cfg := coldTranslateConfig{Model: defaultColdModel, Enabled: true}
	raw, err := os.ReadFile(path)
	if err != nil {
		return cfg
	}
	var saved coldTranslateConfig
	if err := json.Unmarshal(raw, &saved); err != nil {
		// A corrupt file is not a reason to stop the sweep.
		return cfg
	}
	cfg.Enabled = saved.Enabled
	if strings.TrimSpace(saved.Model) != "" {
		cfg.Model = saved.Model
	}
	return cfg
}

func saveColdConfig(path string, cfg coldTranslateConfig) error {
	blob, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return withFileLock(path, func() error {
		return writeFileAtomicMode(path, blob, 0o644)
	})
}

// coldBatchConfig is what a cold batch is sent with and where it is stored: the
// hot config's router and key under cold's own model, and the hot model's cache
// partition — the one the player reads (narration-cache.ts) — so the sweep's
// work is found already done rather than retranslated on open.
func (g *Gateway) coldBatchConfig() (cfg translateConfig, partition string) {
	hot := loadTranslateConfig(g.translateConfigPath())
	cold := loadColdConfig(g.coldConfigPath())
	// Cold's own model, the hot router and key, and the shared voice — so the
	// pre-translation reads in the same style, and the partition it fills is the
	// one the player looks in for that model-and-style.
	cfg = translateConfig{BaseURL: hot.BaseURL, Model: cold.Model, APIKey: hot.APIKey, Style: hot.Style}
	return cfg, narrationPartition(hot.Model, hot.Style)
}

// cueHash is the key the web player stores a cue's translation under: the SHA1
// of the cue text as UTF-8, hex-encoded. It must match narration-cache.ts's
// hashCue (sha1Hex over a TextEncoder().encode(text)) exactly, or the sweep's
// entries sit in the cache under keys the player never looks up.
func cueHash(text string) string {
	sum := sha1.Sum([]byte(text))
	return hex.EncodeToString(sum[:])
}

// coldDoneMarker names the file the sweep drops once a video is fully
// translated.
//
// Completion is marked by this file, not by the presence of a `.vi-mt.vtt`: the
// player writes that same track as it translates on open, often a few lines of a
// video and no more, and keying off it made the sweep skip every video a viewer
// had half-translated — exactly the ones that still needed finishing. The marker
// is the sweep's own record, written only when it has translated a whole video.
const coldDoneMarker = ".cold-translated"

// needsColdTranslate decides, from a video folder's filenames alone, whether the
// sweep should translate it.
//
// Yes when there is a non-Vietnamese caption to translate (narrationSource
// reports translate == true) and the sweep has not already finished it. A human
// Vietnamese track makes narrationSource pick it and answer translate == false,
// so "except videos with a human Vietnamese track" falls out of the same call.
// A half-written machine track does not count as done — only the marker does —
// so a video the player left part-translated is finished rather than skipped.
func needsColdTranslate(names []string) bool {
	for _, n := range names {
		if n == coldDoneMarker {
			return false
		}
	}
	source, translate := narrationSource(names)
	return source != "" && translate
}

// markColdDone records that the sweep has finished a video, so a later pass
// skips it. Best effort: MEDIA_ROOT can be an unmounted external disk, and a
// marker that failed to write only costs a re-translation that the cache makes
// cheap anyway.
func (g *Gateway) markColdDone(videoID string) {
	dir, err := safeVideoDir(g.mediaRoot, videoID)
	if err != nil {
		return
	}
	stamp := []byte(time.Now().UTC().Format(time.RFC3339) + "\n")
	if err := os.WriteFile(filepath.Join(dir, coldDoneMarker), stamp, 0o644); err != nil {
		g.logger.Warn("cold marker write", "video", videoID, "error", err)
	}
}

// coldWatermarkPath is where the grandfather cutoff is kept.
func (g *Gateway) coldWatermarkPath() string {
	return filepath.Join(g.configDir, "cold-watermark")
}

// coldWatermark is the time before which videos are left to the on-open pass.
//
// A zero time (no file) means translate the whole library; a stored unix second
// means only videos whose folder changed at or after it — "new from now".
func (g *Gateway) coldWatermark() time.Time {
	raw, err := os.ReadFile(g.coldWatermarkPath())
	if err != nil {
		return time.Time{}
	}
	secs, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(secs, 0)
}

// ---- progress registry ------------------------------------------------------

// coldItem is one video's place in the sweep: being translated now, or finished.
type coldItem struct {
	VideoID string `json:"videoId"`
	Title   string `json:"title"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	// "translating", "done", "skipped" or "failed".
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	// Unix milliseconds the item finished; 0 while it is still running.
	At int64 `json:"at"`
}

// coldRegistry holds what the settings page watches: the video in hand and the
// log of those already done. In memory on purpose — like the narration
// registry, the expensive result is on disk and a restart re-scans cheaply.
type coldRegistry struct {
	mu       sync.Mutex
	running  bool
	current  *coldItem
	finished []coldItem
	// queued is how many videos still need a Vietnamese track, as of the last
	// scan — the one being translated now included. Set at the start of a sweep
	// and counted down as videos finish, so the page shows how much is left.
	queued int
}

func newColdRegistry() *coldRegistry {
	return &coldRegistry{}
}

func (r *coldRegistry) setQueued(n int) {
	r.mu.Lock()
	r.queued = n
	r.mu.Unlock()
}

func (r *coldRegistry) sweepRunning(on bool) {
	r.mu.Lock()
	r.running = on
	if !on {
		r.current = nil
	}
	r.mu.Unlock()
}

func (r *coldRegistry) begin(videoID, title string, total int) {
	r.mu.Lock()
	r.current = &coldItem{VideoID: videoID, Title: title, Total: total, State: "translating"}
	r.mu.Unlock()
}

func (r *coldRegistry) progress(done int) {
	r.mu.Lock()
	if r.current != nil {
		r.current.Done = done
	}
	r.mu.Unlock()
}

func (r *coldRegistry) finish(state, errMsg string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.current == nil {
		return
	}
	item := *r.current
	item.State = state
	item.Error = errMsg
	item.At = time.Now().UnixMilli()
	if state == "done" {
		item.Done = item.Total
	}
	r.current = nil
	// One fewer left to do, but only when it is actually done — a failed or
	// interrupted video still needs translating and is counted again next scan.
	if state == "done" && r.queued > 0 {
		r.queued--
	}
	// One entry per video, newest first: drop any earlier attempt for the same
	// video so a failure that has since succeeded does not linger beside the
	// success (a restart that interrupts a pass writes "failed", and the retry
	// that finishes it writes "done").
	next := make([]coldItem, 0, len(r.finished)+1)
	next = append(next, item)
	for _, f := range r.finished {
		if f.VideoID != item.VideoID {
			next = append(next, f)
		}
	}
	if len(next) > coldFinishedCap {
		next = next[:coldFinishedCap]
	}
	r.finished = next
}

func (r *coldRegistry) clearFinished() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := len(r.finished)
	r.finished = nil
	return n
}

// coldStatus is the snapshot the settings page reads.
type coldStatus struct {
	Running  bool       `json:"running"`
	Current  *coldItem  `json:"current"`
	Finished []coldItem `json:"finished"`
	// Queued is how many videos still need translating, as of the last scan.
	Queued int `json:"queued"`
}

func (r *coldRegistry) snapshot() coldStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	var cur *coldItem
	if r.current != nil {
		c := *r.current
		cur = &c
	}
	out := make([]coldItem, len(r.finished))
	copy(out, r.finished)
	return coldStatus{Running: r.running, Current: cur, Finished: out, Queued: r.queued}
}

// ---- the sweep --------------------------------------------------------------

// RunColdTranslateSweep translates every library video that still needs it, one
// at a time, for as long as the process lives.
//
// One at a time because the local model is one GPU shared with yt-dlp and
// ffmpeg; running passes in parallel would only make each slower. A video whose
// machine track already exists is skipped by filename before any file is read.
func (g *Gateway) RunColdTranslateSweep(ctx context.Context) {
	backoff := 0
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		interval := coldSweepInterval
		if loadColdConfig(g.coldConfigPath()).Enabled {
			if g.coldTranslateSweepOnce(ctx) {
				backoff = 0
			} else {
				backoff = min(backoff+1, len(coldSweepBackoff)-1)
			}
			interval = coldSweepBackoff[backoff]
		} else {
			backoff = 0
		}
		if ctx.Err() != nil {
			return
		}
		timer.Reset(interval)
	}
}

// coldTranslateSweepOnce walks the library once and translates what it finds.
//
// Returns whether the translate service stayed reachable. A video that fails on
// transport stops the sweep — there is no point translating the rest against a
// service that is down — and the caller backs off before the next pass.
func (g *Gateway) coldTranslateSweepOnce(ctx context.Context) bool {
	// Pull captions for a few recent uploads that are not on disk yet, so a
	// later pass has them to translate. Done first, and even when the disk is
	// caught up, because an idle sweep is exactly when the backlog should be
	// fetched. Its own requests, independent of whether the translator is up.
	g.coldPrefetchCaptions(ctx)

	ids := g.coldCandidates()
	g.coldTranslate.setQueued(len(ids))
	if len(ids) == 0 {
		return true
	}

	g.coldTranslate.sweepRunning(true)
	defer g.coldTranslate.sweepRunning(false)

	for _, id := range ids {
		if ctx.Err() != nil {
			return true
		}
		// Re-read the switch between videos. A sweep walks thousands of videos,
		// so without this, turning cold off would not take effect until the whole
		// library had been worked through.
		if !loadColdConfig(g.coldConfigPath()).Enabled {
			return true
		}
		if !g.runColdTranslate(ctx, id) {
			return false
		}
	}
	return true
}

// coldLongVideoSeconds is the length above which a video waits until the shorter
// ones are done. The sweep translates one video at a time, so a long one (a
// 40-minute talk runs well over a thousand cues) translated first holds the line
// for the better part of an hour while short videos — the ones a viewer is more
// likely to open next — sit untranslated behind it. Long videos are not skipped,
// only moved to the back.
const coldLongVideoSeconds = 40 * 60

// coldCandidate is a video the sweep could translate: when its folder last
// changed, and whether it is a long video — the two facts that order the sweep.
type coldCandidate struct {
	id   string
	mod  time.Time
	long bool
}

// coldMoreUrgent orders candidates for the sweep: short videos before long ones,
// then within each group the more recently the folder changed comes first.
//
// A folder's mtime moves when a video is downloaded (a new video) and when a
// viewer's hot pass writes a track into it (a just-watched one), so one cheap
// filesystem fact serves both "new" and "recently watched" without asking the
// catalog per sweep. The id breaks ties so the order is stable.
func coldMoreUrgent(a, b coldCandidate) bool {
	if a.long != b.long {
		return !a.long // a short video (long == false) is more urgent
	}
	if !a.mod.Equal(b.mod) {
		return a.mod.After(b.mod)
	}
	return a.id < b.id
}

// coldVideoSeconds returns the end time of the source track's last cue, used to
// size a video for sweep ordering. It reads only the file's tail — the last cue
// sits at EOF — so a long video is not fully read every sweep. A read that fails
// sizes the video as short (0), which at worst translates it a little sooner,
// never drops it.
func coldVideoSeconds(path string) float64 {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0
	}
	const tail = 8 << 10
	if info.Size() > tail {
		if _, err := f.Seek(info.Size()-tail, io.SeekStart); err != nil {
			return 0
		}
	}
	buf, err := io.ReadAll(f)
	if err != nil {
		return 0
	}
	last := 0.0
	for _, line := range strings.Split(string(buf), "\n") {
		i := strings.Index(line, "-->")
		if i < 0 {
			continue
		}
		end := strings.TrimSpace(line[i+len("-->"):])
		// Cue settings follow the time after a space or a tab (both are legal in
		// WebVTT), e.g. "00:41:15.000\talign:start"; keep only the time.
		if sp := strings.IndexAny(end, " \t"); sp >= 0 {
			end = end[:sp]
		}
		if s := parseVTTTime(end); !math.IsNaN(s) && s > last {
			last = s
		}
	}
	return last
}

// coldCandidates lists the videos that still want a Vietnamese track, ordered
// for the sweep: short videos first (freshest among them), long ones last.
//
// MEDIA_ROOT can be an external disk that is not mounted (CLAUDE.md §8.1), so a
// read that fails is an empty library, not an error worth logging on every
// sweep.
func (g *Gateway) coldCandidates() []string {
	entries, err := os.ReadDir(g.mediaRoot)
	if err != nil {
		return nil
	}
	wm := g.coldWatermark()
	var cands []coldCandidate
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		videoID := e.Name()
		mod := time.Time{}
		if info, err := e.Info(); err == nil {
			mod = info.ModTime()
		}
		// Grandfathered: a watermark means only videos whose folder changed at or
		// after it — a new download, or a just-watched one — are translated. The
		// library that was already there when cold was switched to new-only is
		// left for the on-open pass. Checked before the folder is read, so an old
		// video costs one mtime, not a directory listing.
		if !wm.IsZero() && mod.Before(wm) {
			continue
		}
		files, err := os.ReadDir(filepath.Join(g.mediaRoot, videoID))
		if err != nil {
			continue
		}
		names := make([]string, 0, len(files))
		for _, f := range files {
			if !f.IsDir() {
				names = append(names, f.Name())
			}
		}
		if !needsColdTranslate(names) {
			continue
		}
		// Leave a video alone while a viewer is translating it on open. Without
		// this the hot cache write bumps the folder's mtime to "now", which makes
		// the just-opened video the freshest candidate and sends the sweep onto
		// the one video hot is already working — and, behind it, starves the
		// genuinely-new downloads it is meant to be getting ahead of.
		if g.hotActive(videoID) {
			continue
		}
		long := false
		if src, _ := narrationSource(names); src != "" {
			long = coldVideoSeconds(filepath.Join(g.mediaRoot, videoID, src)) >= coldLongVideoSeconds
		}
		cands = append(cands, coldCandidate{id: videoID, mod: mod, long: long})
	}
	sort.Slice(cands, func(i, j int) bool { return coldMoreUrgent(cands[i], cands[j]) })
	ids := make([]string, len(cands))
	for i, c := range cands {
		ids[i] = c.id
	}
	return ids
}

// ---- caption prefetch: give the sweep something to translate ----------------
//
// A video is only ever on disk because somebody played it — the download runs on
// play. So without this the sweep could translate only videos that had already
// been opened, and the backlog a viewer has not reached (new uploads from the
// channels they follow) sat in the catalogue untranslated until the day each one
// was opened. The prefetch closes that gap: it fetches the *subtitles* — not the
// video — for recent subscription uploads that are not on disk, using the very
// fetch a viewer's open triggers (ingest FetchSubtitles, so the ForCaptions
// proxy applies exactly as it does then). Once a caption file lands, the ordinary
// disk sweep finds the video and translates it like any other.

// coldPrefetchPerSweep caps how many captions are fetched in one pass. Each is a
// request to YouTube, and a scan that turns up a run of new uploads must trickle
// them rather than fire a burst that draws the "confirm you're not a bot" block
// the subscription backfill paid to learn about.
const coldPrefetchPerSweep = 3

// coldRecentWindowHours is how far back a "new" upload counts. Wider than the
// Missed feed's day because the sweep is catching up a backlog a few at a time,
// not answering "what is new today".
const coldRecentWindowHours = 72

// coldPrefetchCooldown keeps a video from being re-fetched every pass. The
// on-disk check already drops any whose caption has arrived; this bounds the
// re-asking of one that has no caption to fetch at all.
const coldPrefetchCooldown = 6 * time.Hour

// coldPrefetchCand is a video the sweep might fetch captions for.
type coldPrefetchCand struct {
	id        string
	sourceURL string
}

// coldPrefetchPick keeps the videos worth fetching captions for: those with a
// source to fetch from and no folder on disk yet, in the order given (the
// ranking's, newest/most-worth first).
func coldPrefetchPick(cands []coldPrefetchCand, onDisk func(string) bool) []coldPrefetchCand {
	out := make([]coldPrefetchCand, 0, len(cands))
	for _, c := range cands {
		if strings.TrimSpace(c.sourceURL) == "" || onDisk(c.id) {
			continue
		}
		out = append(out, c)
	}
	return out
}

// videoOnDisk reports whether the video has a folder in MEDIA_ROOT — its caption
// already fetched, or the whole thing downloaded. Either way the prefetch has
// nothing to do.
func (g *Gateway) videoOnDisk(videoID string) bool {
	dir, err := safeVideoDir(g.mediaRoot, videoID)
	if err != nil {
		return false
	}
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}

// recentSubscriptionVideos asks for the household's recent subscription uploads,
// newest first, as (id, source) pairs.
//
// Reuses the Missed ranking — "channels you follow posted this and nobody has
// watched it" is exactly the set worth pre-translating — but with a wider window,
// because this is a backlog sweep rather than the feed's "today". A read that
// fails is no candidates, not an error: the sweep tries again next pass.
//
// Every profile's feed, not just the dev user's: a video is one file on one disk
// and its Vietnamese track is shared by all accounts (§2 is one household), so a
// new upload is worth pre-translating if anyone here follows the channel.
//
// The feeds are interleaved round-robin — each account's freshest, then each
// account's second, and so on — not concatenated, so no one account's backlog
// crowds the others out of the per-sweep prefetch budget. First-seen wins, so a
// video several people follow is fetched once, at its earliest position.
func (g *Gateway) recentSubscriptionVideos(ctx context.Context) []coldPrefetchCand {
	profilesMu.Lock()
	profiles := g.loadProfiles()
	profilesMu.Unlock()

	feeds := make([][]string, 0, len(profiles))
	for _, p := range profiles {
		if strings.TrimSpace(p.ID) == "" {
			continue
		}
		ranked, err := g.recsys.GetMissed(ctx, connect.NewRequest(&recsysv1.GetMissedRequest{
			UserId:      p.ID,
			WithinHours: coldRecentWindowHours,
			PageSize:    50,
		}))
		if err != nil {
			continue
		}
		feed := make([]string, 0, len(ranked.Msg.GetVideos()))
		for _, v := range ranked.Msg.GetVideos() {
			if id := v.GetVideoId(); id != "" {
				feed = append(feed, id)
			}
		}
		feeds = append(feeds, feed)
	}

	var ids []string
	seen := make(map[string]bool)
	for col := 0; ; col++ {
		drained := true
		for _, feed := range feeds {
			if col >= len(feed) {
				continue
			}
			drained = false
			if id := feed[col]; !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
		if drained {
			break
		}
	}
	if len(ids) == 0 {
		return nil
	}
	g.logger.Info("cold prefetch union", "profiles", len(feeds), "videos", len(ids))
	vids, err := g.catalog.BatchGetVideos(ctx, connect.NewRequest(&catalogv1.BatchGetVideosRequest{
		VideoIds: ids,
	}))
	if err != nil {
		return nil
	}
	src := make(map[string]string, len(vids.Msg.GetVideos()))
	for _, v := range vids.Msg.GetVideos() {
		src[v.GetId()] = v.GetSourceUrl()
	}
	// The ranking's order, not the batch's: newest first is what a backlog sweep
	// wants to reach before the viewer does.
	out := make([]coldPrefetchCand, 0, len(ids))
	for _, id := range ids {
		out = append(out, coldPrefetchCand{id: id, sourceURL: src[id]})
	}
	return out
}

// coldPrefetchCaptions fetches subtitles for a few recent, not-yet-downloaded
// subscription uploads, so the next sweep has them to translate. Fire-and-forget
// per video (the ingest fetch returns at once and writes the file in the
// background); trickled by coldPrefetchPerSweep and the per-video cooldown.
func (g *Gateway) coldPrefetchCaptions(ctx context.Context) {
	eligible := coldPrefetchPick(g.recentSubscriptionVideos(ctx), g.videoOnDisk)
	now := time.Now()
	fetched := 0
	for _, c := range eligible {
		if fetched >= coldPrefetchPerSweep {
			return
		}
		if !g.captionsAsked.claimFor(c.sourceURL, now, coldPrefetchCooldown) {
			continue
		}
		if _, err := g.ingest.FetchSubtitles(ctx, connect.NewRequest(&ingestv1.FetchSubtitlesRequest{
			Url: c.sourceURL,
		})); err != nil {
			g.logger.Warn("cold prefetch subtitles", "video", c.id, "error", err)
			continue
		}
		g.logger.Info("cold prefetch subtitles", "video", c.id)
		fetched++
	}
}

// coldTitle asks the catalog for a video's name, so the log reads as a title
// rather than an id.
//
// Asked per video, when the video's turn comes, rather than for the whole sweep
// up front: the sweep's first pass can run before the catalog service has
// finished starting, and a lookup that failed for the batch would leave every
// video in that pass titled by its id. By its turn the catalog is up. A lookup
// that still fails leaves the id, which is enough to recognise it by.
func (g *Gateway) coldTitle(ctx context.Context, videoID string) string {
	resp, err := g.catalog.BatchGetVideos(ctx, connect.NewRequest(&catalogv1.BatchGetVideosRequest{
		VideoIds: []string{videoID},
	}))
	if err != nil {
		return videoID
	}
	for _, v := range resp.Msg.GetVideos() {
		if v.GetId() == videoID && v.GetTitle() != "" {
			return v.GetTitle()
		}
	}
	return videoID
}

// runColdTranslate translates one video's subtitles and writes the track.
//
// The speaking half of the narration pass is gone; what is left is read, batch,
// write. It stores into the *hot* model's partition — the one the player reads
// when a video is opened (`web/.../narration-cache.ts`) — so a video the sweep
// has translated is found already done rather than retranslated from scratch.
// Cold generates the lines cheaply with its own model; where they are kept is
// what the viewer's client actually looks at, so that is the hot partition. A
// cue the player already translated is kept and only the gaps are filled.
// Returns whether the translate service stayed reachable, so the sweep can stop
// and back off on an outage rather than churning the rest of the library.
func (g *Gateway) runColdTranslate(ctx context.Context, videoID string) bool {
	cfg, partition := g.coldBatchConfig()
	if strings.TrimSpace(cfg.Model) == "" || strings.TrimSpace(cfg.BaseURL) == "" {
		// A missing config fails every video the same way, so treat it like an
		// outage and let the sweep back off instead of churning the library.
		g.logger.Warn("cold translate: no translation model configured")
		return false
	}

	cues, translate, err := g.narrationCues(videoID)
	if err != nil {
		// No folder, or a caption file that has gone — a transient race, not a
		// service problem. Left uncounted and unmarked; the next scan re-reads it.
		return true
	}
	if !translate || len(cues) == 0 {
		// Nothing to translate, ever: already Vietnamese, or an empty caption.
		// Marked done so the sweep does not read and re-count it every pass.
		g.markColdDone(videoID)
		return true
	}

	title := g.coldTitle(ctx, videoID)

	translations := map[string]string{}
	if cached, err := readNarrationCache(g.mediaRoot, videoID, partition); err == nil && cached != nil {
		translations = coldSeedTranslations(cached, cues)
	}

	g.coldTranslate.begin(videoID, title, len(cues))

	reached := true
	for i := 0; i < len(cues); {
		if ctx.Err() != nil {
			// A shutdown mid-video is not a failure; the next run resumes from the
			// cache this pass has already filled, batch by batch.
			g.coldTranslate.finish("skipped", "")
			return true
		}
		size := narrationBatchSize
		if i == 0 {
			size = narrationFirstBatch
		}
		end := min(i+size, len(cues))

		if err := g.translateInto(ctx, cfg, cues[i:end], cues, i, translations, videoID, partition); err != nil {
			// The service did not answer. Stop here; the track is left unwritten
			// so the next sweep finds this video again and resumes from the cache.
			reached = false
			break
		}
		g.coldTranslate.progress(coldTranslatedCount(cues, translations))
		i = end
	}

	// The track and the done-marker are written only on a pass that reached the
	// service and got at least one line back. Without the marker the next sweep
	// finds this video again (needsColdTranslate keys off the marker, not the
	// track) and resumes from the cache, which is what makes a transient outage
	// retryable. Cues the model returned blank are its final word, omitted by
	// machineVTT, and do not hold the marker back.
	done := coldTranslatedCount(cues, translations)
	state, writeTrack := coldOutcome(reached, done)
	if writeTrack {
		if body := machineVTT(cues, translations); len(body) > 0 {
			if _, err := writeMachineVTT(g.mediaRoot, videoID, body); err != nil {
				g.logger.Warn("cold vtt write", "video", videoID, "error", err)
			}
		}
		// Write the cache again keyed the way the web player reads it: by the
		// SHA1 of the cue text (narration-cache.ts hashCue), not the raw text
		// translateLines stores for the server's own narration pass. Without this
		// the player never finds the sweep's work and retranslates the video from
		// scratch on open.
		hashed := make(map[string]string, len(cues))
		for _, c := range cues {
			if vi := strings.TrimSpace(translations[c.Text]); vi != "" {
				hashed[cueHash(c.Text)] = vi
			}
		}
		if len(hashed) > 0 {
			if err := writeNarrationCache(g.mediaRoot, videoID, partition, hashed); err != nil {
				g.logger.Warn("cold cache write", "video", videoID, "error", err)
			}
		}
		g.markColdDone(videoID)
	}
	errMsg := ""
	if !reached {
		errMsg = "translation service unreachable"
	}
	g.logger.Info("cold translate", "video", videoID, "cues", len(cues),
		"done", done, "state", state)
	g.coldTranslate.finish(state, errMsg)
	return reached
}

// coldOutcome decides how a finished pass is recorded and whether its track is
// written, from whether the translate service stayed reachable and how many of
// the video's cues came back.
//
//   - Unreachable, or nothing came back at all: no track, recorded as failed, so
//     the next sweep finds the video again and resumes from the cache.
//   - Reached with at least one line: the track is written (blank cues omitted)
//     and the pass is done, so the video drops out rather than retrying a few
//     stubborn lines for ever.
func coldOutcome(reachedService bool, done int) (state string, writeTrack bool) {
	if !reachedService || done == 0 {
		return "failed", false
	}
	return "done", true
}

// coldSeedTranslations turns a stored cache into this video's working set, keyed
// by raw cue text, from entries written under either key scheme.
//
// The partition holds translations under two historical keys: the server's own
// narration pass stores a cue under its raw text (translateLines), and the web
// player (narration-cache.ts) stores it under the SHA1 of that text (cueHash).
// Cold translates by raw text, so it reads both — a cue whose translation is
// present under either key is skipped. Without the hash branch the sweep could
// not see a thing the browser had translated and retranslated the whole video
// from scratch, which is the costly half of a sweep landing on a just-watched
// video. Narrowed to this video's cues so a longer caption file's stray lines,
// which the track and the count never look at, are not carried along.
func coldSeedTranslations(cached map[string]string, cues []vttCue) map[string]string {
	out := make(map[string]string, len(cues))
	if len(cached) == 0 {
		return out
	}
	for _, c := range cues {
		if vi := strings.TrimSpace(cached[c.Text]); vi != "" {
			out[c.Text] = vi
			continue
		}
		if vi := strings.TrimSpace(cached[cueHash(c.Text)]); vi != "" {
			out[c.Text] = vi
		}
	}
	return out
}

// coldTranslatedCount is how many of the video's cues have Vietnamese so far.
//
// Counted against the cues rather than taken as len(translations): the map can
// hold lines from a longer caption file the cache was first written against, and
// the progress bar is about this video's cues.
func coldTranslatedCount(cues []vttCue, translations map[string]string) int {
	n := 0
	for _, c := range cues {
		if strings.TrimSpace(translations[c.Text]) != "" {
			n++
		}
	}
	return n
}

// ---- handlers ---------------------------------------------------------------

func (g *Gateway) handleGetColdConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, loadColdConfig(g.coldConfigPath()))
}

func (g *Gateway) handleSaveColdConfig(w http.ResponseWriter, r *http.Request) {
	var submitted coldTranslateConfig
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&submitted); err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	cfg := loadColdConfig(g.coldConfigPath())
	cfg.Enabled = submitted.Enabled
	if strings.TrimSpace(submitted.Model) != "" {
		cfg.Model = submitted.Model
	}
	if err := saveColdConfig(g.coldConfigPath(), cfg); err != nil {
		g.logger.Warn("cold config save", "error", err)
		http.Error(w, "could not save", http.StatusServiceUnavailable)
		return
	}
	g.logger.Info("cold config saved", "model", cfg.Model, "enabled", cfg.Enabled)
	writeJSON(w, http.StatusOK, cfg)
}

func (g *Gateway) handleColdStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, g.coldTranslate.snapshot())
}

func (g *Gateway) handleColdClear(w http.ResponseWriter, _ *http.Request) {
	cleared := g.coldTranslate.clearFinished()
	writeJSON(w, http.StatusOK, map[string]any{"cleared": cleared})
}
