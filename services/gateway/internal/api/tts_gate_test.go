package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A watched line queued behind a background line still goes first: the
// symptom was a watched video's narration falling behind five unwatched ones.
func TestTTSGateUrgentGoesBeforeBackground(t *testing.T) {
	var q ttsGate
	ctx := context.Background()
	release, _ := q.acquire(ctx, true)

	order := make(chan string, 2)
	go func() {
		r, _ := q.acquire(ctx, false)
		order <- "background"
		r()
	}()
	time.Sleep(2 * ttsBackgroundPoll)
	go func() {
		r, _ := q.acquire(ctx, true)
		order <- "urgent"
		r()
	}()
	time.Sleep(50 * time.Millisecond)
	release()

	if first := <-order; first != "urgent" {
		t.Fatalf("first after release = %s, want urgent", first)
	}
	select {
	case got := <-order:
		t.Fatalf("background ran %s within the quiet window", got)
	case <-time.After(ttsQuiet / 2):
	}
	if got := <-order; got != "background" {
		t.Fatalf("then %s, want background", got)
	}
}

// Nobody watching anything: background work is not held back.
func TestTTSGateBackgroundRunsWhenIdle(t *testing.T) {
	var q ttsGate
	ctx, cancel := context.WithTimeout(context.Background(), ttsBackgroundPoll/2)
	defer cancel()
	release, err := q.acquire(ctx, false)
	if err != nil {
		t.Fatalf("background on an idle engine: %v", err)
	}
	release()
}

// A viewer who leaves takes their place in the queue with them.
func TestTTSGateCancelledWaiterLeavesTheQueue(t *testing.T) {
	var q ttsGate
	release, _ := q.acquire(context.Background(), true)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() {
		_, err := q.acquire(ctx, true)
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	if err := <-done; err == nil {
		t.Fatal("a cancelled waiter was handed the engine")
	}
	release()

	again, cancel2 := context.WithTimeout(context.Background(), time.Second)
	defer cancel2()
	r, err := q.acquire(again, true)
	if err != nil {
		t.Fatalf("engine stuck after a waiter left: %v", err)
	}
	r()
}

// A pass is watched while it is polled, and stops being watched when the
// polls stop.
func TestNarrationWatchedFollowsPolls(t *testing.T) {
	g := &Gateway{narration: newNarrationRegistry()}
	g.narration.passes[passKey{video: "v1"}] = &narrationPass{Status: narrationRunning, Clips: []narrationClip{}}
	if g.narration.watched(passKey{video: "v1"}) {
		t.Fatal("a pass nobody has polled is watched")
	}

	req := httptest.NewRequest(http.MethodGet, "/api/videos/v1/narration", nil)
	req.SetPathValue("id", "v1")
	g.handleGetNarration(httptest.NewRecorder(), req)
	if !g.narration.watched(passKey{video: "v1"}) {
		t.Fatal("a polled pass is not watched")
	}

	g.narration.passes[passKey{video: "v1"}].watchedAt = time.Now().Add(-narrationWatchedFor)
	if g.narration.watched(passKey{video: "v1"}) {
		t.Fatal("a pass last polled a window ago is still watched")
	}
	if g.narration.watched(passKey{video: "nobody"}) {
		t.Fatal("a video with no pass is watched")
	}
}
