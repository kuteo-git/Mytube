package usecase

import (
	"context"
	"errors"
	"testing"

	"github.com/lucnguyen/local-youtube/services/catalog/internal/domain"
)

type mostWatchedRepo struct {
	domain.Repository
	userID string
	days   int32
	limit  int32
	called bool
}

func (r *mostWatchedRepo) ListMostWatchedChannels(_ context.Context, userID string, days, limit int32) ([]domain.WatchedChannel, error) {
	r.userID, r.days, r.limit, r.called = userID, days, limit, true
	return []domain.WatchedChannel{{Channel: domain.Channel{ID: "c1"}, VideosWatched: 3, HasNew: true}}, nil
}

// One member's habits: with nobody attached it would be nobody's shelf, so it
// is refused rather than answered for a default member.
func TestMostWatchedChannelsWithoutAMemberIsRefused(t *testing.T) {
	repo := &mostWatchedRepo{}
	c := &Catalog{repo: repo}

	_, err := c.ListMostWatchedChannels(context.Background(), "", 30, 12)
	if !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("got %v, want ErrInvalid", err)
	}
	if repo.called {
		t.Error("it reached the repository anyway")
	}
}

func TestMostWatchedChannelsAsksForTheMembersWindow(t *testing.T) {
	repo := &mostWatchedRepo{}
	c := &Catalog{repo: repo}

	got, err := c.ListMostWatchedChannels(context.Background(), "u_lm", 30, 12)
	if err != nil {
		t.Fatal(err)
	}
	if repo.userID != "u_lm" || repo.days != 30 || repo.limit != 12 {
		t.Errorf("repository got (%q, %d, %d)", repo.userID, repo.days, repo.limit)
	}
	if len(got) != 1 || got[0].Channel.ID != "c1" || got[0].VideosWatched != 3 || !got[0].HasNew {
		t.Errorf("answer %+v", got)
	}
}

// An unset window is the shelf's own, not "no window": zero days would match
// nothing and zero rows would return nothing, two empty shelves for one slip.
func TestMostWatchedChannelsFillsAndBoundsTheWindow(t *testing.T) {
	for _, tc := range []struct {
		days, limit         int32
		wantDays, wantLimit int32
	}{
		{0, 0, 30, 12},
		{-5, -1, 30, 12},
		{9999, 9999, 365, 50},
		{15, 6, 15, 6},
	} {
		repo := &mostWatchedRepo{}
		c := &Catalog{repo: repo}
		if _, err := c.ListMostWatchedChannels(context.Background(), "u_lm", tc.days, tc.limit); err != nil {
			t.Fatal(err)
		}
		if repo.days != tc.wantDays || repo.limit != tc.wantLimit {
			t.Errorf("(%d, %d) asked (%d, %d), want (%d, %d)", tc.days, tc.limit, repo.days, repo.limit, tc.wantDays, tc.wantLimit)
		}
	}
}
