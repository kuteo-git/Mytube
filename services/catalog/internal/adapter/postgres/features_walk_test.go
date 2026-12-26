package postgres

import (
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// The walk against a real database, read only: every video once, in the order
// the database itself puts the ids in. Skipped unless CATALOG_TEST_DATABASE_URL
// is set.
func TestTheWalkReadsTheWholeLibrary(t *testing.T) {
	url := os.Getenv("CATALOG_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("CATALOG_TEST_DATABASE_URL not set")
	}
	pool, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	repo := New(pool, "")
	var walked []string
	for after := ""; ; {
		page, err := repo.ListVideoFeatures(t.Context(), after, 500)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range page {
			walked = append(walked, v.VideoID)
		}
		if len(page) < 500 {
			break
		}
		after = page[len(page)-1].VideoID
	}

	var all []string
	err = pool.QueryRow(t.Context(),
		`SELECT array_agg(id ORDER BY id) FROM videos WHERE kind = 'youtube'`).Scan(&all)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(walked, all) {
		t.Fatalf("walked %d videos, the library has %d", len(walked), len(all))
	}
	t.Logf("%d videos", len(all))
}
