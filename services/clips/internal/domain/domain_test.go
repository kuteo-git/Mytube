package domain

import (
	"fmt"
	"math/rand/v2"
	"testing"
)

func pool(perKind int, genres ...Genre) []Clip {
	var out []Clip
	for _, r := range Regions {
		for _, g := range genres {
			for i := range perKind {
				id := fmt.Sprintf("%s-%s-%d", r, g, i)
				out = append(out, Clip{ID: id, Handle: fmt.Sprintf("%s-%s-%d", r, g, i%5), Region: r, Genre: g,
					Plays: 100_000, Likes: int64(1000 + i*100)})
			}
		}
	}
	return out
}

func rng() *rand.Rand { return rand.New(rand.NewPCG(1, 2)) }

func share(clips []Clip, of func(Clip) bool) float64 {
	n := 0
	for _, c := range clips {
		if of(c) {
			n++
		}
	}
	return float64(n) / float64(len(clips))
}

func TestHalfIsVietnameseAndHalfAmerican(t *testing.T) {
	got := Choose(pool(40, Music, Tech, Comedy), Taste{}, nil, 100, rng())
	if s := share(got, func(c Clip) bool { return c.Region == VN }); s != 0.5 {
		t.Fatalf("Vietnamese share %.2f, want 0.50", s)
	}
}

func TestTheBalanceCountsWhatWasJustShown(t *testing.T) {
	recent := []Clip{{ID: "a", Region: VN}, {ID: "b", Region: VN}, {ID: "c", Region: VN}, {ID: "d", Region: US}}
	got := Choose(pool(10, Music, Tech), Taste{}, recent, 2, rng())
	for _, c := range got {
		if c.Region != US {
			t.Fatalf("after three Vietnamese and one American came %s", c.ID)
		}
	}
}

func TestOneRegionGoesOnWhenTheOtherHasNone(t *testing.T) {
	var vn []Clip
	for _, c := range pool(10, Music, Tech) {
		if c.Region == VN {
			vn = append(vn, c)
		}
	}
	if got := Choose(vn, Taste{}, nil, 15, rng()); len(got) != 15 {
		t.Fatalf("%d clips of 15", len(got))
	}
}

func TestNoClipComesTwiceAndTheEndIsTheEnd(t *testing.T) {
	got := Choose(pool(3, Music, Tech), Taste{}, nil, 50, rng())
	seen := map[string]bool{}
	for _, c := range got {
		if seen[c.ID] {
			t.Fatalf("%s twice", c.ID)
		}
		seen[c.ID] = true
	}
	if len(got) != 12 {
		t.Fatalf("%d clips, want the pool's 12", len(got))
	}
}

func TestMostAreOfTheGenresChosen(t *testing.T) {
	taste := NewTaste([]Genre{Tech, Knowledge}, nil, nil, nil)
	got := Choose(pool(60, Genres...), taste, nil, 160, rng())
	s := share(got, func(c Clip) bool { return c.Genre == Tech || c.Genre == Knowledge })
	if s < 0.7 || s > 0.95 {
		t.Fatalf("chosen genres are %.2f of what is shown, want about seven in eight", s)
	}
}

func TestNeitherAChannelTwiceInARowNorAGenreThreeTimes(t *testing.T) {
	got := Choose(pool(40, Music, Tech, Comedy, News), NewTaste([]Genre{Music}, nil, nil, nil), nil, 80, rng())
	for i := 1; i < len(got); i++ {
		if got[i].Handle == got[i-1].Handle {
			t.Fatalf("%s then %s", got[i-1].ID, got[i].ID)
		}
		if i > 1 && got[i].Genre == got[i-1].Genre && got[i].Genre == got[i-2].Genre {
			t.Fatalf("three of %s in a row", got[i].Genre)
		}
	}
}

func TestAFollowedChannelComesFirstButNotAlone(t *testing.T) {
	clips := pool(20, Music, Tech)
	for i := range 6 {
		clips = append(clips, Clip{ID: fmt.Sprint("f", i), Handle: "friend", Region: Region([]Region{VN, US}[i%2]), Genre: Beauty})
	}
	got := Choose(clips, NewTaste([]Genre{Music}, []string{"friend"}, nil, nil), nil, 12, rng())
	at := []int{}
	for i, c := range got {
		if c.Handle == "friend" {
			at = append(at, i)
		}
	}
	if len(at) < 3 || at[0] != 0 {
		t.Fatalf("the followed channel's clips are at %v", at)
	}
	for i := 1; i < len(at); i++ {
		if at[i]-at[i-1] <= betweenFollowed {
			t.Fatalf("the followed channel's clips are at %v, too close", at)
		}
	}
}

func TestWhatIsSkippedIsShownLessAndWhatIsLikedMore(t *testing.T) {
	var seen []Watched
	for range 20 {
		seen = append(seen, Watched{Genre: Comedy, WatchedS: 1, DurationS: 30, Handle: "x"},
			Watched{Genre: Tech, WatchedS: 30, DurationS: 30, Handle: "y", Reaction: Like})
	}
	got := Choose(pool(80, Comedy, Tech, News), NewTaste(nil, nil, nil, seen), nil, 120, rng())
	of := func(g Genre) float64 { return share(got, func(c Clip) bool { return c.Genre == g }) }
	if of(Comedy) >= of(News) || of(News) >= of(Tech) {
		t.Fatalf("comedy %.2f news %.2f tech %.2f, want them rising", of(Comedy), of(News), of(Tech))
	}
}

func TestADislikedChannelIsHiddenUnlessItIsFollowed(t *testing.T) {
	clips := []Clip{
		{ID: "a", Handle: "bad", Region: VN, Genre: Music, Plays: 1000, Likes: 900},
		{ID: "b", Handle: "good", Region: VN, Genre: Music, Plays: 1000, Likes: 10},
	}
	if got := Choose(clips, NewTaste(nil, nil, []string{"bad"}, nil), nil, 2, rng()); len(got) != 1 || got[0].ID != "b" {
		t.Fatalf("chose %v", got)
	}
	if got := Choose(clips, NewTaste(nil, []string{"bad"}, []string{"bad"}, nil), nil, 2, rng()); len(got) != 2 {
		t.Fatalf("chose %v of a channel that is followed", got)
	}
}

func TestAHashtagSaysMoreThanTheTab(t *testing.T) {
	for caption, want := range map[string]Genre{
		"hát live #AmNhacViet":        Music,
		"hỏi #chatgpt chuyện này":     Tech,
		"một ngày của tôi #vlog":      Life,
		"nghe đêm khuya #truyenma":    Drama,
		"không có thẻ, chỉ nói music": Life,
	} {
		if got := GenreOf(Life, caption); got != want {
			t.Errorf("%q is %s, want %s", caption, got, want)
		}
	}
}

func TestWhatNobodyWantsIsLeftOut(t *testing.T) {
	good := Clip{ID: "1", Handle: "a", DurationS: 40}
	with := func(f func(*Found)) Found { x := Found{Clip: good}; f(&x); return x }
	for name, f := range map[string]Found{
		"an advertisement": with(func(f *Found) { f.Ad = true }),
		"a slide show":     with(func(f *Found) { f.Photos = true }),
		"a sale":           with(func(f *Found) { f.Caption = "áo đẹp, link ở bio nha" }),
		"a blink":          with(func(f *Found) { f.DurationS = 3 }),
		"a programme":      with(func(f *Found) { f.DurationS = 900 }),
	} {
		if f.Wanted() {
			t.Errorf("%s was kept", name)
		}
	}
	if !(Found{Clip: good}).Wanted() {
		t.Error("an ordinary clip was left out")
	}
}

func TestTastesAreGuessedFromWhatWasWatched(t *testing.T) {
	got := GuessGenres([]string{"Gaming", "Tech", "AI", "Tech", "Something else"})
	if len(got) != 2 || got[0] != Tech || got[1] != Games {
		t.Fatalf("guessed %v", got)
	}
	if GuessGenres([]string{"Something else"}) != nil {
		t.Fatal("a guess was made from nothing")
	}
}
