package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/gen/go/catalog/v1/catalogv1connect"
	recsysv1 "github.com/lucnguyen/local-youtube/gen/go/recsys/v1"
	"github.com/lucnguyen/local-youtube/gen/go/recsys/v1/recsysv1connect"
)

func TestColdMoreUrgentPrefersFresher(t *testing.T) {
	older := coldCandidate{id: "aaa", mod: time.Unix(1000, 0)}
	newer := coldCandidate{id: "zzz", mod: time.Unix(2000, 0)}
	if !coldMoreUrgent(newer, older) {
		t.Fatal("a fresher folder should come first, even with a later id")
	}
	if coldMoreUrgent(older, newer) {
		t.Fatal("the older folder should not come first")
	}
	// Same mtime: stable by id.
	a := coldCandidate{id: "aaa", mod: time.Unix(1000, 0)}
	b := coldCandidate{id: "bbb", mod: time.Unix(1000, 0)}
	if !coldMoreUrgent(a, b) || coldMoreUrgent(b, a) {
		t.Fatal("ties should order by id")
	}
}

func TestColdMoreUrgentShortBeforeLong(t *testing.T) {
	// A fresh long video still waits behind a stale short one.
	freshLong := coldCandidate{id: "long", mod: time.Unix(5000, 0), long: true}
	staleShort := coldCandidate{id: "short", mod: time.Unix(1000, 0), long: false}
	if !coldMoreUrgent(staleShort, freshLong) {
		t.Fatal("a short video should come before a long one even when older")
	}
	if coldMoreUrgent(freshLong, staleShort) {
		t.Fatal("a long video should not jump ahead of a short one")
	}
	// Within the long group, fresher still wins.
	newLong := coldCandidate{id: "a", mod: time.Unix(2000, 0), long: true}
	oldLong := coldCandidate{id: "b", mod: time.Unix(1000, 0), long: true}
	if !coldMoreUrgent(newLong, oldLong) {
		t.Fatal("among long videos the fresher one comes first")
	}
}

func TestColdVideoSecondsReadsLastCueFromTail(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.en.vtt")
	// Last cue past 40 min, with trailing cue settings to strip.
	vtt := "WEBVTT\n\n00:00:00.000 --> 00:00:02.000\nhi\n\n" +
		"00:41:10.500 --> 00:41:15.000 align:start position:0%\nbye\n"
	if err := os.WriteFile(path, []byte(vtt), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, want := coldVideoSeconds(path), 41.0*60+15.0; got != want {
		t.Fatalf("coldVideoSeconds = %v, want %v", got, want)
	}
	if got := coldVideoSeconds(filepath.Join(dir, "missing.vtt")); got != 0 {
		t.Fatalf("a missing file should size as short (0), got %v", got)
	}
}

func TestColdConfigDefaultsOnWithLocalModel(t *testing.T) {
	// No file saved: the sweep runs, pointed at the local combo.
	got := loadColdConfig(filepath.Join(t.TempDir(), "nope.json"))
	if !got.Enabled || got.Model != defaultColdModel {
		t.Fatalf("bad default: %+v", got)
	}
}

func TestColdConfigRoundTripKeepsOff(t *testing.T) {
	// The switch is written every save, so a stored "off" is a real choice and
	// must survive a reload rather than defaulting back on.
	path := filepath.Join(t.TempDir(), "cold.json")
	if err := saveColdConfig(path, coldTranslateConfig{Model: "m", Enabled: false}); err != nil {
		t.Fatalf("save: %v", err)
	}
	got := loadColdConfig(path)
	if got.Enabled {
		t.Fatalf("off was lost on reload: %+v", got)
	}
	if got.Model != "m" {
		t.Fatalf("model lost: %q", got.Model)
	}
}

func TestColdBatchConfigUsesHotRouterColdModel(t *testing.T) {
	dir := t.TempDir()
	g := &Gateway{configDir: dir}
	if err := saveTranslateConfig(g.translateConfigPath(),
		translateConfig{BaseURL: "http://router:1", Model: "sub_translation", APIKey: "sk-hotkey01"}); err != nil {
		t.Fatalf("hot save: %v", err)
	}
	if err := saveColdConfig(g.coldConfigPath(),
		coldTranslateConfig{Model: "sub_translation_cold", Enabled: true}); err != nil {
		t.Fatalf("cold save: %v", err)
	}

	got, partition := g.coldBatchConfig()
	// Router and key are the hot config's; only the model is cold's own.
	if got.BaseURL != "http://router:1" || got.APIKey != "sk-hotkey01" {
		t.Fatalf("router/key not inherited from hot: %+v", got)
	}
	if got.Model != "sub_translation_cold" {
		t.Fatalf("cold model not used: %q", got.Model)
	}
	// The partition is the hot model's — the one the player reads.
	if partition != "omniroute:sub_translation" {
		t.Fatalf("partition should be the hot model's: %q", partition)
	}
}

func TestNeedsColdTranslate(t *testing.T) {
	cases := []struct {
		name  string
		names []string
		want  bool
	}{
		{"english caption, nothing written", []string{"1080p.mp4.en.vtt"}, true},
		// A partial machine track (the player writes it as it translates on open)
		// does NOT count as done — the sweep finishes it.
		{"partial machine track, not marked", []string{"1080p.mp4.en.vtt", "1080p.mp4" + machineVTTSuffix}, true},
		{"cold marker present", []string{"1080p.mp4.en.vtt", "1080p.mp4" + machineVTTSuffix, coldDoneMarker}, false},
		{"human vietnamese track", []string{"1080p.mp4.vi.vtt"}, false},
		{"english plus human vietnamese", []string{"1080p.mp4.en.vtt", "1080p.mp4.vi.vtt"}, false},
		{"no captions at all", []string{"1080p.mp4", "poster.jpg"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := needsColdTranslate(c.names); got != c.want {
				t.Fatalf("needsColdTranslate(%v) = %v, want %v", c.names, got, c.want)
			}
		})
	}
}

func TestColdTranslatedCountCountsThisVideosCues(t *testing.T) {
	cues := []vttCue{{Text: "one"}, {Text: "two"}, {Text: "three"}}
	tr := map[string]string{
		"one":   "một",
		"two":   "  ", // blank does not count as translated
		"three": "ba",
		"other": "từ một video khác", // a stray cache line is not this video's
	}
	if got := coldTranslatedCount(cues, tr); got != 2 {
		t.Fatalf("count = %d, want 2", got)
	}
}

func TestCueHashMatchesBrowserSha1(t *testing.T) {
	// Standard SHA1 of "abc"; the browser's sha1Hex is the same algorithm over
	// the UTF-8 bytes, so matching this is matching the player's hashCue.
	if got := cueHash("abc"); got != "a9993e364706816aba3e25717850c26c9cd0d89d" {
		t.Fatalf("cueHash not standard SHA1 hex: %q", got)
	}
	// A real cue carries Vietnamese-adjacent punctuation; the hash is over the
	// raw text, no trimming.
	if cueHash("So, grab a straw bed,") == cueHash("so, grab a straw bed,") {
		t.Fatal("cueHash should be case-sensitive like the browser")
	}
}

func TestColdSeedTranslationsBridgesHashKeys(t *testing.T) {
	// The partition is written under two key schemes: the web player
	// (narration-cache.ts) keys a cue by the SHA1 of its text, the server's own
	// narration pass keys it by the raw text. Cold must recognise both, or it
	// retranslates from scratch every video a viewer already translated on open —
	// the expensive half of "cold takes over hot".
	cues := []vttCue{{Text: "Hello there."}, {Text: "General Kenobi."}, {Text: "A surprise, to be sure."}}
	cached := map[string]string{
		cueHash("Hello there."): "Chào đằng ấy.",      // the browser wrote this
		"General Kenobi.":       "Tướng quân Kenobi.", // the server pass wrote this
		// The third cue is a gap the sweep still has to fill.
	}
	got := coldSeedTranslations(cached, cues)
	if got["Hello there."] != "Chào đằng ấy." {
		t.Fatalf("hash-keyed (browser) entry not recognised: %q", got["Hello there."])
	}
	if got["General Kenobi."] != "Tướng quân Kenobi." {
		t.Fatalf("raw-text (server) entry not recognised: %q", got["General Kenobi."])
	}
	if _, ok := got["A surprise, to be sure."]; ok {
		t.Fatal("an untranslated cue must stay a gap, not be invented")
	}
}

func TestColdCandidatesSkipsHotActive(t *testing.T) {
	// A video a viewer is translating on open must not also be swept: the two
	// share one model, and the sweep jumping onto the freshly-opened video (its
	// folder mtime bumped by the hot cache write) is the reported "cold takes
	// over hot" and the starvation of genuinely-new downloads behind it.
	root := t.TempDir()
	vid := "dQw4w9WgXcQ"
	dir := filepath.Join(root, vid)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "1080p.mp4.en.vtt"),
		[]byte("WEBVTT\n\n00:00.000 --> 00:01.000\nhi\n"), 0o644); err != nil {
		t.Fatalf("write vtt: %v", err)
	}
	g := &Gateway{
		mediaRoot: root, configDir: t.TempDir(),
		hot: newHotActivity(), narration: newNarrationRegistry(),
	}
	if ids := g.coldCandidates(); len(ids) != 1 || ids[0] != vid {
		t.Fatalf("a translatable video should be a candidate, got %v", ids)
	}
	g.hot.mark(vid)
	if ids := g.coldCandidates(); len(ids) != 0 {
		t.Fatalf("a hot-active video must be skipped, got %v", ids)
	}
}

func TestColdPrefetchPickSkipsOnDiskAndSourceless(t *testing.T) {
	onDisk := map[string]bool{"have": true}
	cands := []coldPrefetchCand{
		{id: "new1", sourceURL: "https://y/new1"}, // fetch
		{id: "have", sourceURL: "https://y/have"}, // already on disk, skip
		{id: "nosrc", sourceURL: ""},              // nothing to fetch from, skip
		{id: "new2", sourceURL: "https://y/new2"}, // fetch
	}
	got := coldPrefetchPick(cands, func(id string) bool { return onDisk[id] })
	if len(got) != 2 || got[0].id != "new1" || got[1].id != "new2" {
		t.Fatalf("expected [new1 new2] in order, got %+v", got)
	}
}

func TestColdOutcome(t *testing.T) {
	cases := []struct {
		name          string
		reached       bool
		done          int
		wantState     string
		wantWriteFile bool
	}{
		// Service down mid-video: write nothing even though the cache holds some
		// lines, so the next sweep finds the video again and finishes it.
		{"unreachable with partial cache", false, 7, "failed", false},
		// Reached but the model returned nothing: no track to write, try later.
		{"reached but empty", true, 0, "failed", false},
		// Reached, some blanks the model gave up on: write what there is and stop
		// retrying the stubborn lines for ever.
		{"reached partial", true, 9, "done", true},
		{"reached complete", true, 20, "done", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			state, write := coldOutcome(c.reached, c.done)
			if state != c.wantState || write != c.wantWriteFile {
				t.Fatalf("coldOutcome(%v,%d) = (%q,%v), want (%q,%v)",
					c.reached, c.done, state, write, c.wantState, c.wantWriteFile)
			}
		})
	}
}

func TestColdRegistryLifecycle(t *testing.T) {
	r := newColdRegistry()
	r.sweepRunning(true)
	r.begin("vid1", "A Video", 10)
	r.progress(4)

	snap := r.snapshot()
	if !snap.Running || snap.Current == nil {
		t.Fatalf("expected a running current item: %+v", snap)
	}
	if snap.Current.Done != 4 || snap.Current.Total != 10 || snap.Current.Title != "A Video" {
		t.Fatalf("current wrong: %+v", snap.Current)
	}

	r.finish("done", "")
	snap = r.snapshot()
	if snap.Current != nil {
		t.Fatalf("current should be cleared after finish: %+v", snap.Current)
	}
	if len(snap.Finished) != 1 || snap.Finished[0].State != "done" {
		t.Fatalf("finished not recorded: %+v", snap.Finished)
	}
	if snap.Finished[0].Done != snap.Finished[0].Total {
		t.Fatalf("a done item should read fully done: %+v", snap.Finished[0])
	}

	if n := r.clearFinished(); n != 1 {
		t.Fatalf("clear returned %d, want 1", n)
	}
	if len(r.snapshot().Finished) != 0 {
		t.Fatalf("finished not cleared")
	}
}

func TestColdRegistryQueuedCountsDownOnDone(t *testing.T) {
	r := newColdRegistry()
	r.setQueued(3)
	if r.snapshot().Queued != 3 {
		t.Fatalf("queued = %d, want 3", r.snapshot().Queued)
	}
	// A completed video is one fewer left.
	r.begin("v1", "T", 10)
	r.finish("done", "")
	if r.snapshot().Queued != 2 {
		t.Fatalf("after one done, queued = %d, want 2", r.snapshot().Queued)
	}
	// A failed one still needs doing, so the count holds.
	r.begin("v2", "T", 10)
	r.finish("failed", "unreachable")
	if r.snapshot().Queued != 2 {
		t.Fatalf("a failed video should not lower the count: %d", r.snapshot().Queued)
	}
}

func TestColdRegistryOneEntryPerVideo(t *testing.T) {
	r := newColdRegistry()
	// A restart interrupts the pass: failed.
	r.begin("vid1", "A Video", 100)
	r.finish("failed", "translation service unreachable")
	// The retry finishes it: done. The failure should not linger beside it.
	r.begin("vid1", "A Video", 100)
	r.finish("done", "")

	fin := r.snapshot().Finished
	count := 0
	for _, f := range fin {
		if f.VideoID == "vid1" {
			count++
			if f.State != "done" {
				t.Fatalf("the surviving entry should be the latest (done): %q", f.State)
			}
		}
	}
	if count != 1 {
		t.Fatalf("vid1 should appear once, appears %d times: %+v", count, fin)
	}
}

func TestColdRegistryStopClearsCurrent(t *testing.T) {
	r := newColdRegistry()
	r.sweepRunning(true)
	r.begin("vid1", "T", 5)
	r.sweepRunning(false)
	snap := r.snapshot()
	if snap.Running || snap.Current != nil {
		t.Fatalf("a stopped sweep shows nothing in hand: %+v", snap)
	}
}

// --- multi-account caption prefetch ---------------------------------------

type fakeRecsys struct {
	recsysv1connect.RecommendationServiceClient
	missed map[string][]string // user id -> video ids its Missed feed returns
}

func (f *fakeRecsys) GetMissed(_ context.Context, req *connect.Request[recsysv1.GetMissedRequest]) (*connect.Response[recsysv1.GetMissedResponse], error) {
	var vids []*recsysv1.RankedVideo
	for _, id := range f.missed[req.Msg.GetUserId()] {
		vids = append(vids, &recsysv1.RankedVideo{VideoId: id})
	}
	return connect.NewResponse(&recsysv1.GetMissedResponse{Videos: vids}), nil
}

type fakeCatalog struct {
	catalogv1connect.CatalogServiceClient
}

func (f *fakeCatalog) BatchGetVideos(_ context.Context, req *connect.Request[catalogv1.BatchGetVideosRequest]) (*connect.Response[catalogv1.BatchGetVideosResponse], error) {
	var vids []*catalogv1.Video
	for _, id := range req.Msg.GetVideoIds() {
		vids = append(vids, &catalogv1.Video{Id: id, SourceUrl: "https://yt/" + id})
	}
	return connect.NewResponse(&catalogv1.BatchGetVideosResponse{Videos: vids}), nil
}

func TestRecentSubscriptionVideosUnionsEveryProfile(t *testing.T) {
	dir := t.TempDir()
	profiles := `[{"id":"u_a","name":"A"},{"id":"u_b","name":"B"},{"id":"u_c","name":"C"}]`
	if err := os.WriteFile(filepath.Join(dir, "profiles.json"), []byte(profiles), 0o644); err != nil {
		t.Fatal(err)
	}
	g := &Gateway{
		configDir: dir,
		logger:    discardLogger(),
		recsys: &fakeRecsys{missed: map[string][]string{
			"u_a": {"v1", "v2"},
			"u_b": {"v2", "v3"}, // v2 also in u_a's feed: must not repeat
			"u_c": {"v4"},
		}},
		catalog: &fakeCatalog{},
	}

	out := g.recentSubscriptionVideos(context.Background())
	var got []string
	for _, c := range out {
		got = append(got, c.id)
		if c.sourceURL == "" {
			t.Errorf("candidate %s carries no source url", c.id)
		}
	}
	// Round-robin across accounts: each one's freshest first (v1,v2,v4 — v2 is
	// u_a's, so u_b's duplicate is skipped), then the next column (v3). Every
	// account is represented before any account's second upload, and no repeats.
	if want := "v1,v2,v4,v3"; strings.Join(got, ",") != want {
		t.Fatalf("round-robin union = %v, want %s", got, want)
	}
}
