package domain

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

func held(region Region, genre Genre, seconds float64, times int) (out []Watched) {
	for range times {
		out = append(out, Watched{Region: region, Genre: genre, Handle: "h", WatchedS: seconds, DurationS: 60})
	}
	return out
}

func leaning(vn, us int) Lean { return Lean{Regions: map[Region]int{VN: vn, US: us}} }

func of(taste Taste) map[Region]float64 {
	out := map[Region]float64{}
	for _, r := range taste.Regions() {
		out[r] = taste.Share(r).Of
	}
	return out
}

func wantShares(t *testing.T, name string, taste Taste, want map[Region]float64, within float64) {
	t.Helper()
	sum := 0.0
	for r, s := range of(taste) {
		sum += s
		// Asked the right way round: nothing is true of NaN.
		if !(s >= leastShare-1e-9) {
			t.Errorf("%s: %s has %.3f, under the least", name, r, s)
		}
		if w, ok := want[r]; ok && !(math.Abs(s-w) <= within) {
			t.Errorf("%s: %s has %.3f, want %.3f", name, r, s, w)
		}
	}
	if !(math.Abs(sum-1) <= 1e-9) {
		t.Errorf("%s: the shares add up to %f", name, sum)
	}
}

func TestTheSharesStartFromWhatIsWatchedOnMytube(t *testing.T) {
	for name, c := range map[string]struct {
		regions []Region
		lean    Lean
		want    map[Region]float64
	}{
		"four ticked, no clip seen": {Regions, leaning(71, 29), map[Region]float64{VN: .568, US: .232, KR: .1, JP: .1}},
		"one ticked":                {[]Region{KR}, leaning(71, 29), map[Region]float64{KR: 1}},
		"none ticked is watched":    {[]Region{KR, JP}, leaning(71, 29), map[Region]float64{KR: .5, JP: .5}},
		"nothing watched there":     {Regions, Lean{}, map[Region]float64{VN: .25, US: .25, KR: .25, JP: .25}},
	} {
		wantShares(t, name, NewTaste(nil, c.regions, nil, nil, nil, c.lean), c.want, 0.01)
	}
}

// The numbers are the formula's, worked out apart from this code.
func TestTheSharesAreExactlyThese(t *testing.T) {
	for name, c := range map[string]struct {
		seen []Watched
		lean Lean
		vn   float64
	}{
		"held longer, past a minute, with videos of a region not ticked": {slices.Concat(held(VN, Music, 5, 12), held(US, Music, 100, 4)),
			Lean{Regions: map[Region]int{VN: 30, US: 10, KR: 60}}, 0.3155},
		"a thousand videos count as a hundred": {slices.Concat(held(VN, Music, 6, 50), held(US, Music, 6, 50)), leaning(900, 100), 0.7000},
	} {
		if got := of(NewTaste(nil, []Region{VN, US}, nil, nil, c.seen, c.lean))[VN]; math.Abs(got-c.vn) > 0.0001 {
			t.Errorf("%s: Vietnam has %.4f, want %.4f", name, got, c.vn)
		}
	}
}

func TestNoShareIsUnderTheLeastWhenAnotherIsRaisedToIt(t *testing.T) {
	got := parts(Regions, map[Region]float64{VN: .845, US: .105, KR: .025, JP: .025})
	sum := 0.0
	for r, s := range got {
		sum += s.Of
		if s.Of < leastShare-1e-9 {
			t.Errorf("%s has %.3f", r, s.Of)
		}
	}
	if math.Abs(sum-1) > 1e-9 {
		t.Fatalf("they add up to %f", sum)
	}
}

func TestTheRegionHeldLongestHasTheLargestShare(t *testing.T) {
	seen := slices.Concat(held(VN, Music, 4, 200), held(US, Music, 4, 150), held(KR, Music, 40, 100), held(JP, Music, 4, 50))
	shares := of(NewTaste(nil, Regions, nil, nil, seen, leaning(71, 29)))
	if shares[KR] < 0.6 {
		t.Fatalf("Korea, held ten times as long, has %v", shares)
	}
	wantShares(t, "Korea held", NewTaste(nil, Regions, nil, nil, seen, leaning(71, 29)), nil, 0)
}

func TestTheClipsWatchedOutweighMytubeInTheEnd(t *testing.T) {
	some, many := slices.Concat(held(VN, Music, 6, 10), held(US, Music, 6, 10)), slices.Concat(held(VN, Music, 6, 250), held(US, Music, 6, 250))
	early, late := of(NewTaste(nil, []Region{VN, US}, nil, nil, some, leaning(90, 10))), of(NewTaste(nil, []Region{VN, US}, nil, nil, many, leaning(90, 10)))
	if early[VN] < 0.8 || late[VN] > 0.6 {
		t.Fatalf("held alike, Vietnam has %.2f after 20 clips and %.2f after 500", early[VN], late[VN])
	}
}

func TestALikeCountsForItsRegionAndADislikeAgainst(t *testing.T) {
	even := slices.Concat(held(VN, Music, 6, 40), held(US, Music, 6, 40))
	share := func(reaction Reaction) float64 {
		seen := slices.Clone(even)
		for i := range 10 {
			seen[i].Reaction = reaction
		}
		return of(NewTaste(nil, []Region{VN, US}, nil, nil, seen, Lean{}))[VN]
	}
	if share(Like) <= 0.52 || share(Dislike) >= 0.48 {
		t.Fatalf("liked %.2f, disliked %.2f", share(Like), share(Dislike))
	}
	one, minute := Watched{Reaction: Like, WatchedS: 2}, 60.0
	if one.seconds() != minute || (Watched{Reaction: Dislike, WatchedS: 50}).seconds() != 0 {
		t.Fatal("a like is a minute, a dislike nothing")
	}
}

func TestARegionTakenOffHasNoSayInTheOthersShares(t *testing.T) {
	seen := slices.Concat(held(VN, Music, 9, 60), held(US, Music, 5, 60))
	with := of(NewTaste(nil, []Region{VN, US}, nil, nil, append(held(KR, Music, 50, 100), seen...), leaning(5, 5)))
	without := of(NewTaste(nil, []Region{VN, US}, nil, nil, seen, leaning(5, 5)))
	if math.Abs(with[VN]-without[VN]) > 1e-9 {
		t.Fatalf("Vietnam has %.3f, and %.3f with Korean clips once watched", without[VN], with[VN])
	}
}

// leant is a taste whose shares are those of the lean.
func leant(shares map[Region]int) Taste {
	var regions []Region
	for _, r := range Regions {
		if shares[r] > 0 {
			regions = append(regions, r)
		}
	}
	return NewTaste(nil, regions, nil, nil, nil, Lean{Regions: shares})
}

func TestAThousandClipsAreOfEachRegionByItsShare(t *testing.T) {
	clips := pool(300, Music, Tech, Comedy)
	profiles := []Taste{
		NewTaste(nil, Regions, nil, nil, append(held(VN, Music, 25, 100), held(US, Music, 5, 100)...), leaning(90, 10)),
		NewTaste(nil, Regions, nil, nil, slices.Concat(held(VN, Music, 6, 50), held(US, Music, 6, 50), held(KR, Music, 6, 50), held(JP, Music, 6, 50)), Lean{}),
		NewTaste(nil, Regions, nil, nil, nil, leaning(71, 29)),
	}
	for vn := 10; vn <= 80; vn += 23 {
		for us := 10; us <= 90-vn; us += 17 {
			shares := map[Region]int{VN: vn, US: us}
			if rest := 100 - vn - us; rest >= 20 {
				shares[KR], shares[JP] = rest/2, rest-rest/2
			} else {
				shares[KR] = rest
			}
			profiles = append(profiles, leant(shares))
		}
	}
	for i, taste := range profiles {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			random := rand.New(rand.NewPCG(1, uint64(i)))
			var got []Clip
			// As a phone asks: a few at a time, after what came before.
			left := clips
			for len(got) < 1000 {
				next := choose(left, taste, last(got, LooksBack), 200, random)
				got = append(got, next...)
				had := map[string]bool{}
				for _, c := range got {
					had[c.ID] = true
				}
				left = slices.DeleteFunc(slices.Clone(clips), func(c Clip) bool { return had[c.ID] })
				if len(next) == 0 {
					break
				}
			}
			for r, want := range of(taste) {
				if s := share(got, func(c Clip) bool { return c.Region == r }); math.Abs(s-want) > 0.05 {
					t.Errorf("%s is %.3f of what came, its share %.3f of %v", r, s, want, of(taste))
				}
			}
		})
	}
}

func TestARegionJustChosenDoesNotCatchUp(t *testing.T) {
	clips := pool(150, Music, Tech, Comedy)
	before := choose(clips, in(VN, US, KR), nil, 400, rng())
	taste := leant(map[Region]int{VN: 33, US: 33, KR: 17, JP: 17})
	got := choose(clips, taste, last(before, LooksBack), 400, rng())
	n := 0
	for _, c := range got {
		if c.Region == JP {
			n++
		}
	}
	if n < 40 || n > 100 {
		t.Fatalf("Japan has %d of the next 400, its share 68", n)
	}
}

func TestARegionWithNothingReadyIsPassedOver(t *testing.T) {
	clips := slices.DeleteFunc(pool(40, Music, Tech), func(c Clip) bool { return c.Region == VN })
	if got := choose(clips, leant(map[Region]int{VN: 70, US: 20, KR: 10}), nil, 40, rng()); len(got) != 40 {
		t.Fatalf("%d clips of 40", len(got))
	}
}

// ----- the most viewed

// withMostViewed marks a tenth of the pool, spread over its channels.
func withMostViewed(clips []Clip) []Clip {
	for i := range clips {
		clips[i].MostViewed = i%10 == 3
	}
	return clips
}

func TestARegionHeldLessIsPulledBackByItsMostViewed(t *testing.T) {
	taste := leant(map[Region]int{VN: 40, US: 30, KR: 20, JP: 10})
	for r, want := range map[Region]float64{VN: 0, US: 0, KR: 0.5, JP: 1} {
		if got := taste.Share(r).MostViewed; got != want {
			t.Errorf("%s with %.2f: %.1f of its clips are to be most viewed, want %.1f", r, taste.Share(r).Of, got, want)
		}
	}
}

// alone is n clips of one region and genre, each of its own channel, one in ten
// of them most viewed. Those are liked the least, so none comes for its worth.
func alone(region Region, n int) (out []Clip) {
	for i := range n {
		c := Clip{ID: fmt.Sprint(region, i), Handle: fmt.Sprint(region, i), Region: region, Genre: Music, Plays: 1000, Likes: int64(500 + i)}
		if i%10 == 0 {
			c.MostViewed, c.Likes = true, 0
		}
		out = append(out, c)
	}
	return out
}

func TestHalfOfAMediumRegionIsItsMostViewed(t *testing.T) {
	random := rng()
	for name, c := range map[string]struct {
		shares map[Region]int
		want   float64
	}{
		"the least": {map[Region]int{VN: 90, KR: 10}, 1},
		"medium":    {map[Region]int{VN: 80, KR: 20}, 0.5},
		"even":      {map[Region]int{VN: 50, KR: 50}, 0},
	} {
		n := 0
		for range 1000 {
			if choose(alone(KR, 50), leant(c.shares), nil, 1, random)[0].MostViewed {
				n++
			}
		}
		if got := float64(n) / 1000; math.Abs(got-c.want) > 0.05 {
			t.Errorf("%s: %.2f are of the most viewed, want %.2f", name, got, c.want)
		}
	}
}

func TestTheMostViewedRunOutWithoutAGap(t *testing.T) {
	for seed := range uint64(50) {
		got := choose(alone(JP, 60), leant(map[Region]int{VN: 90, JP: 10}), nil, 60, rand.New(rand.NewPCG(seed, 0)))
		if len(got) != 60 {
			t.Fatalf("%d clips of 60", len(got))
		}
		for i, c := range got {
			if c.MostViewed != (i < 6) {
				t.Fatalf("seed %d: clip %d of 60, 6 of them most viewed: %v", seed, i, c.MostViewed)
			}
		}
	}
}

func TestTheMostViewedOfOneChannelDoNotComeOnEnd(t *testing.T) {
	var clips []Clip
	for _, c := range pool(30, Music, Tech, Comedy) {
		if c.Region == KR {
			clips = append(clips, c)
		}
	}
	for i := range 12 {
		clips = append(clips, Clip{ID: string(rune('a' + i)), Handle: "bts", Region: KR, Genre: Music, MostViewed: true, Plays: 1e7})
	}
	taste := leant(map[Region]int{VN: 90, KR: 10})
	got := choose(clips, taste, nil, 40, rng())
	for i := 1; i < len(got); i++ {
		if got[i].Handle == got[i-1].Handle {
			t.Fatalf("%s twice on end", got[i].Handle)
		}
	}
	if share(got, func(c Clip) bool { return c.Handle == "bts" }) == 0 {
		t.Fatal("none of the most viewed came")
	}
}

func TestAFollowedChannelHasItsTurnAmongTheMostViewed(t *testing.T) {
	clips := []Clip{{ID: "new", Handle: "friend", Region: JP, Genre: Music}}
	for _, c := range withMostViewed(pool(30, Music, Tech)) {
		if c.Region == JP {
			clips = append(clips, c)
		}
	}
	taste := NewTaste(nil, []Region{VN, JP}, []string{"friend"}, nil, nil, leaning(100, 0))
	if got := choose(clips, taste, nil, 1, rng()); got[0].ID != "new" {
		t.Fatalf("%s came before the followed channel's", got[0].ID)
	}
}

func TestTheMostViewedDoNotBringGenresNotChosen(t *testing.T) {
	var clips []Clip
	for i, c := range pool(400, Music, Tech, Comedy, News, Sport) {
		if c.Region == KR {
			// Those of the genres chosen are soon gone.
			c.MostViewed = i%10 == 3 && c.Genre != Music && c.Genre != Tech || i%100 == 3
			clips = append(clips, c)
		}
	}
	got := choose(clips, NewTaste([]Genre{Music, Tech}, []Region{VN, KR}, nil, nil, nil, leaning(100, 0)), nil, 850, rng())
	if s := share(got, func(c Clip) bool { return c.Genre != Music && c.Genre != Tech }); math.Abs(s-0.125) > 0.03 {
		t.Fatalf("genres not chosen are %.3f, want one in eight", s)
	}
}

// With nothing watched the ways think alike, so the odds they give one clip
// differ only if they chose from different ones.
func TestThePullBackIsTossedOnceForBothWays(t *testing.T) {
	for i, pick := range Choose(alone(KR, 200), leant(map[Region]int{VN: 80, KR: 20}), nil, 100, rng()) {
		if a, b := pick.Odds[ByFeeling], pick.Odds[BySeconds]; a == 0 || math.Abs(a-b) > 1e-9 {
			t.Fatalf("pick %d: odds %.3f by feeling, %.3f by seconds", i, a, b)
		}
	}
}

func TestBothWaysChooseFromTheSameClips(t *testing.T) {
	seen := slices.Concat(held(KR, Music, 30, 30), held(KR, Tech, 4, 30))
	taste := NewTaste(nil, []Region{VN, KR}, nil, nil, seen, leaning(100, 0))
	c := chooser{taste: taste, random: rng()}
	for _, clip := range withMostViewed(pool(30, Music, Tech, Comedy)) {
		if clip.Region == KR {
			c.after = nil
			if c.left == nil {
				c.left = map[Region][]candidate{}
			}
			c.left[KR] = append(c.left[KR], candidate{clip, 1})
		}
	}
	for _, mostViewed := range []bool{false, true} {
		for _, way := range Ways {
			sum := 0.0
			for id, p := range c.odds(c.left[KR], way, mostViewed) {
				sum += p
				at := slices.IndexFunc(c.left[KR], func(x candidate) bool { return x.ID == id })
				if mostViewed && !c.left[KR][at].MostViewed {
					t.Errorf("%s: %s, not of the most viewed, has odds", way, id)
				}
			}
			if math.Abs(sum-1) > 1e-9 {
				t.Errorf("%s, most viewed %v: the odds add up to %f", way, mostViewed, sum)
			}
		}
	}
}
