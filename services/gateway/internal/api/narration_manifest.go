package api

import (
	"context"
	"encoding/json"
	"fmt"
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
)

// The narration manifest: translation and speech done on the server, handed to
// a client as a list of clips with the moments they belong at.
//
// # Why this is not where narration already lives
//
// It lives in the browser — about three thousand lines under
// `web/src/features/watch/application/` — reading cues, hashing them, looking
// them up, translating in batches, calling TTS per line and scheduling the
// result. That works there and is not being replaced. What it cannot do is run
// on a phone with the screen off: a thousand TTS requests from a backgrounded
// app is exactly the work an operating system suspends, and this app exists
// because the charter's risk 4 says a native app is the only path to background
// audio on iOS. "A manifest and some audio files" is ordinary playback, which is
// what phones are built to keep doing.
//
// # What it reuses rather than reinvents
//
//   - The **VTT parser**, ported beside this file, with the browser's own test
//     cases.
//   - The **translation cache on disk**, under the same partition key the web
//     app uses (`omniroute:<model>`). That is deliberate and worth stating: a
//     video already narrated in the browser is already translated for the app,
//     and the reverse.
//   - `synthesise`, `atempo`, `tempoFor`, `wavDuration` and the **TTS cache**,
//     which is why a clip fitted here is the same file the browser would have
//     fetched, at the same path, under the same key.
//
// So the new code is the pass itself, and nothing underneath it.

// narrationBatch sizes, copied from the browser's pass and for its reasons: a
// full batch was measured at about twenty seconds, and twenty seconds of silence
// after switching narration on reads as broken.
const (
	// How far a viewer must move before the pass is worth reordering.
	//
	// A seek of a few seconds is somebody catching a line again, and reordering
	// for it would restart the sequence on every nudge of the bar. Half a minute
	// is past anything that is not deliberately skipping.
	narrationRetargetSeconds = 30.0

	narrationFirstBatch = 3
	narrationBatchSize  = 15
	narrationContext    = 3
)

// narrationStatus is what a client polls for.
type narrationStatus string

const (
	narrationIdle    narrationStatus = "idle"
	narrationRunning narrationStatus = "running"
	narrationDone    narrationStatus = "done"
	narrationFailed  narrationStatus = "failed"
)

// narrationClip is one spoken line, ready to play.
type narrationClip struct {
	StartSeconds    float64 `json:"startSeconds"`
	DurationSeconds float64 `json:"durationSeconds"`
	// ClipURL is under /media, which the gateway already serves, so the bytes
	// never pass through this handler.
	ClipURL string `json:"clipUrl"`
	Text    string `json:"text"`

	// StartsAtUnixMillis is when the line was spoken, in wall-clock time.
	//
	// Zero for a recorded video, where `StartSeconds` is the whole answer. A
	// broadcast has no zero to count from — see the charter — so its lines are
	// placed by the clock instead, taken from `EXT-X-PROGRAM-DATE-TIME` in the
	// caption playlist. Both the video and the caption feed carry that tag, and
	// both players can report the wall clock of their own playhead, so the two
	// meet without anybody touching a presentation timestamp.
	StartsAtUnixMillis int64 `json:"startsAtUnixMillis,omitempty"`
}

// order is what the manifest is sorted by, and it is one key for two kinds of
// clip: a recorded line has only an offset and a live one has only a clock.
func (c narrationClip) order() float64 {
	if c.StartsAtUnixMillis != 0 {
		return float64(c.StartsAtUnixMillis)
	}
	return c.StartSeconds
}

// narrationPass is the state of one video's pass.
//
// Held in memory on purpose, the same decision the account scan made: a pass
// cannot survive a restart, so neither should the claim that one is running.
// What *does* survive is everything expensive — the translations and the clips
// are on disk, so a restarted pass is fast rather than repeated.
type narrationPass struct {
	Status narrationStatus `json:"status"`
	Done   int             `json:"done"`
	Total  int             `json:"total"`
	Error  string          `json:"error,omitempty"`
	Clips  []narrationClip `json:"cues"`

	cancel context.CancelFunc

	// gen tells a goroutine whether it is still the pass.
	//
	// Retargeting cancels the running one and starts another over the *same*
	// pass object, so the client keeps the clips it already has. The cancelled
	// goroutine is still between cues when that happens, and without this it
	// would report itself idle over its own replacement.
	gen int

	// startedAt is the position the current run began from, so asking again for
	// the same place is not a reason to start over.
	startedAt float64

	// cues is per cue, in the caption file's order: whether each line has
	// been through the pass, spoken or not. It outlives a retarget, as Clips
	// do, and is what a speaker's narrated stream waits on
	// (narrated_stream.go).
	cues []passCue

	// rev changes whenever Clips does, so a stream can tell its lines are
	// still the ones it has without copying them.
	rev int

	// style is the voice the current run translates in (translation_style.go).
	// A request for another voice restarts the run wherever the viewer is.
	style translationStyle

	// watchedAt is when somebody last asked for this pass's lines: a player
	// polling, or a speaker's narrated stream waiting. Its lines go to the TTS
	// engine first while that is recent (tts_gate.go).
	watchedAt time.Time
}

// narrationWatchedFor is how long a poll keeps a pass watched. The phone
// polls every 3s and the web every 2s; three missed polls is somebody gone.
const narrationWatchedFor = 10 * time.Second

type passCue struct {
	start  float64
	spoken bool
}

// passKey names a pass: one video read in one voice. The voice is each
// device's own, so two people watching the same video in two voices are two
// passes, each with its own clips; the translation under them is shared on disk.
type passKey struct {
	video, voice string
}

// passRun is one run of a pass, the handle its goroutine writes through.
type passRun struct {
	passKey
	gen int
}

type narrationRegistry struct {
	mu     sync.Mutex
	passes map[passKey]*narrationPass
}

func newNarrationRegistry() *narrationRegistry {
	return &narrationRegistry{passes: map[passKey]*narrationPass{}}
}

// active reports whether a server narration pass is translating this video right
// now, in any voice, so the cold sweep can leave it to that pass (it writes the
// same cache) rather than grind the same video against the one shared model at once.
func (r *narrationRegistry) active(videoID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, p := range r.passes {
		if key.video == videoID && p.Status == narrationRunning {
			return true
		}
	}
	return false
}

// watched reports whether somebody has asked for this pass's lines within
// [narrationWatchedFor].
func (r *narrationRegistry) watched(key passKey) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.passes[key]
	return p != nil && time.Since(p.watchedAt) < narrationWatchedFor
}

// handleStartNarration begins a pass, or reports the one already running.
//
// Answers 202 and returns immediately. A full video takes minutes, and a request
// held open for minutes is a request that dies to any proxy, any phone locking
// its screen, any wifi hiccup — and takes the whole pass with it. The client
// polls the GET below, which is also what makes reloading harmless.
func (g *Gateway) handleStartNarration(w http.ResponseWriter, r *http.Request) {
	videoID := r.PathValue("id")
	if _, err := safeVideoDir(g.mediaRoot, videoID); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad video id"})
		return
	}

	style, ok := requestedStyle(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown style"})
		return
	}
	if style == "" {
		style = readVideoStyle(g.mediaRoot, videoID)
	} else if err := writeVideoStyle(g.mediaRoot, videoID, style); err != nil {
		// The pass still runs in the voice asked for; only the next visit's
		// memory of it is lost, and MEDIA_ROOT can be an unmounted disk.
		g.logger.Warn("video style write", "video", videoID, "error", err)
	}
	pass := g.startNarrationPass(r.Context(), g.narrationKey(r), narrationStartAt(r), style)
	writeJSON(w, http.StatusAccepted, pass)
}

// narrationKey is the pass a request is about: its video, read in the TTS
// voice the request names.
func (g *Gateway) narrationKey(r *http.Request) passKey {
	return passKey{video: r.PathValue("id"), voice: g.requestedVoice(r)}
}

// requestedVoice is the TTS voice a request names (`voice=`), or the
// household's default when it names none. Resolved here, once, so a device
// asking for the default by name and one asking for nothing share a pass.
func (g *Gateway) requestedVoice(r *http.Request) string {
	if voice := strings.TrimSpace(r.URL.Query().Get("voice")); voice != "" {
		return voice
	}
	return loadTTSConfig(g.ttsConfigPath()).Voice
}

// requestedStyle is the voice a start asks for: `style=`, or nothing, which
// is the video's own choice. `improve=1` is what a phone built before styles
// sends for its single "improve" control, which meant the configured model in
// the neutral voice, so it is read as the standard voice.
func requestedStyle(r *http.Request) (translationStyle, bool) {
	q := r.URL.Query()
	if raw := q.Get("style"); raw != "" {
		return parseTranslationStyle(raw)
	}
	if q.Get("improve") == "1" {
		return styleStandard, true
	}
	return "", true
}

// startNarrationPass begins a pass from `from`, or leaves the one already
// running from about there, and answers it.
func (g *Gateway) startNarrationPass(reqCtx context.Context, key passKey, from float64, style translationStyle) *narrationPass {
	g.narration.mu.Lock()
	pass := g.narration.passes[key]
	if pass != nil && pass.Status == narrationRunning {
		// Already running from here. Pressing the switch twice, or a poll
		// racing a start, must not begin the work again. Asking for another
		// voice does: the run in progress is translating in this one.
		if pass.style == style && math.Abs(pass.startedAt-from) < narrationRetargetSeconds {
			g.narration.mu.Unlock()
			return pass
		}
		// Somewhere else now: the viewer has seeked far enough that the order
		// this pass is working in is the wrong order. Nothing is thrown away —
		// every line already translated and spoken is on disk and is skipped —
		// so what is abandoned is the sequence, not the work.
		pass.cancel()
	} else {
		pass = &narrationPass{}
		g.narration.passes[key] = pass
	}
	// Started is asked for: the first lines are awaited before the first poll.
	pass.watchedAt = time.Now()
	markNarrationClipsUsed(g.mediaRoot, key.video, pass.watchedAt)

	pass.style = style
	pass.Status = narrationRunning
	pass.Error = ""
	// Done counts this run, which walks every cue again from a new place.
	// `Clips` deliberately does not reset: the client replaces its list from
	// every poll, and emptying it here would silence a narration that is
	// already playing correctly.
	pass.Done = 0
	pass.startedAt = from
	pass.gen++
	run := passRun{key, pass.gen}

	// Detached from the request's context, deliberately. The request is about to
	// return 202; a pass tied to it would be cancelled the instant it did.
	ctx, cancel := context.WithCancel(context.Background())
	pass.cancel = cancel
	g.narration.mu.Unlock()

	// A broadcast is a different pass, not a parameter on this one. Everything
	// `runNarration` does is indexed against a caption file that exists in
	// full; a live stream has a feed instead, and no end. See narration_live.go.
	if live, sourceURL := g.broadcast(reqCtx, key.video); live {
		go g.runLiveNarration(ctx, run, sourceURL)
	} else {
		go g.runNarration(ctx, run, from, style)
	}
	return pass
}

// broadcast reports whether this video is on air, and where it came from.
//
// A catalogue read rather than a resolve: `IsLiveNow` is what the stream answer
// already decides the live tier by, so narration and playback cannot disagree
// about what kind of thing is playing.
func (g *Gateway) broadcast(ctx context.Context, videoID string) (bool, string) {
	video, err := g.catalog.GetVideo(ctx, connect.NewRequest(&catalogv1.GetVideoRequest{
		VideoId: videoID,
	}))
	if err != nil {
		return false, ""
	}
	v := video.Msg.GetVideo()
	return v.GetIsLiveNow(), v.GetSourceUrl()
}

// narrationStartAt reads where the viewer is, in seconds.
//
// Absent or unreadable means the beginning, which is what every caller sent
// before this existed.
func narrationStartAt(r *http.Request) float64 {
	raw := r.URL.Query().Get("from")
	if raw == "" {
		return 0
	}
	at, err := strconv.ParseFloat(raw, 64)
	if err != nil || at < 0 {
		return 0
	}
	return at
}

// handleGetNarration reports what is ready so far.
//
// Progressive, not all-or-nothing. Waiting for a whole video before answering is
// minutes of a still screen; the clips already fitted are playable now, and the
// client polls for the rest exactly as it polls for a stream.
func (g *Gateway) handleGetNarration(w http.ResponseWriter, r *http.Request) {
	key := g.narrationKey(r)

	g.narration.mu.Lock()
	pass := g.narration.passes[key]
	var snapshot narrationPass
	if pass == nil {
		snapshot = narrationPass{Status: narrationIdle, Clips: []narrationClip{}}
	} else {
		pass.watchedAt = time.Now()
		// Copied under the lock. Handing out the live slice would let the
		// encoder read it while the pass appends to it.
		snapshot = narrationPass{
			Status: pass.Status,
			Done:   pass.Done,
			Total:  pass.Total,
			Error:  pass.Error,
			Clips:  append([]narrationClip(nil), pass.Clips...),
		}
	}
	g.narration.mu.Unlock()

	writeJSON(w, http.StatusOK, snapshot)
}

// handleStopNarration cancels a running pass.
//
// Nothing already written is thrown away: the translations and the clips are on
// disk, and starting again picks them up. Stopping means "stop spending on this
// now", not "undo it".
func (g *Gateway) handleStopNarration(w http.ResponseWriter, r *http.Request) {
	key := g.narrationKey(r)

	g.narration.mu.Lock()
	if pass := g.narration.passes[key]; pass != nil && pass.cancel != nil {
		pass.cancel()
	}
	g.narration.mu.Unlock()

	w.WriteHeader(http.StatusNoContent)
}

func (g *Gateway) runNarration(ctx context.Context, run passRun, fromSeconds float64, style translationStyle) {
	start := time.Now()

	cues, translate, err := g.narrationCues(run.video)
	if err != nil {
		g.failNarration(run, err.Error())
		return
	}
	if len(cues) == 0 {
		// Not a failure. A video with no captions has nothing to narrate, and
		// saying "failed" would send somebody looking for a fault.
		g.finishNarration(run, narrationDone)
		return
	}

	g.narration.mu.Lock()
	if pass := g.narration.passes[run.passKey]; pass != nil && pass.gen == run.gen {
		pass.Total = len(cues)
		if len(pass.cues) != len(cues) {
			pass.cues = make([]passCue, len(cues))
			for i, c := range cues {
				pass.cues[i].start = c.Start
			}
		}
	}
	g.narration.mu.Unlock()

	// `translations` is what [speakCue] reads a line out of, and seeding it is
	// how a Vietnamese source skips the model: [translateInto] asks only for
	// what is missing, which is the same mechanism that makes a restarted pass
	// cheap. No flag beside it, because a flag and a filled map are two things
	// that can disagree about the one question.
	translations := map[string]string{}
	partition := ""
	// stale is the lines shown from the draft while the chosen voice lacks
	// them: in `translations` so they are said and shown, and asked for again
	// so the voice gets its own. Nil for the draft, which has nothing beneath.
	var stale map[string]bool
	cfg := loadTranslateConfig(g.translateConfigPath())
	if translate {
		if strings.TrimSpace(cfg.Model) == "" {
			// Refused rather than attempted. Translating into a partition named
			// after nothing is worse than a cold cache: the answers land somewhere
			// they will later be read back as another model's work.
			g.failNarration(run, "no translation model configured")
			return
		}
		partition = stylePartition(cfg.Model, style)
		cfg.Style = style.prompt()

		var owned map[string]bool
		translations, owned = styleTranslations(g.mediaRoot, run.video, cfg.Model, style, cues)
		if style != styleDraft {
			stale = map[string]bool{}
			for _, cue := range cues {
				if !owned[cue.Text] {
					stale[cue.Text] = true
				}
			}
		}
	} else {
		// Already Vietnamese, so the line to speak is the line on disk. Asked
		// of the model, it would come back reworded, later, and paid for.
		for _, cue := range cues {
			translations[cue.Text] = cue.Text
		}
	}

	// From where the viewer is, then back to fill in the start.
	//
	// A pass takes minutes and somebody who has seeked to 1:20 is waiting for
	// 1:20 — running from zero spends all of it on lines they have already gone
	// past, and the first thing they hear is a voice reading the opening while
	// the picture is somewhere else entirely. This is what the web app does, and
	// what this endpoint did not.
	//
	// The earlier half is not abandoned: seeking backwards afterwards, or
	// watching it again tomorrow, wants those lines, and they are already paid
	// for by the time anybody looks.
	first := cueIndexAt(cues, fromSeconds)
	if !g.narrateRange(ctx, cfg, run, cues, first, len(cues), translations, stale, partition) {
		return
	}
	if !g.narrateRange(ctx, cfg, run, cues, 0, first, translations, stale, partition) {
		return
	}

	g.finishNarration(run, narrationDone)
	g.logger.Info("narration pass", "video", run.video, "cues", len(cues),
		"seconds", int(time.Since(start).Seconds()))
}

// cueIndexAt is the first cue that has not finished by this moment.
//
// Not the nearest cue: a viewer sitting inside a line wants that line spoken,
// not the one after it. Past the end of the video it answers 0, so a stale
// position asks for the whole thing from the start rather than for nothing.
func cueIndexAt(cues []vttCue, seconds float64) int {
	if seconds <= 0 {
		return 0
	}
	for i, cue := range cues {
		if slotFor(cues, i)+cue.Start > seconds {
			return i
		}
	}
	return 0
}

// narrateRange translates and speaks cues[from:to], in batches.
//
// Reports whether it finished. A cancelled pass has already been recorded as
// idle by the time this answers false, so the caller stops rather than deciding
// anything.
func (g *Gateway) narrateRange(
	ctx context.Context,
	cfg translateConfig,
	run passRun,
	cues []vttCue,
	from, to int,
	translations map[string]string,
	stale map[string]bool,
	partition string,
) bool {
	for i := from; i < to; {
		if ctx.Err() != nil {
			g.finishNarration(run, narrationIdle)
			return false
		}

		size := narrationBatchSize
		// A small first batch so the first clips arrive in seconds rather than
		// after a full batch — and it is the first batch *of this range*,
		// because that is the one somebody is waiting on.
		if i == from {
			size = narrationFirstBatch
		}
		end := min(i+size, to)

		// Hot narration keeps its old behaviour: a failed batch leaves its cues
		// untranslated and the pass speaks what it has. The cold sweep is the
		// caller that reads this error, to retry a transient outage.
		if err := g.translateInto(ctx, cfg, cues[i:end], cues, i, translations, stale, run.video, partition); err == nil {
			markTranslated(cues[i:end], stale)
		}
		// Cancelled during the batch: a newer run owns the track now, perhaps
		// in another voice, and this run's lines written over it would put the
		// voice just left back on screen.
		if ctx.Err() != nil {
			g.finishNarration(run, narrationIdle)
			return false
		}
		// After every batch, as the web app does: the file is what makes the
		// translation a subtitle anybody can pick, and a pass takes minutes.
		// Only a translated pass writes one; a Vietnamese source already is the
		// Vietnamese track.
		if partition != "" {
			if body := machineVTT(cues, translations); len(body) > 0 {
				if _, err := writeMachineVTT(g.mediaRoot, run.video, body); err != nil {
					g.logger.Warn("narration vtt write", "video", run.video, "error", err)
				}
			}
		}

		for k := i; k < end; k++ {
			if ctx.Err() != nil {
				g.finishNarration(run, narrationIdle)
				return false
			}
			g.speakCue(ctx, run, cues, k, translations)
		}
		i = end
	}
	return true
}

// narrationCues reads the video's caption file and turns it into lines.
//
// Reports whether those lines still have to be translated, because that is a
// fact about the file it chose and nothing above it can see the folder.
func (g *Gateway) narrationCues(videoID string) ([]vttCue, bool, error) {
	dir, err := safeVideoDir(g.mediaRoot, videoID)
	if err != nil {
		return nil, false, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, false, fmt.Errorf("no folder for this video")
	}

	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	name, translate := narrationSource(names)
	if name == "" {
		return nil, false, nil
	}

	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return nil, false, err
	}
	// The language is read from the filename ("1080p.mp4.en.vtt"), because the
	// clause rules are tuned for English and Vietnamese punctuation and a
	// language they do not describe is better left in whole cues.
	return parseVTT(string(raw)), translate, nil
}

// narrationSource picks the caption file to read aloud, and says whether it has
// to be translated first.
//
// A Vietnamese track wins over every other language in the folder, and having
// won it is spoken as it is. This is the web app's rule — `hasHumanVietnamese`
// there, and `loadViSubtitles(viSub.url, 'vi')` beside it — and the server had
// neither half of it: it took whichever .vtt `os.ReadDir` handed over first,
// which is alphabetical, so "…en.vtt" beat "…vi.vtt" every time; and it then
// sent whatever it found to the model whatever language that was. A household
// with Vietnamese captions on disk was paying to have Vietnamese translated
// into Vietnamese, and hearing the model's English-derived wording over a
// video that came with its own.
//
// A named function rather than a loop inside [narrationCues] for the reason
// `wholeSeconds` and `channelToken` are named: nothing in the type system
// catches a pass that chose the wrong file — it translates, it speaks, and the
// only symptom is a bill.
//
// Our own output is skipped. Reading `…vi-mt.vtt` back would narrate a
// Vietnamese file into Vietnamese, which is the fault above wearing this pass's
// own clothes.
func narrationSource(names []string) (string, bool) {
	fallback := ""
	for _, n := range names {
		if !strings.HasSuffix(n, ".vtt") || strings.HasSuffix(n, machineVTTSuffix) {
			continue
		}
		if strings.HasPrefix(strings.ToLower(languageFromVTTName(n)), "vi") {
			return n, false
		}
		if fallback == "" {
			fallback = n
		}
	}
	return fallback, true
}

// languageFromVTTName reads "en" out of "1080p.mp4.en.vtt".
func languageFromVTTName(name string) string {
	trimmed := strings.TrimSuffix(name, ".vtt")
	if i := strings.LastIndex(trimmed, "."); i >= 0 {
		return trimmed[i+1:]
	}
	return ""
}

// translateInto fills in whatever the batch is missing, and saves what it got.
//
// Everything already in `translations` is skipped, which is what makes a
// restarted pass cheap and a video narrated in the browser free.
func (g *Gateway) translateInto(
	ctx context.Context,
	cfg translateConfig,
	batch []vttCue,
	all []vttCue,
	offset int,
	translations map[string]string,
	stale map[string]bool,
	videoID, partition string,
) error {
	var wanted []string
	var slots []float64
	for i, cue := range batch {
		if _, have := translations[cue.Text]; have && !stale[cue.Text] {
			continue
		}
		wanted = append(wanted, cue.Text)
		slots = append(slots, slotFor(all, offset+i))
	}
	if len(wanted) == 0 {
		return nil
	}

	// The lines just before this batch, sent for context and not for
	// translation: a clause reads differently when the model can see what came
	// before it.
	var contextLines []string
	for i := max(0, offset-narrationContext); i < offset; i++ {
		contextLines = append(contextLines, all[i].Text)
	}

	return g.translateLines(ctx, cfg, wanted, slots, contextLines, translations, videoID, partition)
}

// translateLines asks the sidecar for these lines and records what came back.
//
// Split out of [translateInto] because a broadcast has no `[]vttCue` to index
// into: its lines arrive one clause at a time from a feed, and the slot and the
// context are worked out there rather than from a list that already exists.
// What both need is identical from here down, and having it twice is how two
// callers come to disagree about a cache partition.
// It reports whether the sidecar was reached. A nil error means the service
// answered — some cues may still have come back blank, which is the model's
// final word, not a failure to retry. A non-nil error means the call itself did
// not get through, which the cold sweep reads as a transient outage to retry.
func (g *Gateway) translateLines(
	ctx context.Context,
	cfg translateConfig,
	wanted []string,
	slots []float64,
	contextLines []string,
	translations map[string]string,
	videoID, partition string,
) error {
	if len(wanted) == 0 {
		return nil
	}

	body, err := json.Marshal(map[string]any{
		"cues":    wanted,
		"context": contextLines,
		// Sent because this is going to be *spoken over a video*, not read. A
		// line that comes back long is sped up, and past about 3x the voice
		// stops being followable — handing the model the budget turns that from
		// a playback problem into a wording one, which is the only place it can
		// be solved.
		"slots":   slots,
		"baseUrl": cfg.BaseURL,
		"model":   cfg.Model,
		"apiKey":  cfg.APIKey,
		"style":   cfg.Style,
	})
	if err != nil {
		return err
	}

	out, err := g.postSidecarBatchCtx(ctx, body)
	if err != nil {
		g.logger.Warn("narration translate", "video", videoID, "error", err)
		return err
	}

	fresh := map[string]string{}
	for i, text := range wanted {
		if i >= len(out.Translations) {
			// A short answer is padded rather than allowed to shift everything
			// after it onto the wrong cue.
			break
		}
		if line := strings.TrimSpace(out.Translations[i]); line != "" {
			translations[text] = line
			fresh[text] = line
		}
	}
	if len(fresh) > 0 {
		if err := writeNarrationCache(g.mediaRoot, videoID, partition, fresh); err != nil {
			// Losing the cache costs time, not correctness — and MEDIA_ROOT can
			// be an unmounted external disk.
			g.logger.Warn("narration cache write", "error", err)
		}
		return nil
	}
	// The router answered and the model refused every line: its final word on
	// them, the same as a blank line in a batch that had others. Returning an
	// error here stopped the cold sweep at a line the model refused every time.
	if out.Answered {
		return nil
	}

	// The sidecar answered but nothing usable came back for a batch that asked
	// for something. The service is up; the translator behind it is not — the LAN
	// router is down or the model is refusing everything, both of which the
	// sidecar turns into a 200 of blank lines. Reported as an error so the cold
	// sweep retries and backs off rather than rewriting an empty track for every
	// video every minute. Hot narration ignores it, exactly as it ignored the
	// empty answer before.
	return fmt.Errorf("translator returned nothing for %d lines", len(wanted))
}

// slotFor is how long a line has before the next one is due.
//
// The gap to the next cue's start, not this cue's own length: a line may be
// written short and still have the silence after it to be said in, and fitting
// to the shorter of the two speeds up lines that had time to spare.
func slotFor(cues []vttCue, i int) float64 {
	if i+1 < len(cues) {
		if gap := cues[i+1].Start - cues[i].Start; gap > 0 {
			return gap
		}
	}
	if d := cues[i].End - cues[i].Start; d > 0 {
		return d
	}
	return 0
}

// speakCue synthesises one line, fitted to its slot, and records where it went.
func (g *Gateway) speakCue(
	ctx context.Context,
	run passRun,
	cues []vttCue,
	i int,
	translations map[string]string,
) {
	defer g.cueDone(run, i)

	line := translations[cues[i].Text]
	if line == "" {
		// Untranslated, so there is nothing to say. Counted as done rather than
		// retried here: the batch above already reported why, and re-asking per
		// cue would turn one failed batch into fifteen failed requests.
		return
	}

	slot := slotFor(cues, i)
	clipURL, ok := g.spokenClip(ctx, run.video, line, slot, run.voice, g.narration.watched(run.passKey))
	if !ok {
		return
	}

	g.addNarrationClip(run, narrationClip{
		StartSeconds: cues[i].Start,
		// The slot, not the audio's own length. It is what the client uses to
		// duck the video's sound, and ducking has to end when the line's time
		// is up rather than when its file happens to stop.
		DurationSeconds: slot,
		ClipURL:         clipURL,
		Text:            line,
	})
}

// spokenClip turns one translated line into an audio file and answers its
// address, synthesising and stretching only what is not already on disk.
//
// Split out of [speakCue] so a broadcast can use it. Everything here is about a
// line and the time it has; nothing is about where that line sits in a list,
// which is the only part a live stream cannot supply.
//
// False means the line is not to be spoken — synthesis failed, or it cannot be
// said in the time it has even at the maximum tempo. Refusing is deliberate:
// squeezing past that costs two lines to keep one, because the clip is
// unintelligible *and* overruns into the next.
func (g *Gateway) spokenClip(
	ctx context.Context,
	videoID, line string,
	slot float64,
	voice string,
	watched bool,
) (string, bool) {
	speed := naturalSpeed

	natural, cached := readTTSCache(g.mediaRoot, videoID, line, naturalSpeed, voice)
	if !cached {
		var err error
		priority := ttsBackground
		if watched {
			priority = ttsWatched
		}
		natural, err = g.synthesise(ctx, line, voice, priority)
		if err != nil {
			g.logger.Warn("narration synthesise", "video", videoID, "error", err)
			return "", false
		}
		if err := writeTTSCache(g.mediaRoot, videoID, line, naturalSpeed, voice, natural); err != nil {
			g.logger.Warn("tts cache write", "error", err)
		}
	}

	if slot > 0 {
		duration, ok := wavDuration(natural)
		if !ok {
			// An unmeasurable clip is used as it is. Whatever the synthesiser
			// returned is closer to narration than silence; only the fitting is
			// lost.
			g.logger.Warn("tts unmeasurable wav", "bytes", len(natural))
		} else if fitted, err := tempoFor(duration, slot); err != nil {
			g.logger.Info("narration too fast", "video", videoID,
				"natural", fmt.Sprintf("%.2f", duration),
				"slot", fmt.Sprintf("%.2f", slot))
			return "", false
		} else {
			speed = fitted
		}
	}

	if math.Abs(speed-naturalSpeed) > 0.005 {
		if _, have := readTTSCache(g.mediaRoot, videoID, line, speed, voice); !have {
			stretched, err := atempo(natural, speed)
			if err != nil {
				g.logger.Warn("narration atempo", "error", err)
				return "", false
			}
			if err := writeTTSCache(g.mediaRoot, videoID, line, speed, voice, stretched); err != nil {
				g.logger.Warn("tts cache write", "error", err)
				return "", false
			}
		}
	}

	return fmt.Sprintf("/media/%s/%s/%s.wav",
		videoID, narrationTTSDir, ttsKey(line, speed, voice)), true
}

// current is the pass this goroutine is still allowed to write to.
//
// Nil once it has been retargeted: a cancelled run is somewhere between two
// cues when that happens, and every write below would otherwise land on its
// replacement. Callers must hold the lock.
func (g *Gateway) current(run passRun) *narrationPass {
	pass := g.narration.passes[run.passKey]
	if pass == nil || pass.gen != run.gen {
		return nil
	}
	return pass
}

// addNarrationClip records one spoken line, in order and at most once.
//
// Sorted by start rather than appended, and replacing a clip that already
// covers this moment. A retargeted pass walks the cues in a different order and
// walks some of them twice, and the client reads this list two ways: `clipAt`
// scans it for the moment now, which does not care, and `nextClipAfter` takes
// the *first* clip beginning after the playhead in order to buffer it — which
// on an unsorted list buffers the wrong file.
func (g *Gateway) addNarrationClip(run passRun, clip narrationClip) {
	g.narration.mu.Lock()
	defer g.narration.mu.Unlock()
	pass := g.current(run)
	if pass == nil {
		return
	}
	pass.rev++
	at := sort.Search(len(pass.Clips), func(i int) bool {
		return pass.Clips[i].order() >= clip.order()
	})
	if at < len(pass.Clips) && pass.Clips[at].order() == clip.order() {
		pass.Clips[at] = clip
		return
	}
	pass.Clips = append(pass.Clips, narrationClip{})
	copy(pass.Clips[at+1:], pass.Clips[at:])
	pass.Clips[at] = clip
}

// markTranslated records that a batch's stale lines now hold the chosen
// voice's translation, so a line said twice in the video is not asked for twice.
func markTranslated(batch []vttCue, stale map[string]bool) {
	for _, cue := range batch {
		delete(stale, cue.Text)
	}
}

func (g *Gateway) advanceNarration(run passRun) {
	g.narration.mu.Lock()
	defer g.narration.mu.Unlock()
	if pass := g.current(run); pass != nil {
		pass.Done++
	}
}

// cueDone counts cue i done and records that it has been through the pass.
func (g *Gateway) cueDone(run passRun, i int) {
	g.narration.mu.Lock()
	defer g.narration.mu.Unlock()
	if pass := g.current(run); pass != nil {
		pass.Done++
		if i < len(pass.cues) {
			pass.cues[i].spoken = true
		}
	}
}

func (g *Gateway) failNarration(run passRun, reason string) {
	g.narration.mu.Lock()
	defer g.narration.mu.Unlock()
	if pass := g.current(run); pass != nil {
		pass.Status = narrationFailed
		pass.Error = reason
	}
	g.logger.Warn("narration pass", "video", run.video, "error", reason)
}

func (g *Gateway) finishNarration(run passRun, status narrationStatus) {
	g.narration.mu.Lock()
	defer g.narration.mu.Unlock()
	if pass := g.current(run); pass != nil {
		pass.Status = status
	}
}
