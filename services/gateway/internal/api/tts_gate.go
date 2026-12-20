package api

import (
	"context"
	"slices"
	"sync"
	"time"
)

// ttsQuiet is how long after the last urgent synthesis background work keeps
// waiting. Long enough to cover the gap between one watched line and the next
// (ffmpeg's stretch and a cache write), short enough that a watched pass busy
// translating its next batch leaves the engine to the background meanwhile.
const ttsQuiet = 2 * time.Second

// ttsBackgroundPoll is how often background work asks again for the engine.
const ttsBackgroundPoll = 250 * time.Millisecond

// ttsGate lets one synthesis at a time reach the TTS engine, and lets urgent
// work go first.
//
// The engine speaks one line at a time whoever asks: every request sent at
// once only waits there in a line nobody here can reorder. Five narration
// passes for videos nobody was watching put four lines in front of every line
// of the one being watched, which fell behind its own picture (2026-12-12).
// Queued here instead, a line somebody is waiting for goes next, and work for
// a video nobody is watching runs only while nothing urgent has asked for
// [ttsQuiet]. Background work is not dropped: its lines are still wanted the
// next time the video is opened.
//
// The zero value is ready to use.
type ttsGate struct {
	mu   sync.Mutex
	busy bool
	// waiting is the urgent queue: heard lines first, each kind in arrival order.
	waiting     []ttsWaiter
	urgentUntil time.Time
}

type ttsWaiter struct {
	turn  chan struct{}
	heard bool
}

// ttsPriority is who is waiting for a synthesis.
type ttsPriority int

const (
	// ttsBackground is a line of a video nobody is watching.
	ttsBackground ttsPriority = iota
	// ttsWatched is a line of a video somebody is watching.
	ttsWatched
	// ttsHeard is a line somebody is waiting to hear now, tied to no video:
	// the agent's answer, a voice's sample.
	ttsHeard
)

// acquire waits for the engine and answers the function that hands it back.
// A heard line queues before every watched one, each in arrival order;
// background work waits until no urgent work is waiting or has run within
// [ttsQuiet].
func (q *ttsGate) acquire(ctx context.Context, priority ttsPriority) (func(), error) {
	if priority != ttsBackground {
		return q.acquireUrgent(ctx, priority == ttsHeard)
	}
	for {
		q.mu.Lock()
		if !q.busy && len(q.waiting) == 0 && !time.Now().Before(q.urgentUntil) {
			q.busy = true
			q.mu.Unlock()
			return q.release, nil
		}
		q.mu.Unlock()
		if !sleepCtx(ctx, ttsBackgroundPoll) {
			return nil, ctx.Err()
		}
	}
}

func (q *ttsGate) acquireUrgent(ctx context.Context, heard bool) (func(), error) {
	q.mu.Lock()
	q.urgentUntil = time.Now().Add(ttsQuiet)
	if !q.busy {
		q.busy = true
		q.mu.Unlock()
		return q.release, nil
	}
	turn := make(chan struct{})
	at := len(q.waiting)
	if heard {
		at = 0
		for at < len(q.waiting) && q.waiting[at].heard {
			at++
		}
	}
	q.waiting = slices.Insert(q.waiting, at, ttsWaiter{turn, heard})
	q.mu.Unlock()

	select {
	case <-turn:
		return q.release, nil
	case <-ctx.Done():
		q.mu.Lock()
		for i, w := range q.waiting {
			if w.turn == turn {
				q.waiting = append(q.waiting[:i], q.waiting[i+1:]...)
				q.mu.Unlock()
				return nil, ctx.Err()
			}
		}
		q.mu.Unlock()
		// Handed the engine as the context ended: pass it on.
		q.release()
		return nil, ctx.Err()
	}
}

// release hands the engine to the next urgent waiter, or frees it.
func (q *ttsGate) release() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.waiting) > 0 {
		next := q.waiting[0]
		q.waiting = q.waiting[1:]
		// The engine passes straight to it, never free in between, so
		// background work polling cannot take it first.
		q.urgentUntil = time.Now().Add(ttsQuiet)
		close(next.turn)
		return
	}
	q.busy = false
}
