package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
)

// fakeSidecar answers every translate batch with "vi " + the line, records the
// lines it was asked for in order, and runs afterBatch once each batch has been
// answered, so a test can change the library between two batches of a pass.
type fakeSidecar struct {
	mu         sync.Mutex
	asked      []string
	batches    int
	afterBatch func(n int)
}

func (f *fakeSidecar) RoundTrip(req *http.Request) (*http.Response, error) {
	var body struct {
		Cues []string `json:"cues"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return nil, err
	}
	out := make([]string, len(body.Cues))
	for i, c := range body.Cues {
		out[i] = "vi " + c
	}
	f.mu.Lock()
	f.batches++
	n := f.batches
	f.asked = append(f.asked, body.Cues...)
	hook := f.afterBatch
	f.mu.Unlock()
	if hook != nil {
		hook(n)
	}
	blob, _ := json.Marshal(sidecarBatchResponse{Translations: out})
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(blob)), Header: http.Header{}}, nil
}

// videosAsked is the order in which videos reached the sidecar, one entry per
// run of consecutive lines from the same video.
func (f *fakeSidecar) videosAsked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var runs []string
	for _, line := range f.asked {
		id := strings.SplitN(line, " ", 2)[0]
		if len(runs) == 0 || runs[len(runs)-1] != id {
			runs = append(runs, id)
		}
	}
	return runs
}

func (f *fakeSidecar) duplicates() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	seen := map[string]bool{}
	var dup []string
	for _, line := range f.asked {
		if seen[line] {
			dup = append(dup, line)
		}
		seen[line] = true
	}
	return dup
}

const sweepHotModel = "hot-model"

func sweepGateway(t *testing.T, sidecar *fakeSidecar) *Gateway {
	t.Helper()
	cfgDir := t.TempDir()
	cfg := `{"baseUrl":"http://router/v1","model":"` + sweepHotModel + `"}`
	if err := os.WriteFile(filepath.Join(cfgDir, "translate-config.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	return &Gateway{
		mediaRoot: t.TempDir(), configDir: cfgDir, logger: discardLogger(),
		streamClient:  &http.Client{Transport: sidecar},
		coldTranslate: newColdRegistry(), hot: newHotActivity(), narration: newNarrationRegistry(),
		catalog: &fakeCatalog{},
	}
}

// addSweepVideo puts a video with n English cues on disk, each line prefixed
// with the id so the sidecar's log says whose line it was, and dates its
// caption file at arrived. lastEnd sizes it: 40 minutes or more is long.
func addSweepVideo(t *testing.T, root, id string, n int, lastEnd float64, arrived time.Time) {
	t.Helper()
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for i := 0; i < n; i++ {
		start := lastEnd * float64(i) / float64(n)
		fmt.Fprintf(&b, "%s --> %s\n%s line %d.\n\n", qaVTTTime(start), qaVTTTime(start+1), id, i)
	}
	path := filepath.Join(dir, "1080p.mp4.en.vtt")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, arrived, arrived); err != nil {
		t.Fatal(err)
	}
}

func coldDone(root, id string) bool {
	_, err := os.Stat(filepath.Join(root, id, coldDoneMarker))
	return err == nil
}

func TestColdSweepLongVideoYieldsToAShortArrivalAndResumes(t *testing.T) {
	sidecar := &fakeSidecar{}
	g := sweepGateway(t, sidecar)
	addSweepVideo(t, g.mediaRoot, "long", 40, 50*60, time.Now().Add(-time.Hour))
	sidecar.afterBatch = func(n int) {
		if n == 1 {
			addSweepVideo(t, g.mediaRoot, "short", 5, 120, time.Now())
		}
	}

	if !g.coldTranslateSweepOnce(context.Background()) {
		t.Fatal("the sweep reached the sidecar and should report so")
	}

	if got := strings.Join(sidecar.videosAsked(), ","); got != "long,short,long" {
		t.Fatalf("videos in the order the sidecar saw them = %s, want long,short,long", got)
	}
	if dup := sidecar.duplicates(); len(dup) > 0 {
		t.Fatalf("lines translated twice after resuming: %v", dup)
	}
	if !coldDone(g.mediaRoot, "short") || !coldDone(g.mediaRoot, "long") {
		t.Fatal("both videos should be finished by the end of the pass")
	}
	for _, f := range g.coldTranslate.snapshot().Finished {
		if f.State != "done" {
			t.Fatalf("a yield is not a finished entry: %+v", f)
		}
	}
}

func TestColdSweepNewerShortVideoGoesFirstEvenOverAShortOneInHand(t *testing.T) {
	sidecar := &fakeSidecar{}
	g := sweepGateway(t, sidecar)
	addSweepVideo(t, g.mediaRoot, "older", 30, 300, time.Now().Add(-time.Hour))
	sidecar.afterBatch = func(n int) {
		if n == 1 {
			addSweepVideo(t, g.mediaRoot, "newer", 5, 120, time.Now())
		}
	}

	g.coldTranslateSweepOnce(context.Background())

	if got := strings.Join(sidecar.videosAsked(), ","); got != "older,newer,older" {
		t.Fatalf("order = %s, want older,newer,older", got)
	}
}

func TestColdSweepNewLongVideoDoesNotInterruptAShortOne(t *testing.T) {
	sidecar := &fakeSidecar{}
	g := sweepGateway(t, sidecar)
	addSweepVideo(t, g.mediaRoot, "short", 30, 300, time.Now().Add(-time.Hour))
	sidecar.afterBatch = func(n int) {
		if n == 1 {
			addSweepVideo(t, g.mediaRoot, "long", 5, 50*60, time.Now())
		}
	}

	g.coldTranslateSweepOnce(context.Background())

	if got := strings.Join(sidecar.videosAsked(), ","); got != "short,long" {
		t.Fatalf("order = %s, want short,long", got)
	}
}

func TestColdSweepLeavesAVideoToTheViewerWhoOpensIt(t *testing.T) {
	sidecar := &fakeSidecar{}
	g := sweepGateway(t, sidecar)
	addSweepVideo(t, g.mediaRoot, "long", 40, 50*60, time.Now().Add(-time.Hour))
	sidecar.afterBatch = func(n int) {
		if n == 1 {
			g.hot.mark("long")
		}
	}

	g.coldTranslateSweepOnce(context.Background())

	if sidecar.batches != 1 {
		t.Fatalf("cold should stop at the batch after the viewer opened the video, ran %d batches", sidecar.batches)
	}
	if coldDone(g.mediaRoot, "long") {
		t.Fatal("a video handed to the viewer is not finished")
	}
	// The browser reads its cache by the SHA1 of each line. What cold did before
	// handing over must be there under that key, or the viewer redoes it.
	cached, err := readNarrationCache(g.mediaRoot, "long", narrationPartition(sweepHotModel, ""))
	if err != nil {
		t.Fatal(err)
	}
	first := sidecar.asked[0]
	if cached[cueHash(first)] != "vi "+first {
		t.Fatalf("the line cold translated is not in the cache under its hash: %q", first)
	}
}

func TestColdSweepDoesNotSpinOnAVideoItCannotRead(t *testing.T) {
	sidecar := &fakeSidecar{}
	g := sweepGateway(t, sidecar)
	addSweepVideo(t, g.mediaRoot, "locked", 5, 120, time.Now())
	track := filepath.Join(g.mediaRoot, "locked", "1080p.mp4.en.vtt")
	if err := os.Chmod(track, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(track, 0o644) })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	g.coldTranslateSweepOnce(ctx)
	if ctx.Err() != nil {
		t.Fatal("the pass kept retrying a video it cannot read instead of ending")
	}
}

func TestColdCandidatesOrderByWhenTheCaptionArrivedNotTheFolder(t *testing.T) {
	g := sweepGateway(t, &fakeSidecar{})
	now := time.Now()
	addSweepVideo(t, g.mediaRoot, "earlier", 5, 120, now.Add(-2*time.Hour))
	addSweepVideo(t, g.mediaRoot, "later", 5, 120, now.Add(-time.Hour))
	// Cold's own cache write into "earlier" moved its folder to now.
	if err := os.Chtimes(filepath.Join(g.mediaRoot, "earlier"), now, now); err != nil {
		t.Fatal(err)
	}

	if got := strings.Join(coldCandidateIDs(g), ","); got != "later,earlier" {
		t.Fatalf("order = %s, want later,earlier", got)
	}
}

func TestColdStatusListsTheWholeQueueInOrder(t *testing.T) {
	sidecar := &fakeSidecar{}
	g := sweepGateway(t, sidecar)
	now := time.Now()
	addSweepVideo(t, g.mediaRoot, "long", 5, 50*60, now)
	for i := 0; i < 5; i++ {
		addSweepVideo(t, g.mediaRoot, fmt.Sprintf("short%d", i), 5, 120, now.Add(-time.Duration(i)*time.Minute))
	}
	var seen coldStatus
	sidecar.afterBatch = func(n int) {
		if n == 1 {
			seen = g.coldTranslate.snapshot()
		}
	}

	g.coldTranslateSweepOnce(context.Background())

	var ids []string
	for _, q := range seen.Queue {
		ids = append(ids, q.VideoID)
		if q.Long != (q.VideoID == "long") {
			t.Fatalf("%s marked long=%v", q.VideoID, q.Long)
		}
	}
	if got := strings.Join(ids, ","); got != "short0,short1,short2,short3,short4,long" {
		t.Fatalf("queue = %s", got)
	}
	if after := g.coldTranslate.snapshot().Queue; len(after) != 0 {
		t.Fatalf("an emptied queue should read empty, got %+v", after)
	}
}

func TestColdRegistryDoneLeavesTheQueue(t *testing.T) {
	r := newColdRegistry()
	r.setQueue([]coldQueued{{VideoID: "v1"}, {VideoID: "v2"}})
	r.begin("v1", "T", 10)
	r.finish("done", "")
	if q := r.snapshot().Queue; len(q) != 1 || q[0].VideoID != "v2" {
		t.Fatalf("a finished video should leave the queue at once: %+v", q)
	}
	r.begin("v2", "T", 10)
	r.finish("failed", "unreachable")
	if q := r.snapshot().Queue; len(q) != 1 {
		t.Fatalf("a failed video still needs doing: %+v", q)
	}
}

func TestColdRegistryYieldLeavesNoLogEntry(t *testing.T) {
	r := newColdRegistry()
	r.begin("v1", "T", 10)
	r.yield()
	snap := r.snapshot()
	if snap.Current != nil || len(snap.Finished) != 0 {
		t.Fatalf("a yielded video is neither in hand nor finished: %+v", snap)
	}
}

func TestColdAwaitingCaptionsCountsOnlyThoseNotAskedYet(t *testing.T) {
	var asked askedRecently
	now := time.Now()
	asked.claimFor("https://yt/a", now, coldPrefetchCooldown)
	cands := []coldPrefetchCand{
		{id: "a", sourceURL: "https://yt/a"},
		{id: "b", sourceURL: "https://yt/b"},
		{id: "c", sourceURL: "https://yt/c"},
	}
	if n := coldAwaitingCaptions(cands, &asked, now); n != 2 {
		t.Fatalf("awaiting = %d, want 2", n)
	}
	if n := coldAwaitingCaptions(cands, &asked, now.Add(coldPrefetchCooldown)); n != 3 {
		t.Fatalf("past the cooldown a video is waiting again: %d", n)
	}
}

func coldCandidateIDs(g *Gateway) []string {
	var ids []string
	for _, c := range g.coldCandidates() {
		ids = append(ids, c.id)
	}
	return ids
}

type titledCatalog struct {
	fakeCatalog
	asked [][]string
}

func (c *titledCatalog) BatchGetVideos(_ context.Context, req *connect.Request[catalogv1.BatchGetVideosRequest]) (*connect.Response[catalogv1.BatchGetVideosResponse], error) {
	c.asked = append(c.asked, req.Msg.GetVideoIds())
	var vids []*catalogv1.Video
	for _, id := range req.Msg.GetVideoIds() {
		vids = append(vids, &catalogv1.Video{Id: id, Title: "Title of " + id})
	}
	return connect.NewResponse(&catalogv1.BatchGetVideosResponse{Videos: vids}), nil
}

// The queue is scanned again between every batch, so the catalog must not be
// asked to name the whole queue each time: only videos that arrived since.
func TestColdRescanAsksTheCatalogOnlyAboutNewArrivals(t *testing.T) {
	g := sweepGateway(t, &fakeSidecar{})
	cat := &titledCatalog{}
	g.catalog = cat
	addSweepVideo(t, g.mediaRoot, "first", 5, 120, time.Now().Add(-time.Hour))
	g.coldRescan(context.Background(), map[string]bool{})
	addSweepVideo(t, g.mediaRoot, "second", 5, 120, time.Now())
	g.coldRescan(context.Background(), map[string]bool{})

	if len(cat.asked) != 2 || len(cat.asked[1]) != 1 || cat.asked[1][0] != "second" {
		t.Fatalf("catalog asked %v, want the second rescan to ask only for [second]", cat.asked)
	}
	got := map[string]string{}
	for _, q := range g.coldTranslate.snapshot().Queue {
		got[q.VideoID] = q.Title
	}
	if got["first"] != "Title of first" || got["second"] != "Title of second" {
		t.Fatalf("queue titles %v", got)
	}
}
