package api

import (
	"context"
	"testing"
	"time"

	"github.com/lucnguyen/local-youtube/services/gateway/internal/plex"
)

// slowItems is a Plex that answers a film's own page slowly and honours the
// deadline everywhere, as the real client does.
type slowItems struct{ *fakeLibrary }

func (s slowItems) Item(ctx context.Context, key string) (plex.Item, error) {
	<-ctx.Done()
	return plex.Item{}, ctx.Err()
}

func (s slowItems) Episodes(ctx context.Context, key string) ([]plex.Item, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.fakeLibrary.Episodes(ctx, key)
}

func (s slowItems) Seasons(ctx context.Context, key string) ([]plex.Item, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.fakeLibrary.Seasons(ctx, key)
}

// The first sync after a restart asks Plex for every film's whole genres. On a
// slow or large library that used the sync's whole deadline, and the shows
// after it failed the sync, which then started from nothing again every time.
func TestASlowGenreWalkNeverFailsTheSync(t *testing.T) {
	was := filmGenresBudget
	filmGenresBudget = 50 * time.Millisecond
	t.Cleanup(func() { filmGenresBudget = was })

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ix, err := buildFilmIndex(ctx, slowItems{newFakeLibrary(t.TempDir())}, time.Now(), nil)
	if err != nil {
		t.Fatalf("the sync failed: %v", err)
	}
	if len(ix.shows) == 0 || len(ix.movies) == 0 {
		t.Fatalf("the index lost films: %d movies, %d shows", len(ix.movies), len(ix.shows))
	}
	for key, whole := range ix.wholeGenres {
		if whole {
			t.Fatalf("%s is marked whole without Plex's answer", key)
		}
	}
}
