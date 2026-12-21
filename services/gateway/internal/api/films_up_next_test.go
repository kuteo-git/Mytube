package api

import (
	"context"
	"testing"
)

// withMovie adds a movie to the fake library: listed with the two genres
// Plex's library listing gives, and whole when it is asked for by key.
func withMovie(lib *fakeLibrary, key, title string, listed []string, whole []string) {
	it := lib.listed["1"][0]
	it.Key, it.GUID, it.Title = key, "plex://movie/m"+key, title
	it.AddedAt = it.AddedAt.AddDate(0, 0, -100)
	it.Genres = listed
	lib.listed["1"] = append(lib.listed["1"], it)
	full := it
	full.Genres = whole
	lib.full[key] = full
}

func upNextIDs(t *testing.T, g *Gateway, id string) []string {
	t.Helper()
	out := decodeFilm[feedResponse](t, filmRequest(t, g, "GET", "/api/videos/"+id+"/up-next", ""))
	ids := make([]string, 0, len(out.Videos))
	for _, v := range out.Videos {
		ids = append(ids, v.ID)
	}
	return ids
}

// Plex's listing gives a film's first two genres only: Predator listed as
// sci-fi and animation shared none with the library, and its rail was empty,
// though it is an action film as the rest are.
func TestUpNextReadsAMoviesWholeGenres(t *testing.T) {
	g, lib, _, _ := newFilmGateway(t)
	withMovie(lib, "922", "Predator", []string{"Phim Khoa Học Viễn Tưởng", "Phim Hoạt Hình"},
		[]string{"Phim Khoa Học Viễn Tưởng", "Phim Hoạt Hình", "Phim Hành Động"})
	got := upNextIDs(t, g, "plex-922")
	if len(got) != 2 || got[0] != "plex-923" || got[1] != "plex-868" {
		t.Fatalf("up next = %v, want the two action films, newest first", got)
	}
	ix, _ := g.filmIndexNow(context.Background())
	if it, _ := ix.item("922"); len(it.Genres) != 3 {
		t.Fatalf("the index keeps %v", it.Genres)
	}
}

func TestUpNextAfterAMovieSharingNoGenreIsTheRestOfTheLibrary(t *testing.T) {
	g, lib, _, _ := newFilmGateway(t)
	withMovie(lib, "922", "Predator", []string{"Phim Hoạt Hình"}, []string{"Phim Hoạt Hình"})
	got := upNextIDs(t, g, "plex-922")
	if len(got) != 2 || got[0] != "plex-923" || got[1] != "plex-868" {
		t.Fatalf("up next = %v, want the other movies, newest first", got)
	}
}

func TestUpNextPutsSharedGenresBeforeTheRest(t *testing.T) {
	g, lib, _, _ := newFilmGateway(t)
	withMovie(lib, "922", "Predator", []string{"Phim Chiến Tranh"}, []string{"Phim Chiến Tranh"})
	got := upNextIDs(t, g, "plex-922")
	if len(got) != 2 || got[0] != "plex-868" || got[1] != "plex-923" {
		t.Fatalf("up next = %v, want the war film, then the rest", got)
	}
}

// Asked again only when Plex says the film changed: a sync every fifteen
// minutes is not a request per film every fifteen minutes.
func TestAWholeGenreIsAskedForOncePerChange(t *testing.T) {
	g, lib, _, _ := newFilmGateway(t)
	if _, err := g.syncFilms(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := lib.itemCalls()
	if first == 0 {
		t.Fatal("no film was asked for its genres")
	}
	if _, err := g.syncFilms(context.Background()); err != nil {
		t.Fatal(err)
	}
	if again := lib.itemCalls() - first; again != 0 {
		t.Fatalf("an unchanged library asked %d films again", again)
	}
	lib.listed["1"][0].UpdatedAt = lib.listed["1"][0].AddedAt.AddDate(0, 0, 5)
	if _, err := g.syncFilms(context.Background()); err != nil {
		t.Fatal(err)
	}
	if again := lib.itemCalls() - first; again != 1 {
		t.Fatalf("a changed film was asked %d times", again)
	}
}
