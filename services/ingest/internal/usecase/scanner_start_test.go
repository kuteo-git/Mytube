package usecase

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lucnguyen/local-youtube/services/ingest/internal/domain"
)

type countingTopics struct{ loads atomic.Int32 }

func (c *countingTopics) Load(context.Context) (domain.TopicConfig, error) {
	c.loads.Add(1)
	return domain.TopicConfig{}, errors.New("stop here")
}

// A restart is not a reason to walk every channel again: the stack was
// restarted five times in a day, and each start was a whole pass on top of
// the hourly one, the traffic YouTube answered with "not a bot" on
// 2026-12-13. The first pass waits its start delay like every later one.
func TestTheScannerWaitsItsStartDelayBeforeTheFirstPass(t *testing.T) {
	topics := &countingTopics{}
	scanner := NewScanner(topics, nil, nil, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), time.Hour)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	scanner.Run(ctx, time.Hour)

	if n := topics.loads.Load(); n != 0 {
		t.Fatalf("scanned %d times before the start delay", n)
	}
}

func TestTheScannerStartsAtOnceWithNoStartDelay(t *testing.T) {
	topics := &countingTopics{}
	scanner := NewScanner(topics, nil, nil, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), time.Hour)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	scanner.Run(ctx, 0)

	if n := topics.loads.Load(); n != 1 {
		t.Fatalf("scanned %d times, want the one at start", n)
	}
}
