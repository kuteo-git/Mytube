package domain

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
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

func choose(pool []Clip, taste Taste, recent []Clip, count int, random *rand.Rand) []Clip {
	return Clips(Choose(pool, taste, recent, count, random))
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

func regionsOf(clips []Clip) (out []Region) {
	for _, c := range clips {
		out = append(out, c.Region)
	}
	return out
}

func in(regions ...Region) Taste { return NewTaste(nil, regions, nil, nil, nil, Lean{}) }

// runs is each region's clips on end, as they came.
func runs(clips []Clip) (regions []Region, lengths []int) {
	for i, c := range clips {
		if i == 0 || c.Region != clips[i-1].Region {
			regions, lengths = append(regions, c.Region), append(lengths, 0)
		}
		lengths[len(lengths)-1]++
	}
	return regions, lengths
}

func TestTheRegionsChosenTurnAboutARunAtATime(t *testing.T) {
	for _, c := range []struct {
		taste Taste
		of    []Region
	}{
		{in(US, KR), []Region{US, KR}},
		{in(VN, US, KR), []Region{VN, US, KR}},
		{in(VN, US, KR, JP), []Region{VN, US, KR, JP}},
	} {
		got, lengths := runs(choose(pool(40, Music, Tech, Comedy), c.taste, nil, 120, rng()))
		run := c.taste.Share(c.of[0]).InARow
		for _, n := range lengths[:len(lengths)-1] {
			if n != run {
				t.Fatalf("of %v came runs of %v", c.of, lengths)
			}
		}
		for i := range got[:len(got)-len(c.of)+1] {
			for _, r := range c.of {
				if !slices.Contains(got[i:i+len(c.of)], r) {
					t.Fatalf("of %v came %v: %s waits longer than its turn", c.of, got, r)
				}
			}
		}
	}
}

func TestAProfileThatChoseNoRegionHasVietnamAlone(t *testing.T) {
	got, _ := runs(choose(pool(40, Music, Tech, Comedy), in(), nil, 96, rng()))
	if !slices.Equal(got, []Region{VN}) {
		t.Fatalf("came %v", got)
	}
}

func TestARunGoesOnFromWhatWasJustShown(t *testing.T) {
	recent := []Clip{{ID: "a", Region: US}, {ID: "b", Region: VN}, {ID: "c", Region: VN}, {ID: "d", Region: VN}}
	got, lengths := runs(choose(pool(20, Music, Tech), in(VN, US), recent, 37, rng()))
	if !slices.Equal(got, []Region{VN, US}) || !slices.Equal(lengths, []int{17, 20}) {
		t.Fatalf("after three Vietnamese clips came %v %v", got, lengths)
	}
}

func TestARegionTakenOffEndsItsRunAndANewOneTakesItsTurn(t *testing.T) {
	recent := []Clip{{ID: "a", Region: VN}, {ID: "b", Region: US}}
	got, lengths := runs(choose(pool(20, Music, Tech), in(VN, KR), recent, 40, rng()))
	if !slices.Equal(got, []Region{KR, VN}) || !slices.Equal(lengths, []int{20, 20}) {
		t.Fatalf("came %v %v", got, lengths)
	}
}

func TestARegionNotChosenIsNotShownThoughItsChannelIsFollowed(t *testing.T) {
	clips := append(pool(5, Music), Clip{ID: "f", Handle: "friend", Region: KR, Genre: Music})
	for _, c := range choose(clips, NewTaste(nil, []Region{VN}, []string{"friend"}, nil, nil, Lean{}), nil, 50, rng()) {
		if c.Region != VN {
			t.Fatalf("%s is shown", c.ID)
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
	if got := choose(vn, in(VN, US), nil, 15, rng()); len(got) != 15 {
		t.Fatalf("%d clips of 15", len(got))
	}
}

func TestNoClipComesTwiceAndTheEndIsTheEnd(t *testing.T) {
	got := choose(pool(3, Music, Tech), in(VN, US), nil, 50, rng())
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
	taste := NewTaste([]Genre{Tech, Knowledge}, nil, nil, nil, nil, Lean{})
	got := choose(pool(60, Genres...), taste, nil, 160, rng())
	s := share(got, func(c Clip) bool { return c.Genre == Tech || c.Genre == Knowledge })
	if s < 0.7 || s > 0.95 {
		t.Fatalf("chosen genres are %.2f of what is shown, want about seven in eight", s)
	}
}

func TestNeitherAChannelTwiceInARowNorAGenreThreeTimes(t *testing.T) {
	got := choose(pool(40, Music, Tech, Comedy, News), NewTaste([]Genre{Music}, nil, nil, nil, nil, Lean{}), nil, 80, rng())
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
	got := choose(clips, NewTaste([]Genre{Music}, nil, []string{"friend"}, nil, nil, Lean{}), nil, 12, rng())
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
	got := choose(pool(80, Comedy, Tech, News), NewTaste(nil, nil, nil, nil, seen, Lean{}), nil, 120, rng())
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
	if got := choose(clips, NewTaste(nil, nil, nil, []string{"bad"}, nil, Lean{}), nil, 2, rng()); len(got) != 1 || got[0].ID != "b" {
		t.Fatalf("chose %v", got)
	}
	if got := choose(clips, NewTaste(nil, nil, []string{"bad"}, []string{"bad"}, nil, Lean{}), nil, 2, rng()); len(got) != 2 {
		t.Fatalf("chose %v of a channel that is followed", got)
	}
}

func TestAClipForChildrenIsHiddenUnlessItsChannelIsFollowed(t *testing.T) {
	for caption, want := range map[string]bool{
		"Lấy số #roblox #kechuyenroblox":            true,
		"Bắt Quả Tang #minecraft":                   true,
		"#regularshow #cartoonnetwork":              true,
		"Aloo BGD thông báo cái gì 2K12 nhò":        true,
		"수천번 밀어내야 했는데~ #연애 #08":                     true,
		"青春 #高校生":                                   true,
		"The Doom Slayer is coming #gaming":         false,
		"Đề thi Ngữ văn lớp 12 ở Đồng Nai hay thật": false,
		"2026 is one for the books #2026recap":      false,
		"kiểm tra bằng lái #2025 #xehoi":            false,
	} {
		clip := Clip{ID: "1", Handle: "a", Caption: caption, Region: VN}
		if got := in(VN).Hides(clip); got != want {
			t.Errorf("%q hidden: %v", caption, got)
		}
		if NewTaste(nil, []Region{VN}, []string{"a"}, nil, nil, Lean{}).Hides(clip) {
			t.Errorf("%q hidden though its channel is followed", caption)
		}
	}
	if !in(US).Hides(Clip{ID: "1", Handle: "pixar", Caption: "poor rex!!!", Region: US}) {
		t.Error("a children's channel is shown")
	}
}

func TestHowLongAClipWasWatchedSaysHowMuchItWasLiked(t *testing.T) {
	for _, c := range []struct {
		watched, lasts, want float64
	}{
		{30, 120, 1}, {12, 12, 1}, {15, 120, 0.5}, {6, 6, 0.5}, {8, 60, 0}, {1, 30, -1}, {1, 0, 0}, {2.5, 6, 0},
	} {
		if got := (Watched{WatchedS: c.watched, DurationS: c.lasts}).feeling(); got != c.want {
			t.Errorf("%v s of %v says %v, want %v", c.watched, c.lasts, got, c.want)
		}
	}
}

func seenOf(handle string, reaction Reaction, watched float64, times int) (out []Watched) {
	for range times {
		out = append(out, Watched{Genre: Beauty, Handle: handle, WatchedS: watched, DurationS: 60, Reaction: reaction})
	}
	return out
}

func TestAChannelIsAFavouriteFromOneLikeUntilItsClipsAreSkipped(t *testing.T) {
	liked, long, skips := seenOf("a", Like, 20, 1), seenOf("a", NoReaction, 31, 1), seenOf("a", NoReaction, 1, 4)
	for name, c := range map[string]struct {
		taste Taste
		want  bool
	}{
		"liked":            {NewTaste(nil, nil, nil, nil, liked, Lean{}), true},
		"watched long":     {NewTaste(nil, nil, nil, nil, long, Lean{}), true},
		"glanced at":       {NewTaste(nil, nil, nil, nil, seenOf("a", NoReaction, 8, 1), Lean{}), false},
		"skipped since":    {NewTaste(nil, nil, nil, nil, append(skips, liked...), Lean{}), false},
		"followed already": {NewTaste(nil, nil, []string{"a"}, nil, liked, Lean{}), false},
		"disliked since":   {NewTaste(nil, nil, nil, []string{"a"}, liked, Lean{}), false},
	} {
		if got := len(c.taste.Favourites(5)) == 1; got != c.want {
			t.Errorf("%s: a favourite is %v, want %v", name, got, c.want)
		}
	}
}

func TestEachClipSaysHowLikelyEachWayWasToChooseIt(t *testing.T) {
	var seen []Watched
	for range 20 {
		seen = append(seen, Watched{Genre: Games, WatchedS: 5, DurationS: 60, Handle: "x"},
			Watched{Genre: News, WatchedS: 14, DurationS: 60, Handle: "y"})
	}
	taste := NewTaste([]Genre{Games, News}, []Region{VN}, nil, nil, seen, Lean{})
	clips := pool(1, Games, News)
	n := map[Genre]float64{}
	for i := range 4000 {
		first := Choose(clips, taste, nil, 1, rand.New(rand.NewPCG(uint64(i), 7)))[0]
		n[first.Genre]++
		// Neither is a mark either way: the first way has nothing to tell them apart by.
		if math.Abs(first.Odds[ByFeeling]-0.5) > 1e-9 {
			t.Fatalf("by feeling %s had odds of %v", first.Genre, first.Odds[ByFeeling])
		}
		if seconds := first.Odds[BySeconds]; (first.Genre == News) != (seconds > 0.6) {
			t.Fatalf("by seconds %s had odds of %v", first.Genre, seconds)
		}
		if want := (first.Odds[ByFeeling] + first.Odds[BySeconds]) / 2; i == 3999 && math.Abs(n[first.Genre]/4000-want) > 0.03 {
			t.Fatalf("%s came %.2f of the time, its odds say %.2f", first.Genre, n[first.Genre]/4000, want)
		}
	}
}

func TestOneLongWatchMakesNoFavouriteBySeconds(t *testing.T) {
	clips := append(pool(5, Music), Clip{ID: "f", Handle: "a", Region: VN, Genre: Beauty})
	odds := func(seen []Watched) map[Way]float64 {
		for i := range 100 {
			taste := NewTaste([]Genre{Music}, []Region{VN}, nil, nil, seen, Lean{})
			if first := Choose(clips, taste, nil, 1, rand.New(rand.NewPCG(uint64(i), 7)))[0]; first.ID == "f" {
				return first.Odds
			}
		}
		t.Fatal("the channel's clip never came")
		return nil
	}
	for name, c := range map[string]struct {
		seen []Watched
		want bool
	}{
		"one long watch":   {seenOf("a", NoReaction, 40, 1), false},
		"two long watches": {seenOf("a", NoReaction, 40, 2), true},
		"a like":           {seenOf("a", Like, 5, 1), true},
	} {
		got := odds(c.seen)
		if got[ByFeeling] != 1 || (got[BySeconds] == 1) != c.want {
			t.Errorf("%s: odds %v", name, got)
		}
	}
}

func TestTheFavouritesAreTheStrongestAndThenTheLatest(t *testing.T) {
	seen := append(seenOf("latest", Like, 40, 1), seenOf("long", NoReaction, 40, 1)...)
	seen = append(seen, seenOf("earlier", Like, 40, 1)...)
	if got := NewTaste(nil, nil, nil, nil, seen, Lean{}).Favourites(2); !slices.Equal(got, []string{"latest", "earlier"}) {
		t.Fatalf("%v", got)
	}
}

func TestAFavouriteHasOneInFiveWhateverItsGenreAndNoMore(t *testing.T) {
	clips := pool(20, Music, Tech)
	for i := range 20 {
		clips = append(clips, Clip{ID: fmt.Sprint("f", i), Handle: "liked", Region: Regions[i%2], Genre: Beauty, Plays: 1000, Likes: 900})
	}
	got := choose(clips, NewTaste([]Genre{Music}, nil, nil, nil, seenOf("liked", Like, 40, 1), Lean{}), nil, 40, rng())
	var at []int
	for i, c := range got {
		if c.Handle == "liked" {
			at = append(at, i)
		}
	}
	if len(at) != 8 || at[0] != 0 {
		t.Fatalf("of 40 the liked channel's are at %v", at)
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
