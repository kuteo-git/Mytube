package ytdlp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lrstanley/go-ytdlp"
)

type fakeRunner struct {
	calls int
	err   error
}

func (f *fakeRunner) Run(context.Context, ...string) (*ytdlp.Result, error) {
	f.calls++
	return nil, f.err
}

// The words logged on 2026-11-14, curly apostrophe and all.
var refused = errors.New("exit status 1\n\nERROR: [youtube] PaX21qIGNNE: Sign in to confirm you’re not a bot. Use --cookies-from-browser or --cookies for the authentication.")

func newTestCooldown() (*cooldown, *time.Time) {
	now := time.Date(2026, 11, 14, 18, 45, 36, 0, time.UTC)
	return &cooldown{now: func() time.Time { return now }, span: BotCheckCooldown}, &now
}

func TestABotCheckStopsCallsForTheCooldown(t *testing.T) {
	c, now := newTestCooldown()
	yt := &fakeRunner{err: refused}

	_, err := c.run(context.Background(), yt, "a")
	if !errors.Is(err, ErrBotCheck) {
		t.Fatalf("first refusal = %v, want ErrBotCheck", err)
	}
	*now = now.Add(BotCheckCooldown - time.Second)
	_, err = c.run(context.Background(), yt, "b")
	if !errors.Is(err, ErrBotCheck) {
		t.Fatalf("call inside the cooldown = %v, want ErrBotCheck", err)
	}
	if yt.calls != 1 {
		t.Fatalf("yt-dlp ran %d times, want 1: a refused address was asked again", yt.calls)
	}
}

func TestTheCooldownEndsWithAProbe(t *testing.T) {
	c, now := newTestCooldown()
	yt := &fakeRunner{err: refused}
	_, _ = c.run(context.Background(), yt, "a")

	*now = now.Add(BotCheckCooldown)
	yt.err = nil
	if _, err := c.run(context.Background(), yt, "b"); err != nil {
		t.Fatalf("after the cooldown = %v, want the call made", err)
	}
	if yt.calls != 2 {
		t.Fatalf("yt-dlp ran %d times, want 2", yt.calls)
	}
}

func TestOtherFailuresDoNotStopCalls(t *testing.T) {
	c, _ := newTestCooldown()
	yt := &fakeRunner{err: errors.New("ERROR: [youtube] x: Video unavailable")}
	_, _ = c.run(context.Background(), yt, "a")
	_, err := c.run(context.Background(), yt, "b")
	if errors.Is(err, ErrBotCheck) || yt.calls != 2 {
		t.Fatalf("err=%v calls=%d: an unavailable video stopped every call", err, yt.calls)
	}
}

func TestIsBotCheckReadsEitherApostrophe(t *testing.T) {
	for _, msg := range []string{"Sign in to confirm you’re not a bot", "Sign in to confirm you're not a bot"} {
		if !isBotCheck(errors.New(msg)) {
			t.Errorf("not read as a bot check: %q", msg)
		}
	}
}
