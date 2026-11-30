package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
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

// coldFinishedCap bounds the finished log. The sweep runs forever; without a
// cap the log would grow for the life of the process.
const coldFinishedCap = 200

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

// coldBatchConfig is the translateConfig a cold batch is sent with: the hot
// config's router and key, under cold's own model.
func (g *Gateway) coldBatchConfig() translateConfig {
	hot := loadTranslateConfig(g.translateConfigPath())
	cold := loadColdConfig(g.coldConfigPath())
	return translateConfig{BaseURL: hot.BaseURL, Model: cold.Model, APIKey: hot.APIKey}
}

// needsColdTranslate decides, from a video folder's filenames alone, whether the
// sweep should translate it.
//
// Yes only when there is a non-Vietnamese caption to translate (narrationSource
// reports translate == true) and no machine track has been written yet. A human
// Vietnamese track makes narrationSource pick it and answer translate == false,
// so "except videos with a human Vietnamese track" falls out of the same call
// rather than being a second rule that could disagree with it.
func needsColdTranslate(names []string) bool {
	for _, n := range names {
		if strings.HasSuffix(n, machineVTTSuffix) {
			return false
		}
	}
	source, translate := narrationSource(names)
	return source != "" && translate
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
}

func newColdRegistry() *coldRegistry {
	return &coldRegistry{}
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
	// Most recent first, and bounded.
	r.finished = append([]coldItem{item}, r.finished...)
	if len(r.finished) > coldFinishedCap {
		r.finished = r.finished[:coldFinishedCap]
	}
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
	return coldStatus{Running: r.running, Current: cur, Finished: out}
}

// ---- the sweep --------------------------------------------------------------

// RunColdTranslateSweep translates every library video that still needs it, one
// at a time, for as long as the process lives.
//
// One at a time because the local model is one GPU shared with yt-dlp and
// ffmpeg; running passes in parallel would only make each slower. A video whose
// machine track already exists is skipped by filename before any file is read.
func (g *Gateway) RunColdTranslateSweep(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		if loadColdConfig(g.coldConfigPath()).Enabled {
			g.coldTranslateSweepOnce(ctx)
		}
		if ctx.Err() != nil {
			return
		}
		timer.Reset(coldSweepInterval)
	}
}

// coldTranslateSweepOnce walks the library once and translates what it finds.
func (g *Gateway) coldTranslateSweepOnce(ctx context.Context) {
	ids := g.coldCandidates()
	if len(ids) == 0 {
		return
	}

	g.coldTranslate.sweepRunning(true)
	defer g.coldTranslate.sweepRunning(false)

	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		g.runColdTranslate(ctx, id)
	}
}

// coldCandidates lists the videos that still want a Vietnamese track.
//
// MEDIA_ROOT can be an external disk that is not mounted (CLAUDE.md §8.1), so a
// read that fails is an empty library, not an error worth logging on every
// sweep.
func (g *Gateway) coldCandidates() []string {
	entries, err := os.ReadDir(g.mediaRoot)
	if err != nil {
		return nil
	}
	var ids []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		videoID := e.Name()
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
		if needsColdTranslate(names) {
			ids = append(ids, videoID)
		}
	}
	sort.Strings(ids)
	return ids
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
// write. The translation cache partition is cold's own model, kept apart from
// the hot pass's so neither reads the other's wording back as its own.
func (g *Gateway) runColdTranslate(ctx context.Context, videoID string) {
	cues, translate, err := g.narrationCues(videoID)
	if err != nil || !translate || len(cues) == 0 {
		// Nothing to do: no caption, already Vietnamese, or a folder that has
		// gone. Not logged in the finished list — only work the sweep actually
		// did belongs there, and the title lookup is spent only on a video that
		// is about to be translated.
		return
	}
	title := g.coldTitle(ctx, videoID)

	cfg := g.coldBatchConfig()
	if strings.TrimSpace(cfg.Model) == "" || strings.TrimSpace(cfg.BaseURL) == "" {
		g.coldTranslate.begin(videoID, title, len(cues))
		g.coldTranslate.finish("failed", "no translation model configured")
		return
	}
	partition := "omniroute:" + cfg.Model

	translations := map[string]string{}
	if cached, err := readNarrationCache(g.mediaRoot, videoID, partition); err == nil && cached != nil {
		translations = cached
	}

	g.coldTranslate.begin(videoID, title, len(cues))

	for i := 0; i < len(cues); {
		if ctx.Err() != nil {
			// A shutdown mid-video is not a failure; the next run resumes from
			// the cache this pass has already written.
			g.coldTranslate.finish("skipped", "")
			return
		}
		size := narrationBatchSize
		if i == 0 {
			size = narrationFirstBatch
		}
		end := min(i+size, len(cues))

		g.translateInto(ctx, cfg, cues[i:end], cues, i, translations, videoID, partition)
		if body := machineVTT(cues, translations); len(body) > 0 {
			if _, err := writeMachineVTT(g.mediaRoot, videoID, body); err != nil {
				g.logger.Warn("cold vtt write", "video", videoID, "error", err)
			}
		}
		g.coldTranslate.progress(coldTranslatedCount(cues, translations))
		i = end
	}

	g.logger.Info("cold translate", "video", videoID, "cues", len(cues))
	g.coldTranslate.finish("done", "")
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
	cfg := loadColdConfig(g.coldConfigPath())
	writeJSON(w, http.StatusOK, map[string]any{
		"model":   cfg.Model,
		"enabled": cfg.Enabled,
	})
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
	writeJSON(w, http.StatusOK, map[string]any{"model": cfg.Model, "enabled": cfg.Enabled})
}

func (g *Gateway) handleColdStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, g.coldTranslate.snapshot())
}

func (g *Gateway) handleColdClear(w http.ResponseWriter, _ *http.Request) {
	cleared := g.coldTranslate.clearFinished()
	writeJSON(w, http.StatusOK, map[string]any{"cleared": cleared})
}
