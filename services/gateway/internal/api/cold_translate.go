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
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	ingestv1 "github.com/lucnguyen/local-youtube/gen/go/ingest/v1"
	recsysv1 "github.com/lucnguyen/local-youtube/gen/go/recsys/v1"
	"github.com/lucnguyen/local-youtube/internal/mediaroot"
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
	// Cold's own model, the hot router and key, in the sidecar's own voice —
	// and the draft's partition, the one a video nobody has chosen a style for
	// is read from (translation_style.go).
	cfg = translateConfig{BaseURL: hot.BaseURL, Model: cold.Model, APIKey: hot.APIKey}
	return cfg, narrationPartition(hot.Model)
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

// coldQueued is one video waiting for the sweep, in the order it will be taken.
type coldQueued struct {
	VideoID string `json:"videoId"`
	Title   string `json:"title"`
	Long    bool   `json:"long"`
}

// coldRegistry holds what the settings page watches: the queue, the video in
// hand and the log of those already done. In memory on purpose — like the
// narration registry, the expensive result is on disk and a restart re-scans
// cheaply.
type coldRegistry struct {
	mu       sync.Mutex
	running  bool
	current  *coldItem
	finished []coldItem
	// queue is every video that still needs a Vietnamese track, the one in hand
	// included, as of the latest scan — and the sweep scans between batches.
	queue []coldQueued
	// awaiting is how many recent subscription uploads have no caption on disk
	// yet and have not been asked for one: work the queue does not hold yet.
	awaiting int
}

func newColdRegistry() *coldRegistry {
	return &coldRegistry{}
}

func (r *coldRegistry) setQueue(q []coldQueued) {
	r.mu.Lock()
	r.queue = q
	r.mu.Unlock()
}

// knownTitles is the catalog's name for every queued video it has named, so a
// rescan between batches asks only about videos that arrived since.
func (r *coldRegistry) knownTitles() map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	known := make(map[string]string, len(r.queue))
	for _, q := range r.queue {
		if q.Title != q.VideoID {
			known[q.VideoID] = q.Title
		}
	}
	return known
}

func (r *coldRegistry) setAwaiting(n int) {
	r.mu.Lock()
	r.awaiting = n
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
	// Out of the queue at once, not at the next scan, but only when it is
	// actually done — a failed or interrupted video still needs translating.
	if state == "done" {
		kept := make([]coldQueued, 0, len(r.queue))
		for _, q := range r.queue {
			if q.VideoID != item.VideoID {
				kept = append(kept, q)
			}
		}
		r.queue = kept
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

// yield puts the video in hand down without logging it: it has not finished,
// it has stepped aside for a more urgent one and will be resumed from the cache.
func (r *coldRegistry) yield() {
	r.mu.Lock()
	r.current = nil
	r.mu.Unlock()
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
	// Queue is every video still to translate, in the order the sweep takes them.
	Queue []coldQueued `json:"queue"`
	// AwaitingCaptions counts recent subscription uploads not on disk yet.
	AwaitingCaptions int `json:"awaitingCaptions"`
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
	queue := make([]coldQueued, len(r.queue))
	copy(queue, r.queue)
	return coldStatus{Running: r.running, Current: cur, Finished: out, Queue: queue, AwaitingCaptions: r.awaiting}
}

// ---- the sweep --------------------------------------------------------------

// RunColdTranslateSweep translates every library video that still needs it, one
// at a time, for as long as the process lives, and fetches captions for new
// uploads beside it.
//
// One at a time because the local model is one GPU shared with yt-dlp and
// ffmpeg; running passes in parallel would only make each slower. A video whose
// machine track already exists is skipped by filename before any file is read.
func (g *Gateway) RunColdTranslateSweep(ctx context.Context) {
	go g.runColdPrefetch(ctx)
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

// coldTranslateSweepOnce translates the queue until nothing in it is left to
// try.
//
// The queue is scanned again before every video and between every batch of one
// (runColdTranslate), so a video that arrives mid-pass is taken in its turn
// rather than after everything the pass started with — a long video used to
// hold a fresh short one back for the better part of an hour.
//
// tried holds the videos this pass has finished with, whatever the outcome; a
// video that could not be read is not offered again until the next pass, or the
// pass would spin on it. A video that stepped aside is not in it: it is resumed
// in its turn.
//
// Returns whether the translate service stayed reachable. A video that fails on
// transport stops the sweep — there is no point translating the rest against a
// service that is down — and the caller backs off before the next pass.
func (g *Gateway) coldTranslateSweepOnce(ctx context.Context) bool {
	tried := map[string]bool{}
	running := false
	defer func() {
		if running {
			g.coldTranslate.sweepRunning(false)
		}
	}()
	for {
		if ctx.Err() != nil {
			return true
		}
		// Re-read the switch between videos, so turning cold off takes effect
		// without waiting for the library to be worked through.
		if !loadColdConfig(g.coldConfigPath()).Enabled {
			return true
		}
		video, clip := g.coldRescan(ctx, tried), coldNext(g.coldClips(), tried)
		if video == "" && clip == "" {
			return true
		}
		if !running {
			g.coldTranslate.sweepRunning(true)
			running = true
		}
		// A TikTok clip after every video, being a minute's work or giving way: behind
		// them all, it would wait for a queue the prefetch keeps from ending.
		for _, next := range []string{video, clip} {
			if next == "" || ctx.Err() != nil {
				continue
			}
			reached, yielded := g.runColdTranslate(ctx, next, tried)
			if !reached {
				return false
			}
			if !yielded {
				tried[next] = true
			}
		}
	}
}

// coldRescan scans the library, publishes the queue to the settings page, and
// names the video that should be in hand now ("" when there is none).
func (g *Gateway) coldRescan(ctx context.Context, tried map[string]bool) string {
	cands := g.coldCandidates()
	ids := make([]string, len(cands))
	for i, c := range cands {
		ids[i] = c.id
	}
	titles := g.coldTitles(ctx, ids, g.coldTranslate.knownTitles())
	queue := make([]coldQueued, len(cands))
	for i, c := range cands {
		queue[i] = coldQueued{VideoID: c.id, Title: titles[c.id], Long: c.long}
	}
	g.coldTranslate.setQueue(queue)
	return coldNext(cands, tried)
}

// coldGivesWay is whether something else should be in hand by now. A clip heads
// no queue: a short one is seen through, a long one waits for every video.
func (g *Gateway) coldGivesWay(ctx context.Context, videoID string, cues []vttCue, tried map[string]bool) bool {
	if !isClipFolder(videoID) {
		return g.coldRescan(ctx, tried) != videoID
	}
	return cues[len(cues)-1].End >= coldLongClipSeconds && g.coldRescan(ctx, tried) != ""
}

// coldNext is the first video in the queue this pass has not finished with.
func coldNext(queue []coldCandidate, tried map[string]bool) string {
	for _, c := range queue {
		if !tried[c.id] {
			return c.id
		}
	}
	return ""
}

// coldLongVideoSeconds is the length above which a video waits until the shorter
// ones are done. The sweep translates one video at a time, so a long one (a
// 40-minute talk runs well over a thousand cues) translated first holds the line
// for the better part of an hour while short videos — the ones a viewer is more
// likely to open next — sit untranslated behind it. Long videos are not skipped,
// only moved to the back.
const coldLongVideoSeconds = 40 * 60

// coldLongClipSeconds is the same for a TikTok clip, which is a minute's work
// at most below it. One above it also lets every video by, between two batches.
const coldLongClipSeconds = 3 * 60

// coldCandidate is a video the sweep could translate: when its caption arrived,
// and whether it is a long video — the two facts that order the sweep.
type coldCandidate struct {
	id      string
	arrived time.Time
	long    bool
}

// coldMoreUrgent orders candidates for the sweep: short videos before long ones,
// then within each group the caption that arrived most recently comes first.
//
// Arrival is the source caption file's mtime, not the folder's: every cache
// write into a folder (cold's own batches, a viewer's hot pass) moves the
// folder's mtime, which made the video cold had just touched look like the
// newest arrival. The id breaks ties so the order is stable.
func coldMoreUrgent(a, b coldCandidate) bool {
	if a.long != b.long {
		return !a.long // a short video (long == false) is more urgent
	}
	if !a.arrived.Equal(b.arrived) {
		return a.arrived.After(b.arrived)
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

// coldCandidates lists the library's videos that still want a Vietnamese
// track, ordered for the sweep: short videos first (newest caption first), long
// ones last. The clips are not among them: the settings page's queue and the
// caption prefetch, which stops at five waiting, are the library's.
func (g *Gateway) coldCandidates() []coldCandidate {
	return g.coldFolders(func(name string) bool { return !isClipFolder(name) }, coldLongVideoSeconds)
}

// coldClips is the same of the TikTok clips.
func (g *Gateway) coldClips() []coldCandidate {
	return g.coldFolders(isClipFolder, coldLongClipSeconds)
}

func isClipFolder(name string) bool {
	_, is := mediaroot.ClipID(name)
	return is
}

// coldFolders is the folders of one kind the sweep has work in.
//
// MEDIA_ROOT can be an external disk that is not mounted (CLAUDE.md §8.1), so a
// read that fails is an empty library, not an error worth logging on every
// sweep.
func (g *Gateway) coldFolders(ofKind func(name string) bool, longFrom float64) []coldCandidate {
	entries, err := os.ReadDir(g.mediaRoot)
	if err != nil {
		return nil
	}
	wm := g.coldWatermark()
	var cands []coldCandidate
	for _, e := range entries {
		if !e.IsDir() || !ofKind(e.Name()) {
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
		src, _ := narrationSource(names)
		track := filepath.Join(g.mediaRoot, videoID, src)
		arrived := mod
		if info, err := os.Stat(track); err == nil {
			arrived = info.ModTime()
		}
		long := coldVideoSeconds(track) >= longFrom
		cands = append(cands, coldCandidate{id: videoID, arrived: arrived, long: long})
	}
	sort.Slice(cands, func(i, j int) bool { return coldMoreUrgent(cands[i], cands[j]) })
	return cands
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
// source to fetch from and no folder on disk yet, in the order given (newest
// upload first).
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

// coldMissedPageSize asks for a profile's whole Missed window in one page.
// recsys ranks the full window on every request whatever the page size, so one
// large page costs what one small page did. It was 50, and on 2026-12-03 one
// profile's 72 hours held 1,268 videos: u6KmgVaQqsM, published that morning,
// ranked 313th and was never captioned, while the settings page said all
// videos were translated.
const coldMissedPageSize = 10000

// catalogBatchLimit is the catalog's own limit on one BatchGetVideos request.
const catalogBatchLimit = 200

// catalogVideos looks the ids up in batches the catalog accepts. Best effort: a
// batch that fails leaves its videos out, and the next pass asks again.
func (g *Gateway) catalogVideos(ctx context.Context, ids []string) []*catalogv1.Video {
	var out []*catalogv1.Video
	for batch := range slices.Chunk(ids, catalogBatchLimit) {
		resp, err := g.catalog.BatchGetVideos(ctx, connect.NewRequest(&catalogv1.BatchGetVideosRequest{
			VideoIds: batch,
		}))
		if err != nil {
			g.logger.Warn("catalog batch", "ids", len(batch), "error", err)
			continue
		}
		out = append(out, resp.Msg.GetVideos()...)
	}
	return out
}

// recentSubscriptionVideos asks for the household's recent subscription uploads,
// newest first, as (id, source) pairs.
//
// Reuses the Missed set — "channels you follow posted this and nobody has
// watched it" is exactly the set worth pre-translating — but with a wider window,
// because this is a backlog sweep rather than the feed's "today". A read that
// fails is no candidates, not an error: the sweep tries again next pass.
//
// Every profile's feed, not just the dev user's: a video is one file on one disk
// and its Vietnamese track is shared by all accounts (§2 is one household), so a
// new upload is worth pre-translating if anyone here follows the channel.
//
// The whole window of every feed, ordered by publication, newest first, rather
// than by the Missed ranking: the ranking puts the channels a viewer watches
// most first, and read from the top a few at a time it never reached a fresh
// upload from any other channel. A video several people follow is fetched once.
// A video the catalog gives no publication time goes last.
//
// A channel that usually speaks Vietnamese is left out: its uploads have nothing
// to translate, and on 2026-12-03 they were 1,460 of the 2,316 waiting, each a
// caption request to YouTube. Measured against the library's answered videos,
// the channel's usual language caught 597 of 669 Vietnamese videos and wrongly
// took 22 of 485 others, which stay translatable on open.
func (g *Gateway) recentSubscriptionVideos(ctx context.Context) []coldPrefetchCand {
	profilesMu.Lock()
	profiles := g.loadProfiles()
	profilesMu.Unlock()

	var ids []string
	seen := make(map[string]bool)
	feeds := 0
	for _, p := range profiles {
		if strings.TrimSpace(p.ID) == "" {
			continue
		}
		ranked, err := g.recsys.GetMissed(ctx, connect.NewRequest(&recsysv1.GetMissedRequest{
			UserId:      p.ID,
			WithinHours: coldRecentWindowHours,
			PageSize:    coldMissedPageSize,
		}))
		if err != nil {
			continue
		}
		feeds++
		for _, v := range ranked.Msg.GetVideos() {
			if id := v.GetVideoId(); id != "" && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	g.logger.Info("cold prefetch union", "profiles", feeds, "videos", len(ids))

	vids := g.catalogVideos(ctx, ids)
	speaks := g.channelLanguages(ctx, vids)
	// A missing publication time reads as 1970, so an undated video goes last.
	sort.Slice(vids, func(i, j int) bool {
		a, b := vids[i].GetPublishedAt().AsTime(), vids[j].GetPublishedAt().AsTime()
		if !a.Equal(b) {
			return a.After(b)
		}
		return vids[i].GetId() < vids[j].GetId()
	})
	out := make([]coldPrefetchCand, 0, len(vids))
	for _, v := range vids {
		if speaks[v.GetChannel().GetId()] != "vi" {
			out = append(out, coldPrefetchCand{id: v.GetId(), sourceURL: v.GetSourceUrl()})
		}
	}
	return out
}

// channelLanguages asks the catalog which language each of the videos'
// channels usually speaks. Best effort: with no answer nothing is left out.
func (g *Gateway) channelLanguages(ctx context.Context, vids []*catalogv1.Video) map[string]string {
	channels := make([]string, 0, len(vids))
	for _, v := range vids {
		if c := v.GetChannel().GetId(); c != "" {
			channels = append(channels, c)
		}
	}
	slices.Sort(channels)
	channels = slices.Compact(channels)
	if len(channels) == 0 {
		return nil
	}
	resp, err := g.catalog.ListChannelSpokenLanguages(ctx, connect.NewRequest(&catalogv1.ListChannelSpokenLanguagesRequest{
		ChannelIds: channels,
	}))
	if err != nil {
		g.logger.Warn("channel spoken languages", "channels", len(channels), "error", err)
		return nil
	}
	return resp.Msg.GetLanguages()
}

// runColdPrefetch fetches captions on its own clock, every coldSweepInterval,
// while cold is switched on.
//
// Its own loop rather than a step of the sweep: the sweep can spend an hour on
// one long video, and the trickle of new captions must not wait on it.
func (g *Gateway) runColdPrefetch(ctx context.Context) {
	ticker := time.NewTicker(coldSweepInterval)
	defer ticker.Stop()
	for {
		if loadColdConfig(g.coldConfigPath()).Enabled {
			g.coldPrefetchCaptions(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// coldPrefetchQueueTarget is how many videos the sweep should have waiting on
// disk. Captions are fetched only to top the queue up to it, so YouTube is asked
// about as fast as cold translates. On 2026-12-03, 2,315 uploads were waiting
// for captions while cold translated a few dozen videos a day: three a minute
// regardless would have been some 4,300 requests a day, most of them for
// captions read days later or never. A translate service that is down fills the
// queue, and the fetching stops with it.
const coldPrefetchQueueTarget = 5

// coldPrefetchPerHour caps the caption requests in any hour, whatever the
// queue says. A Vietnamese upload, a premiere or a video with no caption never
// joins the queue, so the queue alone does not slow the fetching: on
// 2026-12-03 four of the first six fetched were Vietnamese and the sixth was
// refused with HTTP 429. Before the whole Missed window was read, the prefetch
// averaged about seven requests an hour.
const coldPrefetchPerHour = 20

// coldPrefetchBudget is how many captions one pass may fetch, with queued
// videos already waiting for the sweep and askedLastHour requests made in the
// hour before.
func coldPrefetchBudget(queued, askedLastHour int) int {
	return max(0, min(coldPrefetchPerSweep, coldPrefetchQueueTarget-queued, coldPrefetchPerHour-askedLastHour))
}

// coldPrefetchCaptions fetches subtitles for the newest not-yet-downloaded
// subscription uploads, so the sweep has them to translate. Fire-and-forget
// per video (the ingest fetch returns at once and writes the file in the
// background); paced by coldPrefetchBudget and the per-video cooldown.
func (g *Gateway) coldPrefetchCaptions(ctx context.Context) {
	eligible := coldPrefetchPick(g.recentSubscriptionVideos(ctx), g.videoOnDisk)
	now := time.Now()
	defer func() { g.coldTranslate.setAwaiting(coldAwaitingCaptions(eligible, &g.captionsAsked, now)) }()
	budget := coldPrefetchBudget(len(g.coldCandidates()), g.captionsAsked.askedSince(now, time.Hour))
	fetched := 0
	for _, c := range eligible {
		if fetched >= budget {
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

// coldAwaitingCaptions counts the uploads still waiting for a caption: not on
// disk (eligible is already that) and not asked for within the cooldown. One
// that was asked and has no caption to give drops out until the cooldown ends,
// rather than sitting in the count for ever.
func coldAwaitingCaptions(eligible []coldPrefetchCand, asked *askedRecently, now time.Time) int {
	n := 0
	for _, c := range eligible {
		if !asked.askedWithin(c.sourceURL, now, coldPrefetchCooldown) {
			n++
		}
	}
	return n
}

// coldTitles asks the catalog for the videos' names, so the queue and the log
// read as titles rather than ids.
//
// Asked at every scan rather than once: the sweep's first pass can run before
// the catalog service has finished starting. A video the catalog does not name
// keeps its id, which is enough to recognise it by.
func (g *Gateway) coldTitles(ctx context.Context, ids []string, known map[string]string) map[string]string {
	titles := make(map[string]string, len(ids))
	var ask []string
	for _, id := range ids {
		if t, ok := known[id]; ok {
			titles[id] = t
			continue
		}
		titles[id] = id
		ask = append(ask, id)
	}
	if len(ask) == 0 {
		return titles
	}
	for _, v := range g.catalogVideos(ctx, ask) {
		if _, asked := titles[v.GetId()]; asked && v.GetTitle() != "" {
			titles[v.GetId()] = v.GetTitle()
		}
	}
	return titles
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
// and back off on an outage rather than churning the rest of the library, and
// whether the video stepped aside: between batches the queue is scanned again,
// and if another video now heads it (a newer short one, or this one taken by a
// viewer who opened it), or cold has been switched off, this one is put down
// and resumed from the cache in its turn. tried is the pass's, so the scan skips what the pass is done with.
func (g *Gateway) runColdTranslate(ctx context.Context, videoID string, tried map[string]bool) (reached, yielded bool) {
	cfg, partition := g.coldBatchConfig()
	if strings.TrimSpace(cfg.Model) == "" || strings.TrimSpace(cfg.BaseURL) == "" {
		// A missing config fails every video the same way, so treat it like an
		// outage and let the sweep back off instead of churning the library.
		g.logger.Warn("cold translate: no translation model configured")
		return false, false
	}

	cues, translate, err := g.narrationCues(videoID)
	if err != nil {
		// No folder, or a caption file that has gone — a transient race, not a
		// service problem. Left uncounted and unmarked; the next pass re-reads it.
		return true, false
	}
	if !translate || len(cues) == 0 {
		// Nothing to translate, ever: already Vietnamese, or an empty caption.
		// Marked done so the sweep does not read and re-count it every pass.
		g.markColdDone(videoID)
		return true, false
	}

	title := g.coldTitles(ctx, []string{videoID}, g.coldTranslate.knownTitles())[videoID]

	translations := map[string]string{}
	// hashed is every key already in the cache, so each batch writes the
	// browser's SHA1 keys for its own lines once and no more.
	hashed := map[string]bool{}
	if cached, err := readNarrationCache(g.mediaRoot, videoID, partition); err == nil && cached != nil {
		translations = seedTranslations(cached, cues)
		for k := range cached {
			hashed[k] = true
		}
	}

	g.coldTranslate.begin(videoID, title, len(cues))

	reached = true
	for i := 0; i < len(cues); {
		if ctx.Err() != nil {
			// A shutdown mid-video is not a failure; the next run resumes from the
			// cache this pass has already filled, batch by batch.
			g.coldTranslate.finish("skipped", "")
			return true, false
		}
		// Asked between batches, so turning cold off, or a more urgent video,
		// takes effect within a batch rather than at the end of a long video.
		if i > 0 && (!loadColdConfig(g.coldConfigPath()).Enabled || g.coldGivesWay(ctx, videoID, cues, tried)) {
			g.logger.Info("cold translate yielded", "video", videoID,
				"done", coldTranslatedCount(cues, translations), "cues", len(cues))
			g.coldTranslate.yield()
			return true, true
		}
		size := narrationBatchSize
		if i == 0 {
			size = narrationFirstBatch
		}
		end := min(i+size, len(cues))

		if err := g.translateInto(ctx, cfg, cues[i:end], cues, i, translations, nil, videoID, partition); err != nil {
			// The service did not answer. Stop here; the track is left unwritten
			// so the next sweep finds this video again and resumes from the cache.
			reached = false
			break
		}
		g.coldSaveHashed(videoID, partition, cues[i:end], translations, hashed)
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
		// The track is what the video is read in, which is the draft only if
		// nobody chose a voice for it: a chosen voice's lines are laid over the
		// draft just written, or the sweep would put the draft back over them.
		shown, _ := styleTranslations(g.mediaRoot, videoID, loadTranslateConfig(g.translateConfigPath()).Model,
			readVideoStyle(g.mediaRoot, videoID), cues)
		for text, line := range translations {
			if _, have := shown[text]; !have {
				shown[text] = line
			}
		}
		if body := machineVTT(cues, shown); len(body) > 0 {
			if _, err := writeMachineVTT(g.mediaRoot, videoID, body); err != nil {
				g.logger.Warn("cold vtt write", "video", videoID, "error", err)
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
	return reached, false
}

// coldSaveHashed writes a batch's lines into the cache keyed the way the web
// player reads it: by the SHA1 of the cue text (narration-cache.ts hashCue), not
// the raw text translateLines stores for the server's own narration pass.
//
// Batch by batch, not once at the end of a video: a viewer who opens a video the
// sweep has half done finds that half, rather than the player retranslating it
// from the start. have holds the keys already in the cache and is updated.
func (g *Gateway) coldSaveHashed(videoID, partition string, batch []vttCue, translations map[string]string, have map[string]bool) {
	fresh := map[string]string{}
	for _, c := range batch {
		key := cueHash(c.Text)
		if vi := strings.TrimSpace(translations[c.Text]); vi != "" && !have[key] {
			fresh[key] = vi
		}
	}
	if len(fresh) == 0 {
		return
	}
	if err := writeNarrationCache(g.mediaRoot, videoID, partition, fresh); err != nil {
		g.logger.Warn("cold cache write", "video", videoID, "error", err)
		return
	}
	for k := range fresh {
		have[k] = true
	}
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

// seedTranslations turns a stored cache into this video's working set, keyed
// by raw cue text, from entries written under either key scheme. The sweep,
// the narration pass and the styles' progress all read a partition this way.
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
func seedTranslations(cached map[string]string, cues []vttCue) map[string]string {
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
