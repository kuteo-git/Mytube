package postgres

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Against a database that holds the recsys schema and nothing anybody needs.
// Skipped unless RECSYS_TEST_DATABASE_URL names one, search_path included.
func testStore(t *testing.T) (*Store, context.Context) {
	t.Helper()
	url := os.Getenv("RECSYS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("RECSYS_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	store := New(pool)
	t.Cleanup(func() {
		_, _, _ = store.DeleteUserData(ctx, testUser, false)
		pool.Close()
	})
	return store, ctx
}

const testUser = "u_store_test"

func TestTheFirstShowingIsKept(t *testing.T) {
	store, ctx := testStore(t)
	if err := store.RecordImpressions(ctx, testUser, []string{"a"}); err != nil {
		t.Fatal(err)
	}
	monday := time.Now().Add(-72 * time.Hour).Truncate(time.Microsecond)
	if _, err := store.pool.Exec(ctx,
		`UPDATE impressions SET shown_at = $2, first_shown_at = $2 WHERE user_id = $1`, testUser, monday); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordImpressions(ctx, testUser, []string{"a"}); err != nil {
		t.Fatal(err)
	}

	var first, last time.Time
	var count int
	if err := store.pool.QueryRow(ctx,
		`SELECT first_shown_at, shown_at, shown_count FROM impressions WHERE user_id = $1`, testUser,
	).Scan(&first, &last, &count); err != nil {
		t.Fatal(err)
	}
	if !first.Equal(monday) {
		t.Errorf("first shown = %v, want %v", first, monday)
	}
	if time.Since(last) > time.Minute || count != 2 {
		t.Errorf("last shown = %v, %d times; want just now, twice", last, count)
	}

	profile, err := store.BuildProfile(ctx, testUser, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !profile.ShownAt["a"].Equal(last) {
		t.Errorf("the profile says shown at %v, want the last showing %v", profile.ShownAt["a"], last)
	}
}

// A row from before the column keeps saying that its first showing is unknown.
func TestAnOldRowsFirstShowingStaysUnknown(t *testing.T) {
	store, ctx := testStore(t)
	if _, err := store.pool.Exec(ctx,
		`INSERT INTO impressions (user_id, video_id) VALUES ($1, 'old')`, testUser); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordImpressions(ctx, testUser, []string{"old"}); err != nil {
		t.Fatal(err)
	}
	var first *time.Time
	if err := store.pool.QueryRow(ctx,
		`SELECT first_shown_at FROM impressions WHERE user_id = $1`, testUser).Scan(&first); err != nil {
		t.Fatal(err)
	}
	if first != nil {
		t.Errorf("first shown = %v, want unknown", *first)
	}
}
