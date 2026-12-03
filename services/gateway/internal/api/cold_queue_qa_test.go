package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// qaFlaky fails the requests fail() names (by 1-based call number, failed ones
// included) as a transport error, and passes the rest to the fake sidecar.
type qaFlaky struct {
	inner *fakeSidecar
	mu    sync.Mutex
	calls int
	fail  func(n int) bool
}

func (f *qaFlaky) RoundTrip(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.calls++
	n := f.calls
	f.mu.Unlock()
	if f.fail != nil && f.fail(n) {
		return nil, errors.New("connection refused")
	}
	return f.inner.RoundTrip(req)
}

func qaPartition() string { return narrationPartition(sweepHotModel, "") }

func qaCache(t *testing.T, g *Gateway, id string) map[string]string {
	t.Helper()
	c, err := readNarrationCache(g.mediaRoot, id, qaPartition())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// qaAskedFor is the lines of one video the sidecar was asked, in order.
func qaAskedFor(s *fakeSidecar, id string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, l := range s.asked {
		if strings.HasPrefix(l, id+" ") {
			out = append(out, l)
		}
	}
	return out
}

func qaCue(id string, i int) string { return fmt.Sprintf("%s line %d.", id, i) }

func qaSetEnabled(t *testing.T, g *Gateway, on bool) {
	t.Helper()
	blob, _ := json.Marshal(coldTranslateConfig{Model: "m", Enabled: on})
	if err := os.WriteFile(g.coldConfigPath(), blob, 0o644); err != nil {
		t.Fatal(err)
	}
}

func qaOrder(s *fakeSidecar) string { return strings.Join(s.videosAsked(), ",") }

// ---- ordering ---------------------------------------------------------------

func TestQAColdTwoLongVideosGoNewestCaptionFirstWithoutInterleaving(t *testing.T) {
	s := &fakeSidecar{}
	g := sweepGateway(t, s)
	now := time.Now()
	addSweepVideo(t, g.mediaRoot, "longOld", 40, 50*60, now.Add(-2*time.Hour))
	addSweepVideo(t, g.mediaRoot, "longNew", 40, 50*60, now.Add(-time.Hour))

	g.coldTranslateSweepOnce(context.Background())

	if got := qaOrder(s); got != "longNew,longOld" {
		t.Fatalf("order = %s, want longNew,longOld (no interleaving)", got)
	}
	if d := s.duplicates(); len(d) > 0 {
		t.Fatalf("duplicates: %v", d)
	}
}

func TestQAColdNewerLongArrivalTakesOverFromAnOlderLongAndBothFinishWithoutRepeats(t *testing.T) {
	s := &fakeSidecar{}
	g := sweepGateway(t, s)
	addSweepVideo(t, g.mediaRoot, "longOld", 40, 50*60, time.Now().Add(-time.Hour))
	s.afterBatch = func(n int) {
		if n == 1 {
			addSweepVideo(t, g.mediaRoot, "longNew", 40, 50*60, time.Now())
		}
	}

	g.coldTranslateSweepOnce(context.Background())

	if got := qaOrder(s); got != "longOld,longNew,longOld" {
		t.Fatalf("order = %s", got)
	}
	if d := s.duplicates(); len(d) > 0 {
		t.Fatalf("duplicates: %v", d)
	}
	if !coldDone(g.mediaRoot, "longOld") || !coldDone(g.mediaRoot, "longNew") {
		t.Fatal("both long videos should be done")
	}
}

func TestQAColdSeveralShortsArrivingTogetherAreTakenNewestFirstThenTheLongResumes(t *testing.T) {
	s := &fakeSidecar{}
	g := sweepGateway(t, s)
	now := time.Now()
	addSweepVideo(t, g.mediaRoot, "long", 40, 50*60, now.Add(-time.Hour))
	s.afterBatch = func(n int) {
		if n == 1 {
			addSweepVideo(t, g.mediaRoot, "s1", 4, 120, now.Add(-3*time.Minute))
			addSweepVideo(t, g.mediaRoot, "s2", 4, 120, now.Add(-2*time.Minute))
			addSweepVideo(t, g.mediaRoot, "s3", 4, 120, now.Add(-1*time.Minute))
		}
	}

	g.coldTranslateSweepOnce(context.Background())

	if got := qaOrder(s); got != "long,s3,s2,s1,long" {
		t.Fatalf("order = %s, want long,s3,s2,s1,long", got)
	}
	if d := s.duplicates(); len(d) > 0 {
		t.Fatalf("duplicates: %v", d)
	}
	for _, id := range []string{"long", "s1", "s2", "s3"} {
		if !coldDone(g.mediaRoot, id) {
			t.Fatalf("%s not done", id)
		}
	}
}

func TestQAColdAStreamOfNewerShortsNeverMakesColdAskALineTwice(t *testing.T) {
	s := &fakeSidecar{}
	g := sweepGateway(t, s)
	now := time.Now()
	addSweepVideo(t, g.mediaRoot, "s1", 40, 300, now.Add(-time.Hour))
	s.afterBatch = func(n int) {
		switch n {
		case 1:
			addSweepVideo(t, g.mediaRoot, "s2", 40, 300, now.Add(-30*time.Minute))
		case 2:
			addSweepVideo(t, g.mediaRoot, "s3", 4, 300, now)
		}
	}

	g.coldTranslateSweepOnce(context.Background())

	if got := qaOrder(s); got != "s1,s2,s3,s2,s1" {
		t.Fatalf("order = %s, want s1,s2,s3,s2,s1", got)
	}
	if d := s.duplicates(); len(d) > 0 {
		t.Fatalf("duplicates: %v", d)
	}
}

func TestQAColdArrivalDuringTheLastBatchLetsTheVideoFinishThenTakesTheNewOne(t *testing.T) {
	s := &fakeSidecar{}
	g := sweepGateway(t, s)
	// 18 cues = a batch of 3, then the last batch of 15.
	addSweepVideo(t, g.mediaRoot, "long", 18, 50*60, time.Now().Add(-time.Hour))
	s.afterBatch = func(n int) {
		if n == 2 {
			addSweepVideo(t, g.mediaRoot, "short", 4, 120, time.Now())
		}
	}

	g.coldTranslateSweepOnce(context.Background())

	if got := qaOrder(s); got != "long,short" {
		t.Fatalf("order = %s, want long,short", got)
	}
	if !coldDone(g.mediaRoot, "long") || !coldDone(g.mediaRoot, "short") {
		t.Fatal("both should be done")
	}
	if n := len(qaAskedFor(s, "long")); n != 18 {
		t.Fatalf("long asked %d lines, want 18", n)
	}
}

// ---- resume, cache, markers --------------------------------------------------

func TestQAColdEveryLineAskedBeforeAYieldIsInTheBrowsersCacheBeforeTheOtherVideoRuns(t *testing.T) {
	s := &fakeSidecar{}
	g := sweepGateway(t, s)
	addSweepVideo(t, g.mediaRoot, "long", 40, 50*60, time.Now().Add(-time.Hour))
	var checked bool
	s.afterBatch = func(n int) {
		switch n {
		case 1:
			addSweepVideo(t, g.mediaRoot, "short", 4, 120, time.Now())
		case 2: // the short's first batch: the long is parked
			checked = true
			cache := qaCache(t, g, "long")
			lines := qaAskedFor(s, "long")
			if len(lines) == 0 {
				t.Error("long was never asked anything")
			}
			for _, l := range lines {
				if cache[cueHash(l)] != "vi "+l {
					t.Errorf("line %q is not under its hash in the cache", l)
				}
			}
			if coldDone(g.mediaRoot, "long") {
				t.Error("a parked video must not carry the done marker")
			}
			snap := g.coldTranslate.snapshot()
			if len(snap.Finished) != 0 {
				t.Errorf("a yield left a log entry: %+v", snap.Finished)
			}
			if snap.Current == nil || snap.Current.VideoID != "short" {
				t.Errorf("current should be the short, got %+v", snap.Current)
			}
		}
	}

	g.coldTranslateSweepOnce(context.Background())

	if !checked {
		t.Fatal("hook never ran")
	}
}

func TestQAColdAfterAFullPassEveryCueIsUnderItsHashAndTheMarkerIsWritten(t *testing.T) {
	s := &fakeSidecar{}
	g := sweepGateway(t, s)
	addSweepVideo(t, g.mediaRoot, "v", 33, 300, time.Now())

	g.coldTranslateSweepOnce(context.Background())

	cache := qaCache(t, g, "v")
	for i := 0; i < 33; i++ {
		c := qaCue("v", i)
		if cache[cueHash(c)] != "vi "+c {
			t.Fatalf("cue %d missing under its hash", i)
		}
	}
	if !coldDone(g.mediaRoot, "v") {
		t.Fatal("marker missing after a full pass")
	}
}

func TestQAColdSourceCaptionVanishingMidPassParksTheVideoThenResumesWithoutRepeats(t *testing.T) {
	s := &fakeSidecar{}
	g := sweepGateway(t, s)
	addSweepVideo(t, g.mediaRoot, "v", 40, 50*60, time.Now().Add(-time.Hour))
	src := filepath.Join(g.mediaRoot, "v", "1080p.mp4.en.vtt")
	s.afterBatch = func(n int) {
		if n == 1 {
			_ = os.Remove(src)
		}
	}

	if !g.coldTranslateSweepOnce(context.Background()) {
		t.Fatal("a vanished caption is not a service outage")
	}
	if coldDone(g.mediaRoot, "v") {
		t.Fatal("a video whose caption vanished must not be marked done")
	}
	snap := g.coldTranslate.snapshot()
	if snap.Current != nil || len(snap.Finished) != 0 || len(snap.Queue) != 0 {
		t.Fatalf("registry should be quiet: %+v", snap)
	}

	s.afterBatch = nil
	addSweepVideo(t, g.mediaRoot, "v", 40, 50*60, time.Now().Add(-time.Hour))
	g.coldTranslateSweepOnce(context.Background())
	if d := s.duplicates(); len(d) > 0 {
		t.Fatalf("lines re-asked after the caption came back: %v", d)
	}
	if !coldDone(g.mediaRoot, "v") {
		t.Fatal("should finish once the caption is back")
	}
}

func TestQAColdFailingSidecarMidVideoLeavesItFailedAndQueuedThenRecoveryResumesWithoutRepeats(t *testing.T) {
	inner := &fakeSidecar{}
	g := sweepGateway(t, inner)
	flaky := &qaFlaky{inner: inner, fail: func(n int) bool { return n == 3 }}
	g.streamClient = &http.Client{Transport: flaky}
	addSweepVideo(t, g.mediaRoot, "v", 40, 50*60, time.Now())

	if g.coldTranslateSweepOnce(context.Background()) {
		t.Fatal("an unreachable sidecar must report not reached")
	}
	if coldDone(g.mediaRoot, "v") {
		t.Fatal("no marker after a failed pass")
	}
	snap := g.coldTranslate.snapshot()
	if len(snap.Finished) != 1 || snap.Finished[0].State != "failed" {
		t.Fatalf("finished = %+v, want one failed entry", snap.Finished)
	}
	if len(snap.Queue) != 1 || snap.Queue[0].VideoID != "v" {
		t.Fatalf("a failed video stays queued: %+v", snap.Queue)
	}
	if snap.Current != nil {
		t.Fatalf("nothing should be in hand: %+v", snap.Current)
	}
	entries, _ := os.ReadDir(filepath.Join(g.mediaRoot, "v"))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".vtt") && e.Name() != "1080p.mp4.en.vtt" {
			t.Fatalf("a failed pass wrote a track: %s", e.Name())
		}
	}

	if !g.coldTranslateSweepOnce(context.Background()) {
		t.Fatal("recovery pass should reach the sidecar")
	}
	if d := inner.duplicates(); len(d) > 0 {
		t.Fatalf("lines asked twice across the outage: %v", d)
	}
	if !coldDone(g.mediaRoot, "v") {
		t.Fatal("recovery should finish the video")
	}
	snap = g.coldTranslate.snapshot()
	if len(snap.Finished) != 1 || snap.Finished[0].State != "done" || len(snap.Queue) != 0 {
		t.Fatalf("after recovery: finished=%+v queue=%+v", snap.Finished, snap.Queue)
	}
}

func TestQAColdCancelledMidVideoKeepsWhatWasDoneAndTheNextRunAsksOnlyTheRest(t *testing.T) {
	s := &fakeSidecar{}
	g := sweepGateway(t, s)
	addSweepVideo(t, g.mediaRoot, "v", 40, 50*60, time.Now())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.afterBatch = func(n int) {
		if n == 2 {
			cancel()
		}
	}

	g.coldTranslateSweepOnce(ctx)

	if coldDone(g.mediaRoot, "v") {
		t.Fatal("a cancelled pass is not done")
	}
	if snap := g.coldTranslate.snapshot(); snap.Current != nil {
		t.Fatalf("current should be cleared: %+v", snap.Current)
	}
	asked := len(qaAskedFor(s, "v"))
	if asked != narrationFirstBatch+narrationBatchSize {
		t.Fatalf("asked %d lines before cancel, want %d", asked, narrationFirstBatch+narrationBatchSize)
	}
	if cache := qaCache(t, g, "v"); len(cache) < asked {
		t.Fatalf("cache holds %d entries, want at least %d", len(cache), asked)
	}

	s.afterBatch = nil
	g.coldTranslateSweepOnce(context.Background())
	if d := s.duplicates(); len(d) > 0 {
		t.Fatalf("resumed run repeated lines: %v", d)
	}
	if !coldDone(g.mediaRoot, "v") {
		t.Fatal("second run should finish")
	}
}

func TestQAColdSwitchedOffMidPassNeverStartsTheNextVideo(t *testing.T) {
	s := &fakeSidecar{}
	g := sweepGateway(t, s)
	now := time.Now()
	addSweepVideo(t, g.mediaRoot, "a", 20, 300, now)
	addSweepVideo(t, g.mediaRoot, "b", 20, 300, now.Add(-time.Hour))
	s.afterBatch = func(n int) {
		if n == 1 {
			qaSetEnabled(t, g, false)
		}
	}

	g.coldTranslateSweepOnce(context.Background())

	if n := len(qaAskedFor(s, "b")); n != 0 {
		t.Fatalf("b was started after cold was switched off (%d lines)", n)
	}
}

func TestQAColdSwitchedOffMidVideoStopsAtTheNextBatchNotAtTheEndOfTheVideo(t *testing.T) {
	s := &fakeSidecar{}
	g := sweepGateway(t, s)
	addSweepVideo(t, g.mediaRoot, "long", 400, 50*60, time.Now())
	s.afterBatch = func(n int) {
		if n == 1 {
			qaSetEnabled(t, g, false)
		}
	}

	g.coldTranslateSweepOnce(context.Background())

	if s.batches > 2 {
		t.Fatalf("cold kept translating a long video for %d batches after being switched off", s.batches)
	}
}

// ---- the viewer --------------------------------------------------------------

func TestQAColdResumesAfterTheHotGraceWithoutAskingForLinesTheViewerAlreadyTranslated(t *testing.T) {
	s := &fakeSidecar{}
	g := sweepGateway(t, s)
	addSweepVideo(t, g.mediaRoot, "long", 40, 50*60, time.Now().Add(-time.Hour))
	s.afterBatch = func(n int) {
		if n == 1 {
			g.hot.mark("long")
		}
	}
	g.coldTranslateSweepOnce(context.Background())
	if s.batches != 1 {
		t.Fatalf("cold should have stopped after the viewer opened it, ran %d batches", s.batches)
	}

	// The browser translates lines 3..9 itself, under the SHA1 keys it reads.
	viewer := map[string]string{}
	for i := 3; i < 10; i++ {
		viewer[cueHash(qaCue("long", i))] = "viewer " + qaCue("long", i)
	}
	if err := writeNarrationCache(g.mediaRoot, "long", qaPartition(), viewer); err != nil {
		t.Fatal(err)
	}

	// Still inside the grace: cold keeps its hands off.
	before := s.batches
	g.coldTranslateSweepOnce(context.Background())
	if s.batches != before {
		t.Fatal("cold touched a video inside the hot grace")
	}

	g.hot.mu.Lock()
	g.hot.seen["long"] = time.Now().Add(-coldHotGrace - time.Second)
	g.hot.mu.Unlock()
	s.afterBatch = nil
	g.coldTranslateSweepOnce(context.Background())

	asked := map[string]bool{}
	for _, l := range qaAskedFor(s, "long") {
		asked[l] = true
	}
	for i := 3; i < 10; i++ {
		if asked[qaCue("long", i)] {
			t.Fatalf("line %d was translated by the viewer and asked again", i)
		}
	}
	if d := s.duplicates(); len(d) > 0 {
		t.Fatalf("duplicates: %v", d)
	}
	if !coldDone(g.mediaRoot, "long") {
		t.Fatal("cold should finish the video after the grace")
	}
	if got := qaCache(t, g, "long")[cueHash(qaCue("long", 5))]; got != "viewer "+qaCue("long", 5) {
		t.Fatalf("the viewer's line was overwritten: %q", got)
	}
}

func TestQAColdQueueDoesNotCountAVideoAViewerIsWatching(t *testing.T) {
	s := &fakeSidecar{}
	g := sweepGateway(t, s)
	now := time.Now()
	addSweepVideo(t, g.mediaRoot, "watched", 5, 120, now)
	addSweepVideo(t, g.mediaRoot, "other", 5, 120, now.Add(-time.Hour))
	g.hot.mark("watched")

	next := g.coldRescan(context.Background(), map[string]bool{})

	if next != "other" {
		t.Fatalf("next = %q, want other", next)
	}
	q := g.coldTranslate.snapshot().Queue
	if len(q) != 1 || q[0].VideoID != "other" {
		t.Fatalf("queue = %+v", q)
	}
}

// ---- registry and status ------------------------------------------------------

func TestQAColdSnapshotCopiesAreNotAliasedToTheRegistry(t *testing.T) {
	r := newColdRegistry()
	r.setQueue([]coldQueued{{VideoID: "a", Title: "A"}, {VideoID: "b", Title: "B"}})
	r.begin("a", "A", 10)
	r.progress(4)
	r.begin("b", "B", 10)
	r.finish("done", "")
	r.begin("a", "A", 10)

	snap := r.snapshot()
	snap.Queue[0].Title = "mutated"
	snap.Finished[0].State = "mutated"
	snap.Current.Done = 99

	again := r.snapshot()
	if again.Queue[0].Title != "A" || again.Finished[0].State != "done" || again.Current.Done != 0 {
		t.Fatalf("snapshot leaked a mutation into the registry: %+v", again)
	}
}

func TestQAColdYieldedVideoStaysQueuedAndFinishingOneOfTwoKeepsTheOther(t *testing.T) {
	r := newColdRegistry()
	r.setQueue([]coldQueued{{VideoID: "a"}, {VideoID: "b"}})
	r.begin("a", "A", 10)
	r.yield()
	if len(r.snapshot().Queue) != 2 {
		t.Fatal("a yield must not remove the video from the queue")
	}
	r.begin("b", "B", 10)
	r.finish("done", "")
	q := r.snapshot().Queue
	if len(q) != 1 || q[0].VideoID != "a" {
		t.Fatalf("queue = %+v, want only a", q)
	}
}

func TestQAColdStatusJSONShape(t *testing.T) {
	g := sweepGateway(t, &fakeSidecar{})
	rec := httptest.NewRecorder()
	g.handleColdStatus(rec, httptest.NewRequest(http.MethodGet, "/api/translate/cold/status", nil))

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if got := strings.Join(keys, ","); got != "awaitingCaptions,current,finished,queue,running" {
		t.Fatalf("keys = %s (the old `queued` must be gone)", got)
	}
	if string(raw["queue"]) != "[]" || string(raw["finished"]) != "[]" || string(raw["current"]) != "null" {
		t.Fatalf("empty status must be [] / [] / null, got queue=%s finished=%s current=%s", raw["queue"], raw["finished"], raw["current"])
	}
	if string(raw["awaitingCaptions"]) != "0" || string(raw["running"]) != "false" {
		t.Fatalf("awaitingCaptions=%s running=%s", raw["awaitingCaptions"], raw["running"])
	}

	g.coldTranslate.setQueue([]coldQueued{{VideoID: "abc", Title: "T", Long: true}})
	g.coldTranslate.setAwaiting(3)
	rec = httptest.NewRecorder()
	g.handleColdStatus(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	var full struct {
		Queue            []map[string]any `json:"queue"`
		AwaitingCaptions int              `json:"awaitingCaptions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &full); err != nil {
		t.Fatal(err)
	}
	if full.AwaitingCaptions != 3 || len(full.Queue) != 1 {
		t.Fatalf("status = %s", rec.Body.String())
	}
	e := full.Queue[0]
	if e["videoId"] != "abc" || e["title"] != "T" || e["long"] != true || len(e) != 3 {
		t.Fatalf("queue entry = %v", e)
	}
}

func TestQAColdQueueTitleFallsBackToTheIdWhenTheCatalogDoesNotKnowIt(t *testing.T) {
	g := sweepGateway(t, &fakeSidecar{})
	addSweepVideo(t, g.mediaRoot, "unknownid1", 3, 60, time.Now())

	g.coldRescan(context.Background(), map[string]bool{})

	q := g.coldTranslate.snapshot().Queue
	if len(q) != 1 || q[0].Title != "unknownid1" {
		t.Fatalf("queue = %+v", q)
	}
}

func TestQAColdAwaitingCaptionsIsZeroWithNothingEligibleAndIgnoresAskedOnes(t *testing.T) {
	var asked askedRecently
	now := time.Now()
	if n := coldAwaitingCaptions(nil, &asked, now); n != 0 {
		t.Fatalf("awaiting = %d, want 0", n)
	}
	asked.claimFor("u1", now, coldPrefetchCooldown)
	asked.claimFor("u2", now, coldPrefetchCooldown)
	cands := []coldPrefetchCand{{id: "1", sourceURL: "u1"}, {id: "2", sourceURL: "u2"}}
	if n := coldAwaitingCaptions(cands, &asked, now.Add(time.Minute)); n != 0 {
		t.Fatalf("both were just asked, awaiting = %d, want 0", n)
	}
	if n := coldAwaitingCaptions(cands, &asked, now.Add(coldPrefetchCooldown+time.Second)); n != 2 {
		t.Fatalf("after the cooldown both wait again, got %d", n)
	}
}
