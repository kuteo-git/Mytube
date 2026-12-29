package domain

import (
	"maps"
	"math"
	"slices"
	"testing"
)

func videos(language, topic string, n int) (out []Video) {
	for range n {
		out = append(out, Video{Language: language, Topics: []string{topic}})
	}
	return out
}

func TestALeanIsReadOffTheVideosWatched(t *testing.T) {
	l := LeanOf([]Video{{Language: "vi", Topics: []string{"Music", "Vietnamese music"}}, {Language: "en"}, {Language: "ko", Topics: []string{"Gaming"}}, {Language: "hi"}, {}})
	if l.Regions[VN] != 1 || l.Regions[US] != 1 || l.Regions[KR] != 1 || len(l.Regions) != 3 {
		t.Errorf("regions %v", l.Regions)
	}
	if l.Genres[Music] != 1 || l.Genres[Games] != 1 || len(l.Genres) != 2 {
		t.Errorf("genres %v", l.Genres)
	}
}

func TestEveryRegionIsReadOffALanguage(t *testing.T) {
	for _, region := range Regions {
		if !slices.Contains(slices.Collect(maps.Values(ofLanguage)), region) {
			t.Errorf("no language says %s", region)
		}
	}
}

func TestTastesAreGuessedFromWhatWasWatched(t *testing.T) {
	got := LeanOf(slices.Concat(videos("", "Gaming", 1), videos("", "Tech", 1), videos("", "AI", 1), videos("", "Something else", 1))).Guess()
	if !slices.Equal(got, []Genre{Tech, Games}) {
		t.Fatalf("guessed %v", got)
	}
	if LeanOf(videos("", "Something else", 1)).Guess() != nil {
		t.Fatal("a guess was made from nothing")
	}
}

func TestSeriesAndFilmsOnMytubeAreDramaAndNotAnime(t *testing.T) {
	if got := LeanOf(videos("vi", "Film & Animation", 20)).Guess(); !slices.Equal(got, []Genre{Drama}) {
		t.Fatalf("guessed %v", got)
	}
}

func TestAGenreIsPulledByMytubeUntilItsClipsAreWatched(t *testing.T) {
	lean := LeanOf(slices.Concat(videos("vi", "Music", 20), videos("vi", "Gaming", 10)))
	seen := held(VN, Music, 6, 37)
	for i := range seen {
		// Neither for nor against, by feeling too.
		seen[i].WatchedS, seen[i].DurationS = 6, 60
	}
	for _, c := range []struct {
		name  string
		taste Taste
		genre Genre
		want  map[Way]float64
	}{
		{"most watched there", NewTaste(nil, nil, nil, nil, nil, lean), Music, map[Way]float64{ByFeeling: 1.5, BySeconds: 1.5}},
		{"half as much", NewTaste(nil, nil, nil, nil, nil, lean), Games, map[Way]float64{ByFeeling: 1.22, BySeconds: 1.22}},
		{"not watched there", NewTaste(nil, nil, nil, nil, nil, lean), Tech, map[Way]float64{ByFeeling: 1, BySeconds: 1}},
		{"37 clips seen", NewTaste(nil, nil, nil, nil, seen, lean), Music, map[Way]float64{ByFeeling: 1.104, BySeconds: 1.075}},
		{"one video there", NewTaste(nil, nil, nil, nil, nil, LeanOf(videos("vi", "Music", 1))), Music, map[Way]float64{ByFeeling: 1.04, BySeconds: 1.04}},
	} {
		for way, want := range c.want {
			if got := c.taste.genre(c.genre, way); math.Abs(got-want) > 0.01 {
				t.Errorf("%s, by %s: %.3f, want %.3f", c.name, way, got, want)
			}
		}
	}
}

func TestAGenreNotChosenIsWantedOnceItsClipsHoldLong(t *testing.T) {
	others := held(VN, Music, 6, 200)
	for name, lean := range map[string]Lean{"no lean": {}, "all of it on Mytube": LeanOf(videos("vi", "Sports", 90))} {
		for _, c := range []struct {
			seconds float64
			times   int
			want    bool
		}{{0, 0, false}, {6, 12, false}, {25, 1, false}, {25, 12, true}, {2, 12, false}} {
			taste := NewTaste([]Genre{Music}, nil, nil, nil, append(held(VN, Sport, c.seconds, c.times), others...), lean)
			if got := taste.Wants(Sport); got != c.want {
				t.Errorf("%s, %d clips held for %.0f s: wanted %v", name, c.times, c.seconds, got)
			}
			if taste.Chosen[Sport] {
				t.Error("it was ticked")
			}
		}
	}
}
