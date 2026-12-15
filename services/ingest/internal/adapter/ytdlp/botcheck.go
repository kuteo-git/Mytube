package ytdlp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/lrstanley/go-ytdlp"
)

// ErrBotCheck is YouTube asking this address to sign in to prove it is not a
// bot. It answers for the address, not for one video, so every call made while
// it lasts would get the same answer.
var ErrBotCheck = errors.New("youtube bot check: this address is refused for now")

// BotCheckCooldown is how long no call is made after a bot check.
//
// Measured on 2026-11-14: a refusal lasted eight minutes, and in it the player's
// reattach every six seconds and the R1 skipping a song every ten made about
// eighty calls that could only be refused, each one more traffic from an
// address already under suspicion. Two minutes turns that into four probes,
// and a refusal that lifts costs a viewer at most two minutes.
const BotCheckCooldown = 2 * time.Minute

type runner interface {
	Run(ctx context.Context, args ...string) (*ytdlp.Result, error)
}

// cooldown remembers until when the address is refused. One per process,
// because the refusal is the address's.
type cooldown struct {
	mu    sync.Mutex
	until time.Time
	now   func() time.Time
	span  time.Duration
}

var botCheck = &cooldown{now: time.Now, span: BotCheckCooldown}

// run is the one way a yt-dlp command is run: refused at once while a bot
// check holds, and starting one when YouTube answers with it.
func (c *cooldown) run(ctx context.Context, cmd runner, args ...string) (*ytdlp.Result, error) {
	c.mu.Lock()
	until := c.until
	c.mu.Unlock()
	if c.now().Before(until) {
		return nil, fmt.Errorf("%w, until %s", ErrBotCheck, until.Format("15:04:05"))
	}
	res, err := cmd.Run(ctx, args...)
	if err != nil && isBotCheck(err) {
		c.mu.Lock()
		c.until = c.now().Add(c.span)
		c.mu.Unlock()
		return res, fmt.Errorf("%w: %w", ErrBotCheck, err)
	}
	return res, err
}

// holds reports whether the address is refused right now.
func (c *cooldown) holds() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now().Before(c.until)
}

func run(ctx context.Context, cmd runner, args ...string) (*ytdlp.Result, error) {
	return botCheck.run(ctx, cmd, args...)
}

// isBotCheck reads yt-dlp's own words, with either apostrophe: YouTube sends a
// curly one and yt-dlp has printed both.
func isBotCheck(err error) bool {
	msg := strings.ReplaceAll(err.Error(), "’", "'")
	return strings.Contains(msg, "confirm you're not a bot")
}
