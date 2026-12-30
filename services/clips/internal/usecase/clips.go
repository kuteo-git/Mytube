// Package usecase shows a profile its next clips, and keeps them on disk
// before they are asked for.
package usecase

import (
	"context"
	"log/slog"
	"math"
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"github.com/lucnguyen/local-youtube/services/clips/internal/domain"
)

// Shelf is what the clips and the profiles' marks on them are kept in.
type Shelf interface {
	// ReadyFor is every clip on disk the profile has not seen.
	ReadyFor(ctx context.Context, userID string) ([]domain.Clip, error)
	// Blind is what is left of a blind comparison of feeds, in its order.
	Blind(ctx context.Context, userID string) ([]domain.Clip, error)
	// LastSeen is what the profile saw last, oldest first.
	LastSeen(ctx context.Context, userID string, n int) ([]domain.Clip, error)
	ByID(ctx context.Context, ids []string) ([]domain.Clip, error)
	Offered(ctx context.Context, userID string, picks []domain.Pick) error
	Mark(ctx context.Context, userID string, clips []domain.Clip) ([]domain.MarkedClip, error)

	Taste(ctx context.Context, userID string) (domain.Taste, error)
	// KeepLean leaves what the profile chose as it is; one that chose no genre
	// yet starts from those its first lean guesses.
	KeepLean(ctx context.Context, userID string, lean domain.Lean) error
	ChooseGenres(ctx context.Context, userID string, genres []domain.Genre) error
	ChooseRegions(ctx context.Context, userID string, regions []domain.Region) error

	RecordView(ctx context.Context, v domain.View) error
	SetReaction(ctx context.Context, userID, clipID string, r domain.Reaction) error
	SetSaved(ctx context.Context, userID, clipID string, saved bool) error
	Saved(ctx context.Context, userID string, limit, offset int) ([]domain.Clip, error)
	SetFollowed(ctx context.Context, userID, handle string, followed bool) error
	Followed(ctx context.Context, userID string) ([]domain.Channel, error)
	DeleteUserData(ctx context.Context, userID string) error
}

// History is what a profile watched last on Mytube.
type History interface {
	Lean(ctx context.Context, userID string) (domain.Lean, error)
}

const (
	leanLasts = 24 * time.Hour
	// A clip is not kept waiting for what may be read a minute later.
	leanWithin = 500 * time.Millisecond
	leanAgain  = 10 * time.Minute
)

type Clips struct {
	shelf   Shelf
	history History
	// Tells the keeper there are fewer clips ready than there were.
	wake   func()
	logger *slog.Logger
	now    func() time.Time

	mu sync.Mutex
	// When the history of a profile that could not be read is tried again.
	leanAfter map[string]time.Time
}

func NewClips(shelf Shelf, history History, wake func(), logger *slog.Logger) *Clips {
	return &Clips{shelf: shelf, history: history, wake: wake, logger: logger, now: time.Now, leanAfter: map[string]time.Time{}}
}

// Next is up to count clips the profile has neither seen nor holds: have are
// those on the phone, whose views may not have arrived. It never waits for
// TikTok; what is not on disk yet is not offered.
func (c *Clips) Next(ctx context.Context, userID string, count int, have []string) ([]domain.MarkedClip, error) {
	taste, err := c.taste(ctx, userID)
	if err != nil {
		return nil, err
	}
	ready, err := c.shelf.ReadyFor(ctx, userID)
	if err != nil {
		return nil, err
	}
	blind, err := c.shelf.Blind(ctx, userID)
	if err != nil {
		return nil, err
	}
	seen, err := c.shelf.LastSeen(ctx, userID, domain.LooksBack)
	if err != nil {
		return nil, err
	}
	held, err := c.shelf.ByID(ctx, have)
	if err != nil {
		return nil, err
	}

	holds := map[string]bool{}
	for _, id := range have {
		holds[id] = true
	}
	var pool []domain.Clip
	for _, clip := range ready {
		if !holds[clip.ID] {
			pool = append(pool, clip)
		}
	}
	// Seen, and on the phone still.
	seen = slices.DeleteFunc(seen, func(clip domain.Clip) bool { return holds[clip.ID] })
	blind = slices.DeleteFunc(blind, func(clip domain.Clip) bool { return holds[clip.ID] })
	blind = blind[:min((count+1)/2, len(blind))]
	chosen := domain.Choose(pool, taste, append(seen, held...), count-len(blind), rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())))
	c.wake()

	regions := map[domain.Region]int{}
	for _, clip := range chosen {
		regions[clip.Region]++
	}
	shares := map[domain.Region]float64{}
	for _, region := range taste.Regions() {
		shares[region] = math.Round(100*taste.Share(region).Of) / 100
	}
	c.logger.Info("next clips", "profile", userID, "asked", count, "given", len(chosen), "blind", len(blind),
		"regions", regions, "shares", shares, "ready", len(pool))
	chosen = alternated(blind, chosen)
	if err := c.shelf.Offered(ctx, userID, chosen); err != nil {
		return nil, err
	}
	return c.shelf.Mark(ctx, userID, domain.Clips(chosen))
}

// alternated is every other clip a blind one, while there are any.
func alternated(blind []domain.Clip, chosen []domain.Pick) (out []domain.Pick) {
	for i := range max(len(blind), len(chosen)) {
		if i < len(blind) {
			out = append(out, domain.Pick{Clip: blind[i]})
		}
		if i < len(chosen) {
			out = append(out, chosen[i])
		}
	}
	return out
}

// Covers is up to count clips to pick from: those of keep that are still on
// disk, unseen and not hidden, in their order, then others. It offers nothing,
// and reads the taste as it stands: a profile that only has covers before it
// does not watch clips.
func (c *Clips) Covers(ctx context.Context, userID string, count int, keep []string) ([]domain.MarkedClip, error) {
	taste, err := c.shelf.Taste(ctx, userID)
	if err != nil {
		return nil, err
	}
	pool, err := c.shelf.ReadyFor(ctx, userID)
	if err != nil {
		return nil, err
	}
	seen, err := c.shelf.LastSeen(ctx, userID, domain.LooksBack)
	if err != nil {
		return nil, err
	}
	var kept []domain.Clip
	for _, id := range keep {
		at := slices.IndexFunc(pool, func(clip domain.Clip) bool { return clip.ID == id })
		if at < 0 {
			continue
		}
		if !taste.Hides(pool[at]) {
			kept = append(kept, pool[at])
		}
		pool = slices.Delete(pool, at, at+1)
	}
	kept = kept[:min(count, len(kept))]
	others := domain.Choose(pool, taste, append(seen, kept...), count-len(kept), rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())))
	return c.shelf.Mark(ctx, userID, append(kept, domain.Clips(others)...))
}

// taste is the profile's, with what it watched on Mytube read again daily.
func (c *Clips) taste(ctx context.Context, userID string) (domain.Taste, error) {
	taste, err := c.shelf.Taste(ctx, userID)
	if err != nil || !c.leanIsDue(userID, taste.Lean) {
		return taste, err
	}
	reading, done := context.WithTimeout(ctx, leanWithin)
	defer done()
	lean, err := c.history.Lean(reading, userID)
	if err != nil {
		c.logger.Warn("read what a profile watches on Mytube", "profile", userID, "error", err)
		c.mu.Lock()
		c.leanAfter[userID] = c.now().Add(leanAgain)
		c.mu.Unlock()
		return taste, nil
	}
	if err := c.shelf.KeepLean(ctx, userID, lean); err != nil {
		c.logger.Warn("keep what a profile watches on Mytube", "profile", userID, "error", err)
		return taste, nil
	}
	return c.shelf.Taste(ctx, userID)
}

func (c *Clips) leanIsDue(userID string, lean domain.Lean) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now().Sub(lean.ReadAt) >= leanLasts && !c.now().Before(c.leanAfter[userID])
}

func (c *Clips) Genres(ctx context.Context, userID string) (map[domain.Genre]bool, error) {
	taste, err := c.taste(ctx, userID)
	return taste.Chosen, err
}

func (c *Clips) ChooseGenres(ctx context.Context, userID string, genres []domain.Genre) error {
	defer c.wake()
	return c.shelf.ChooseGenres(ctx, userID, genres)
}

func (c *Clips) Regions(ctx context.Context, userID string) ([]domain.Region, error) {
	taste, err := c.taste(ctx, userID)
	return taste.Regions(), err
}

func (c *Clips) ChooseRegions(ctx context.Context, userID string, regions []domain.Region) error {
	defer c.wake()
	return c.shelf.ChooseRegions(ctx, userID, regions)
}

func (c *Clips) RecordView(ctx context.Context, v domain.View) error {
	return c.shelf.RecordView(ctx, v)
}

func (c *Clips) SetReaction(ctx context.Context, userID, clipID string, r domain.Reaction) error {
	return c.shelf.SetReaction(ctx, userID, clipID, r)
}

func (c *Clips) SetSaved(ctx context.Context, userID, clipID string, saved bool) error {
	return c.shelf.SetSaved(ctx, userID, clipID, saved)
}

func (c *Clips) Saved(ctx context.Context, userID string, limit, offset int) ([]domain.MarkedClip, error) {
	clips, err := c.shelf.Saved(ctx, userID, limit, offset)
	if err != nil {
		return nil, err
	}
	return c.shelf.Mark(ctx, userID, clips)
}

func (c *Clips) SetFollowed(ctx context.Context, userID, handle string, followed bool) error {
	return c.shelf.SetFollowed(ctx, userID, handle, followed)
}

func (c *Clips) Followed(ctx context.Context, userID string) ([]domain.Channel, error) {
	return c.shelf.Followed(ctx, userID)
}

func (c *Clips) DeleteUserData(ctx context.Context, userID string) error {
	return c.shelf.DeleteUserData(ctx, userID)
}
