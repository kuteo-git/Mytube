package api

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/gen/go/catalog/v1/catalogv1connect"
	ingestv1 "github.com/lucnguyen/local-youtube/gen/go/ingest/v1"
	"github.com/lucnguyen/local-youtube/gen/go/ingest/v1/ingestv1connect"
	recsysv1 "github.com/lucnguyen/local-youtube/gen/go/recsys/v1"
	"github.com/lucnguyen/local-youtube/gen/go/recsys/v1/recsysv1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestColdMoreUrgentPrefersFresher(t *testing.T) {
	older := coldCandidate{id: "aaa", arrived: time.Unix(1000, 0)}
	newer := coldCandidate{id: "zzz", arrived: time.Unix(2000, 0)}
	if !coldMoreUrgent(newer, older) {
		t.Fatal("a fresher caption should come first, even with a later id")
	}
	if coldMoreUrgent(older, newer) {
		t.Fatal("the older caption should not come first")
	}
	// Same arrival: stable by id.
	a := coldCandidate{id: "aaa", arrived: time.Unix(1000, 0)}
	b := coldCandidate{id: "bbb", arrived: time.Unix(1000, 0)}
	if !coldMoreUrgent(a, b) || coldMoreUrgent(b, a) {
		t.Fatal("ties should order by id")
	}
}

func TestColdMoreUrgentShortBeforeLong(t *testing.T) {
	// A fresh long video still waits behind a stale short one.
	freshLong := coldCandidate{id: "long", arrived: time.Unix(5000, 0), long: true}
	staleShort := coldCandidate{id: "short", arrived: time.Unix(1000, 0), long: false}
	if !coldMoreUrgent(staleShort, freshLong) {
		t.Fatal("a short video should come before a long one even when older")
	}
	if coldMoreUrgent(freshLong, staleShort) {
		t.Fatal("a long video should not jump ahead of a short one")
	}
	// Within the long group, fresher still wins.
	newLong := coldCandidate{id: "a", arrived: time.Unix(2000, 0), long: true}
	oldLong := coldCandidate{id: "b", arrived: time.Unix(1000, 0), long: true}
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
	if ids := coldCandidateIDs(g); len(ids) != 1 || ids[0] != vid {
		t.Fatalf("a translatable video should be a candidate, got %v", ids)
	}
	g.hot.mark(vid)
	if ids := coldCandidateIDs(g); len(ids) != 0 {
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

// GetMissed honours page_size the way recsys does, so a gateway that asks for a
// short page gets one.
func (f *fakeRecsys) GetMissed(_ context.Context, req *connect.Request[recsysv1.GetMissedRequest]) (*connect.Response[recsysv1.GetMissedResponse], error) {
	ids := f.missed[req.Msg.GetUserId()]
	if n := int(req.Msg.GetPageSize()); n > 0 && n < len(ids) {
		ids = ids[:n]
	}
	var vids []*recsysv1.RankedVideo
	for _, id := range ids {
		vids = append(vids, &recsysv1.RankedVideo{VideoId: id})
	}
	return connect.NewResponse(&recsysv1.GetMissedResponse{Videos: vids}), nil
}

// fakeCatalog refuses a batch over the catalog's limit, as the real one does.
// A video's channel is "ch_" + its id unless channelOf names one.
type fakeCatalog struct {
	catalogv1connect.CatalogServiceClient
	published   map[string]time.Time
	channelOf   map[string]string
	channelLang map[string]string
	langErr     error
}

func (f *fakeCatalog) channel(videoID string) string {
	if c, ok := f.channelOf[videoID]; ok {
		return c
	}
	return "ch_" + videoID
}

func (f *fakeCatalog) ListChannelSpokenLanguages(_ context.Context, req *connect.Request[catalogv1.ListChannelSpokenLanguagesRequest]) (*connect.Response[catalogv1.ListChannelSpokenLanguagesResponse], error) {
	if f.langErr != nil {
		return nil, f.langErr
	}
	langs := map[string]string{}
	for _, c := range req.Msg.GetChannelIds() {
		if l, ok := f.channelLang[c]; ok {
			langs[c] = l
		}
	}
	return connect.NewResponse(&catalogv1.ListChannelSpokenLanguagesResponse{Languages: langs}), nil
}

func (f *fakeCatalog) BatchGetVideos(_ context.Context, req *connect.Request[catalogv1.BatchGetVideosRequest]) (*connect.Response[catalogv1.BatchGetVideosResponse], error) {
	if len(req.Msg.GetVideoIds()) > catalogBatchLimit {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("at most %d ids per batch", catalogBatchLimit))
	}
	var vids []*catalogv1.Video
	for _, id := range req.Msg.GetVideoIds() {
		v := &catalogv1.Video{Id: id, SourceUrl: "https://yt/" + id, Channel: &catalogv1.Channel{Id: f.channel(id)}}
		if at, ok := f.published[id]; ok {
			v.PublishedAt = timestamppb.New(at)
		}
		vids = append(vids, v)
	}
	return connect.NewResponse(&catalogv1.BatchGetVideosResponse{Videos: vids}), nil
}

func TestRecentSubscriptionVideosNewestFirstAcrossProfiles(t *testing.T) {
	base := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	g := unionGateway(t, threeProfiles, &fakeRecsys{missed: map[string][]string{
		"u_a": {"v1", "v2"},
		"u_b": {"v2", "v3"},
		"u_c": {"v4"},
	}}, &fakeCatalog{published: map[string]time.Time{
		"v1": base.Add(1 * time.Hour),
		"v2": base.Add(4 * time.Hour),
		"v3": base.Add(2 * time.Hour),
		"v4": base.Add(3 * time.Hour),
	}})
	out := g.recentSubscriptionVideos(context.Background())
	for _, c := range out {
		if c.sourceURL == "" {
			t.Errorf("candidate %s carries no source url", c.id)
		}
	}
	if got, want := candIDs(out), "v2,v4,v3,v1"; got != want {
		t.Fatalf("order = %s, want %s (newest upload first, each once)", got, want)
	}
}

func TestRecentSubscriptionVideosReachesPastTheFiftiethMissedVideo(t *testing.T) {
	// u6KmgVaQqsM, 2026-12-03: published that morning, ranked 313th of 1,268 in
	// one profile's Missed. Only the first 50 were read, so its captions were
	// never fetched and cold never saw it.
	base := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	feed := make([]string, 450)
	published := make(map[string]time.Time, len(feed))
	for i := range feed {
		feed[i] = fmt.Sprintf("m%03d", i+1)
		published[feed[i]] = base.Add(-time.Duration(i) * time.Minute)
	}
	published["m313"] = base.Add(time.Hour)
	g := unionGateway(t, `[{"id":"u_luc","name":"L"}]`,
		&fakeRecsys{missed: map[string][]string{"u_luc": feed}},
		&fakeCatalog{published: published})
	out := g.recentSubscriptionVideos(context.Background())
	if len(out) != len(feed) {
		t.Fatalf("candidates = %d, want all %d of the Missed feed", len(out), len(feed))
	}
	if out[0].id != "m313" || out[0].sourceURL == "" {
		t.Fatalf("first = %+v, want the newest upload m313 with its source", out[0])
	}
}

func TestRecentSubscriptionVideosUnknownPublishTimeGoesLast(t *testing.T) {
	base := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	g := unionGateway(t, threeProfiles, &fakeRecsys{missed: map[string][]string{
		"u_a": {"undated", "old", "new"},
	}}, &fakeCatalog{published: map[string]time.Time{
		"old": base,
		"new": base.Add(time.Hour),
	}})
	if got, want := candIDs(g.recentSubscriptionVideos(context.Background())), "new,old,undated"; got != want {
		t.Fatalf("order = %s, want %s", got, want)
	}
}

// --- QA: sizing a video from its source track's tail ------------------------

// qaVTTTime renders seconds as a yt-dlp style hh:mm:ss.mmm timestamp.
func qaVTTTime(sec float64) string {
	total := int(sec)
	ms := int((sec - float64(total)) * 1000)
	return fmt.Sprintf("%02d:%02d:%02d.%03d", total/3600, (total%3600)/60, total%60, ms)
}

// writeVTT writes a track of n filler cues one second apart, each with text of
// the given padding, followed by a final cue ending at lastEnd.
func writeVTT(t *testing.T, path string, n, pad int, lastEnd float64) {
	t.Helper()
	var b strings.Builder
	b.WriteString("WEBVTT\nKind: captions\nLanguage: en\n\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "%s --> %s\nline %d %s\n\n",
			qaVTTTime(float64(i)), qaVTTTime(float64(i)+1), i, strings.Repeat("x", pad))
	}
	fmt.Fprintf(&b, "%s --> %s align:start position:0%%\nthe end\n", qaVTTTime(lastEnd-2), qaVTTTime(lastEnd))
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestColdVideoSecondsLargeFileReturnsFinalCueNotAnEarlierOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.en.vtt")
	// Filler ends at ~600s, the real last cue at 2500s. The file is far past 8KB,
	// so the head's cues are out of the window and only the tail may decide.
	writeVTT(t, path, 600, 30, 2500)
	if info, _ := os.Stat(path); info.Size() <= 8<<10 {
		t.Fatalf("fixture must exceed the 8KB window, is %d bytes", info.Size())
	}
	if got := coldVideoSeconds(path); got != 2500 {
		t.Fatalf("coldVideoSeconds = %v, want 2500 (the last cue, not an earlier one)", got)
	}
}

func TestColdVideoSecondsIsRightAtEveryTailAlignment(t *testing.T) {
	// The window starts at an arbitrary byte, so its first line is usually a cut
	// fragment. Vary the text width so the cut lands in every position of a cue
	// block, including inside a timing line; the answer must not move.
	dir := t.TempDir()
	for pad := 0; pad < 60; pad++ {
		path := filepath.Join(dir, fmt.Sprintf("p%d.vtt", pad))
		writeVTT(t, path, 400, pad, 3000)
		if got := coldVideoSeconds(path); got != 3000 {
			t.Fatalf("pad %d: coldVideoSeconds = %v, want 3000", pad, got)
		}
	}
}

func TestColdVideoSecondsFileExactlyAtTheWindowEdge(t *testing.T) {
	// Sizes 8191..8194 straddle the "seek only when larger than 8KB" branch.
	dir := t.TempDir()
	head := "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\n"
	tailCue := "\n00:41:10.000 --> 00:41:15.000\nend\n"
	for _, size := range []int{8<<10 - 1, 8 << 10, 8<<10 + 1, 8<<10 + 2} {
		pad := size - len(head) - len(tailCue)
		body := head + strings.Repeat("a", pad-1) + "\n" + tailCue
		// Keep the padding on its own line so it is text, not a timing line.
		body = body[:size]
		path := filepath.Join(dir, fmt.Sprintf("e%d.vtt", size))
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := coldVideoSeconds(path); got != 41*60+15 {
			t.Fatalf("size %d: coldVideoSeconds = %v, want %v", size, got, 41*60+15)
		}
	}
}

func TestColdVideoSecondsStripsCueSettingsAndLineEndings(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name, vtt string
		want      float64
	}{
		{"settings", "WEBVTT\n\n00:41:10.000 --> 00:41:15.000 align:start position:0%\nx\n", 2475},
		{"crlf", "WEBVTT\r\n\r\n00:41:10.000 --> 00:41:15.000\r\nx\r\n", 2475},
		{"crlf with settings", "WEBVTT\r\n\r\n00:41:10.000 --> 00:41:15.000 align:start\r\nx\r\n", 2475},
		{"tab before settings", "WEBVTT\n\n00:41:10.000 --> 00:41:15.000\talign:start\nx\n", 2475},
		{"no trailing newline", "WEBVTT\n\n00:00:01.000 --> 00:00:09.250", 9.25},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := filepath.Join(dir, strings.ReplaceAll(c.name, " ", "_")+".vtt")
			if err := os.WriteFile(p, []byte(c.vtt), 0o644); err != nil {
				t.Fatal(err)
			}
			if got := coldVideoSeconds(p); got != c.want {
				t.Fatalf("coldVideoSeconds = %v, want %v", got, c.want)
			}
		})
	}
}

func TestColdVideoSecondsIgnoresArrowInSubtitleText(t *testing.T) {
	// A speaker's text can contain "-->" (a diagram, an arrow). It is not a
	// timing line and must neither raise nor zero the answer.
	p := filepath.Join(t.TempDir(), "arrow.vtt")
	vtt := "WEBVTT\n\n00:10:00.000 --> 00:10:05.000\nsend a --> b then c --> d\n\n" +
		"00:10:06.000 --> 00:10:09.000\n-->\n\n" +
		"00:10:10.000 --> 00:10:12.500\nuse x --> to point\n"
	if err := os.WriteFile(p, []byte(vtt), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := coldVideoSeconds(p); got != 612.5 {
		t.Fatalf("coldVideoSeconds = %v, want 612.5", got)
	}
}

func TestColdVideoSecondsUnreadableSizesAsShort(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.vtt")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	headerOnly := filepath.Join(dir, "header.vtt")
	if err := os.WriteFile(headerOnly, []byte("WEBVTT\n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]string{
		"empty file":  empty,
		"header only": headerOnly,
		"missing":     filepath.Join(dir, "nope.vtt"),
		"a directory": dir,
	} {
		if got := coldVideoSeconds(p); got != 0 {
			t.Errorf("%s: coldVideoSeconds = %v, want 0", name, got)
		}
	}
}

func TestColdVideoSecondsCueBlockLargerThanWindowUndersizes(t *testing.T) {
	// Accepted tradeoff, pinned so a change to it is deliberate: when the last
	// cue's text alone is longer than the 8KB window, its timing line is outside
	// the window, so the video is sized short (0) and is translated early rather
	// than skipped. Real caption cues are a few hundred bytes, so this needs a
	// pathological track.
	p := filepath.Join(t.TempDir(), "huge.vtt")
	vtt := "WEBVTT\n\n00:45:00.000 --> 00:45:05.000\n" + strings.Repeat("blah ", 4000) + "\n"
	if err := os.WriteFile(p, []byte(vtt), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := coldVideoSeconds(p); got != 0 {
		t.Fatalf("a timing line outside the window sizes as short (0), got %v", got)
	}
}

func TestColdCandidatesPutsLongVideosLastByTheirTrackLength(t *testing.T) {
	root := t.TempDir()
	base := time.Now().Add(-time.Hour)
	mk := func(id string, lastEnd float64, age time.Duration) {
		dir := filepath.Join(root, id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		track := filepath.Join(dir, "1080p.mp4.en.vtt")
		writeVTT(t, track, 300, 20, lastEnd)
		mt := base.Add(age)
		if err := os.Chtimes(track, mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	// Caption age: larger is fresher. The two long videos are the freshest.
	mk("shortOld", 300, 1*time.Minute)
	mk("shortNew", 600, 2*time.Minute)
	mk("justUnder", 40*60-1, 3*time.Minute) // 39:59 is still short
	mk("exactlyLong", 40*60, 4*time.Minute) // the boundary is long (>=)
	mk("longNew", 90*60, 5*time.Minute)

	g := &Gateway{
		mediaRoot: root, configDir: t.TempDir(),
		hot: newHotActivity(), narration: newNarrationRegistry(),
	}
	got := strings.Join(coldCandidateIDs(g), ",")
	want := "justUnder,shortNew,shortOld,longNew,exactlyLong"
	if got != want {
		t.Fatalf("sweep order = %s, want %s", got, want)
	}
}

func TestColdCandidatesKeepsALongVideoWithNoReadableTrackSizeAsShort(t *testing.T) {
	// A source track that cannot be sized is queued as short, never dropped.
	root := t.TempDir()
	dir := filepath.Join(root, "vid")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "1080p.mp4.en.vtt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	g := &Gateway{
		mediaRoot: root, configDir: t.TempDir(),
		hot: newHotActivity(), narration: newNarrationRegistry(),
	}
	if ids := coldCandidateIDs(g); len(ids) != 1 || ids[0] != "vid" {
		t.Fatalf("an unsizable video must still be a candidate, got %v", ids)
	}
}

// --- QA: the household-wide caption prefetch union --------------------------

// flakyRecsys serves each profile's feed, fails for the ids in fail, and
// records which accounts were asked.
type flakyRecsys struct {
	fakeRecsys
	fail  map[string]bool
	asked []string
}

func (f *flakyRecsys) GetMissed(ctx context.Context, req *connect.Request[recsysv1.GetMissedRequest]) (*connect.Response[recsysv1.GetMissedResponse], error) {
	f.asked = append(f.asked, req.Msg.GetUserId())
	if f.fail[req.Msg.GetUserId()] {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("recsys down"))
	}
	return f.fakeRecsys.GetMissed(ctx, req)
}

// recordingCatalog remembers the ids it was asked for.
type recordingCatalog struct {
	fakeCatalog
	asked  []string
	called bool
}

func (r *recordingCatalog) BatchGetVideos(ctx context.Context, req *connect.Request[catalogv1.BatchGetVideosRequest]) (*connect.Response[catalogv1.BatchGetVideosResponse], error) {
	r.called = true
	r.asked = append(r.asked, req.Msg.GetVideoIds()...)
	return r.fakeCatalog.BatchGetVideos(ctx, req)
}

func unionGateway(t *testing.T, profilesJSON string, recsys recsysv1connect.RecommendationServiceClient, cat catalogv1connect.CatalogServiceClient) *Gateway {
	t.Helper()
	dir := t.TempDir()
	if profilesJSON != "" {
		if err := os.WriteFile(filepath.Join(dir, "profiles.json"), []byte(profilesJSON), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return &Gateway{configDir: dir, logger: discardLogger(), recsys: recsys, catalog: cat}
}

func candIDs(c []coldPrefetchCand) string {
	out := make([]string, len(c))
	for i, x := range c {
		out[i] = x.id
	}
	return strings.Join(out, ",")
}

const threeProfiles = `[{"id":"u_a","name":"A"},{"id":"u_b","name":"B"},{"id":"u_c","name":"C"}]`

func TestRecentSubscriptionVideosSkipsAFailingProfileOnly(t *testing.T) {
	rs := &flakyRecsys{
		fakeRecsys: fakeRecsys{missed: map[string][]string{
			"u_a": {"a1", "a2"}, "u_b": {"b1"}, "u_c": {"c1"},
		}},
		fail: map[string]bool{"u_b": true},
	}
	g := unionGateway(t, threeProfiles, rs, &fakeCatalog{})
	got := candIDs(g.recentSubscriptionVideos(context.Background()))
	if want := "a1,a2,c1"; got != want {
		t.Fatalf("videos = %s, want %s (B failed, the others still contribute)", got, want)
	}
	if len(rs.asked) != 3 {
		t.Fatalf("every profile should be asked once, asked %v", rs.asked)
	}
}

func TestRecentSubscriptionVideosEveryProfileFailingIsNoCandidates(t *testing.T) {
	cat := &recordingCatalog{}
	rs := &flakyRecsys{fail: map[string]bool{"u_a": true, "u_b": true, "u_c": true}}
	g := unionGateway(t, threeProfiles, rs, cat)
	if out := g.recentSubscriptionVideos(context.Background()); out != nil {
		t.Fatalf("want nil, got %v", candIDs(out))
	}
	if cat.called {
		t.Fatal("with nothing to look up the catalog must not be asked")
	}
}

func TestRecentSubscriptionVideosAllEmptyFeedsIsNilWithoutACatalogCall(t *testing.T) {
	cat := &recordingCatalog{}
	g := unionGateway(t, threeProfiles, &fakeRecsys{missed: map[string][]string{}}, cat)
	if out := g.recentSubscriptionVideos(context.Background()); out != nil {
		t.Fatalf("want nil, got %v", candIDs(out))
	}
	if cat.called {
		t.Fatal("empty feeds must not reach the catalog")
	}
}

func TestRecentSubscriptionVideosSkipsBlankProfileIDsAndBlankVideoIDs(t *testing.T) {
	cat := &recordingCatalog{}
	rs := &flakyRecsys{fakeRecsys: fakeRecsys{missed: map[string][]string{
		"u_a": {"", "a1"}, // a ranked row with no id is not a candidate
		"":    {"ghost"},
		"  ":  {"ghost2"},
	}}}
	profiles := `[{"id":"","name":"Nobody"},{"id":"  ","name":"Blank"},{"id":"u_a","name":"A"}]`
	g := unionGateway(t, profiles, rs, cat)
	got := candIDs(g.recentSubscriptionVideos(context.Background()))
	if got != "a1" {
		t.Fatalf("order = %q, want only a1", got)
	}
	for _, id := range rs.asked {
		if strings.TrimSpace(id) == "" {
			t.Fatalf("a blank profile id was sent to recsys: %q", id)
		}
	}
	for _, id := range cat.asked {
		if id == "" || strings.HasPrefix(id, "ghost") {
			t.Fatalf("catalog was asked for %q", id)
		}
	}
}

func TestRecentSubscriptionVideosWithoutProfilesFileUsesTheDevUser(t *testing.T) {
	// A household that predates profiles has one user id holding all history;
	// that account's feed is still pre-translated.
	g := unionGateway(t, "", &fakeRecsys{missed: map[string][]string{"u_dev": {"d1", "d2"}}}, &fakeCatalog{})
	g.devUserID = "u_dev"
	if got := candIDs(g.recentSubscriptionVideos(context.Background())); got != "d1,d2" {
		t.Fatalf("order = %q, want d1,d2", got)
	}
	// And with no dev user either, there is nobody to ask.
	g2 := unionGateway(t, "", &fakeRecsys{missed: map[string][]string{"": {"ghost"}}}, &fakeCatalog{})
	if out := g2.recentSubscriptionVideos(context.Background()); out != nil {
		t.Fatalf("no profiles and no dev user must be nil, got %v", candIDs(out))
	}
}

func TestRecentSubscriptionVideosCandidateCarriesItsOwnSourceURL(t *testing.T) {
	g := unionGateway(t, threeProfiles, &fakeRecsys{missed: map[string][]string{
		"u_a": {"a1"}, "u_b": {"b1"},
	}}, &fakeCatalog{})
	for _, c := range g.recentSubscriptionVideos(context.Background()) {
		if want := "https://yt/" + c.id; c.sourceURL != want {
			t.Fatalf("%s source = %q, want %q", c.id, c.sourceURL, want)
		}
	}
}

// fakeIngest records the caption fetches it is asked for.
type fakeIngest struct {
	ingestv1connect.IngestServiceClient
	fetched []string
}

func (f *fakeIngest) FetchSubtitles(_ context.Context, req *connect.Request[ingestv1.FetchSubtitlesRequest]) (*connect.Response[ingestv1.FetchSubtitlesResponse], error) {
	f.fetched = append(f.fetched, strings.TrimPrefix(req.Msg.GetUrl(), "https://yt/"))
	return connect.NewResponse(&ingestv1.FetchSubtitlesResponse{}), nil
}

// prefetchGateway is a gateway with one profile whose Missed feed is feed, an
// empty library, and an ingest that records what it is asked to fetch.
func prefetchGateway(t *testing.T, feed []string, cat *fakeCatalog) (*Gateway, *fakeIngest) {
	t.Helper()
	g := unionGateway(t, `[{"id":"u_a","name":"A"}]`, &fakeRecsys{missed: map[string][]string{"u_a": feed}}, cat)
	g.mediaRoot = t.TempDir()
	g.coldTranslate, g.hot, g.narration = newColdRegistry(), newHotActivity(), newNarrationRegistry()
	ing := &fakeIngest{}
	g.ingest = ing
	return g, ing
}

func TestColdPrefetchFetchesOnlyEnoughToKeepTheSweepBusy(t *testing.T) {
	// 2,315 uploads were waiting for captions on 2026-12-03 while cold translated
	// a few dozen videos a day. Fetching three a minute regardless would ask
	// YouTube some 4,300 times a day for captions that wait days to be read.
	base := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	feed := []string{"n1", "n2", "n3", "n4", "n5", "n6"}
	published := map[string]time.Time{}
	for i, id := range feed {
		published[id] = base.Add(-time.Duration(i) * time.Hour)
	}
	for _, tc := range []struct {
		waiting int
		want    string
	}{
		{0, "n1,n2,n3"},
		{3, "n1,n2"},
		{4, "n1"},
		{5, ""},
		{8, ""},
	} {
		t.Run(fmt.Sprintf("%d waiting", tc.waiting), func(t *testing.T) {
			g, ing := prefetchGateway(t, feed, &fakeCatalog{published: published})
			for i := 0; i < tc.waiting; i++ {
				addSweepVideo(t, g.mediaRoot, fmt.Sprintf("disk%d", i), 3, 60, base)
			}

			g.coldPrefetchCaptions(context.Background())

			if got := strings.Join(ing.fetched, ","); got != tc.want {
				t.Fatalf("fetched %q, want %q", got, tc.want)
			}
			if got, want := g.coldTranslate.snapshot().AwaitingCaptions, len(feed)-len(ing.fetched); got != want {
				t.Fatalf("awaiting = %d, want %d", got, want)
			}
		})
	}
}

func TestColdPrefetchStopsAtTheHourlyCap(t *testing.T) {
	// A Vietnamese upload, a premiere or a video with no caption never joins the
	// queue, so the queue alone does not slow the fetching. On 2026-12-03 four
	// of the first six fetched were Vietnamese, and the sixth was refused with
	// HTTP 429.
	now := time.Now()
	for _, tc := range []struct {
		name      string
		recent    int
		hourAgo   int
		wantCount int
	}{
		{"room for three", 10, 0, 3},
		{"one under the cap", coldPrefetchPerHour - 1, 0, 1},
		{"at the cap", coldPrefetchPerHour, 0, 0},
		{"older asks do not count", 0, coldPrefetchPerHour, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, ing := prefetchGateway(t, []string{"n1", "n2", "n3", "n4"}, &fakeCatalog{})
			for i := 0; i < tc.recent; i++ {
				g.captionsAsked.claimFor(fmt.Sprintf("https://yt/recent%d", i), now.Add(-30*time.Minute), coldPrefetchCooldown)
			}
			for i := 0; i < tc.hourAgo; i++ {
				g.captionsAsked.claimFor(fmt.Sprintf("https://yt/old%d", i), now.Add(-61*time.Minute), coldPrefetchCooldown)
			}

			g.coldPrefetchCaptions(context.Background())

			if len(ing.fetched) != tc.wantCount {
				t.Fatalf("fetched %v, want %d", ing.fetched, tc.wantCount)
			}
		})
	}
}

func TestRecentSubscriptionVideosLeavesOutChannelsThatSpeakVietnamese(t *testing.T) {
	// On 2026-12-03, 1,460 of the 2,316 uploads waiting for captions came from
	// channels whose videos speak Vietnamese: nothing to translate, and each one
	// still a request to YouTube.
	feed := []string{"vi1", "en1", "new1", "vi2"}
	cat := &fakeCatalog{
		channelOf:   map[string]string{"vi1": "c_vi", "vi2": "c_vi", "en1": "c_en", "new1": "c_new"},
		channelLang: map[string]string{"c_vi": "vi", "c_en": "en"},
	}
	g := unionGateway(t, `[{"id":"u_a","name":"A"}]`, &fakeRecsys{missed: map[string][]string{"u_a": feed}}, cat)
	if got, want := candIDs(g.recentSubscriptionVideos(context.Background())), "en1,new1"; got != want {
		t.Fatalf("candidates = %s, want %s (a channel not yet known stays in)", got, want)
	}

	cat.langErr = connect.NewError(connect.CodeUnimplemented, errors.New("old catalog"))
	if got, want := candIDs(g.recentSubscriptionVideos(context.Background())), "en1,new1,vi1,vi2"; got != want {
		t.Fatalf("with no languages to go on, candidates = %s, want all of %s", got, want)
	}
}
