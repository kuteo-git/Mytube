package domain

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

// channels is n channels with so many clips each.
func channels(name string, n, each int, genre Genre) (handles []string, clips []Clip) {
	for i := range n {
		h := fmt.Sprint(name, i)
		handles = append(handles, h)
		for j := range each {
			clips = append(clips, Clip{ID: fmt.Sprint(h, "-", j), Handle: h, Region: VN, Genre: genre, Plays: 100_000,
				Likes: int64(1000 + i*100 + j), PublishedAt: today.Add(-time.Duration(100+j) * time.Hour)})
		}
	}
	return handles, clips
}

func following(genres []Genre, followed ...string) Taste {
	return NewTaste(genres, nil, followed, nil, nil, Lean{})
}

func TestFourInFiveAreOfChannelsFollowedAndOfMany(t *testing.T) {
	followed, clips := channels("friend", 400, 3, Beauty)
	_, strangers := channels("stranger", 200, 3, Music)
	_, unticked := channels("unticked", 200, 3, Comedy)
	taste := following([]Genre{Music}, followed...)
	got := choose(slices.Concat(clips, strangers, unticked), taste, nil, 200, rng())
	met := map[string]bool{}
	for _, c := range got {
		if c.Genre == Comedy {
			t.Fatalf("%s is of a genre not ticked", c.ID)
		}
		if taste.Followed[c.Handle] {
			met[c.Handle] = true
		}
	}
	if s := share(got, func(c Clip) bool { return taste.Followed[c.Handle] }); s < 0.73 || s > 0.87 || len(met) < 100 {
		t.Fatalf("%.2f are of channels followed, of %d of them", s, len(met))
	}
}

func TestAChannelComesAgainAfterTwentyClipsOrAsFarOnAsThereAreChannels(t *testing.T) {
	nearest := func(clips []Clip) int {
		at, least := map[string]int{}, len(clips)
		for i, c := range clips {
			if was, met := at[c.Handle]; met {
				least = min(least, i-was)
			}
			at[c.Handle] = i
		}
		return least
	}
	for _, c := range []struct{ channels, want int }{{60, 21}, {15, 11}, {8, 6}, {3, 2}} {
		followed, clips := channels("friend", c.channels, 30, Music)
		if got := nearest(choose(clips, following(nil, followed...), nil, 60, rng())); got < c.want {
			t.Errorf("of %d channels one came again after %d clips, want %d", c.channels, got, c.want)
		}
	}
	// The five followed have their turn and no more, for the others are there.
	followed, clips := channels("friend", 5, 30, Music)
	_, strangers := channels("stranger", 60, 5, Tech)
	if got := nearest(choose(append(clips, strangers...), following(nil, followed...), nil, 100, rng())); got < 21 {
		t.Errorf("five channels followed: one came again after %d clips", got)
	}
}

func TestOneChannelAloneGivesAllThatIsAsked(t *testing.T) {
	_, clips := channels("a", 1, 3, Music)
	if got := choose(clips, in(VN), nil, 3, rng()); len(got) != 3 {
		t.Fatalf("%d clips of 3", len(got))
	}
}

func TestAGenreNotTickedComesOnlyWhenNothingElseIsLeft(t *testing.T) {
	_, music := channels("m", 2, 3, Music)
	_, comedy := channels("c", 9, 3, Comedy)
	got := choose(append(comedy, music...), following([]Genre{Music}), nil, 10, rng())
	for i, c := range got {
		if (c.Genre == Music) != (i < 6) {
			t.Fatalf("clip %d is %s", i, c.ID)
		}
	}
	if len(got) != 10 {
		t.Fatalf("%d clips of 10", len(got))
	}
}

func TestAChannelLikedComesAgainButNotForAGenreUnticked(t *testing.T) {
	_, clips := channels("stranger", 200, 2, Music)
	_, liked := channels("liked", 1, 10, Music)
	_, off := channels("off", 1, 10, Comedy)
	seen := []Watched{{Handle: "liked0", Genre: Music, WatchedS: 20, DurationS: 60, Reaction: Like},
		{Handle: "off0", Genre: Comedy, WatchedS: 20, DurationS: 60, Reaction: Like}}
	n := map[string]int{}
	for _, c := range choose(slices.Concat(clips, liked, off), NewTaste([]Genre{Music}, nil, nil, nil, seen, Lean{}), nil, 100, rng()) {
		n[c.Handle]++
	}
	if n["liked0"] < 4 || n["off0"] != 0 {
		t.Fatalf("the channel liked came %d times of 100, the one of a genre not ticked %d", n["liked0"], n["off0"])
	}
}

func TestTheNewsOfAChannelFollowedIsItsNewestAndHasItsTurn(t *testing.T) {
	followed, clips := channels("friend", 300, 2, Music)
	papers, news := channels("paper", 10, 9, News)
	for i := range news {
		// The best liked are the oldest.
		news[i].PublishedAt = today.Add(-time.Duration(1+10*(i%9)) * time.Hour)
		news[i].Likes = int64(1000 * (i % 9))
	}
	for i := range clips {
		clips[i].Genre = []Genre{Music, Beauty, Food}[i/2%3]
	}
	got := choose(append(clips, news...), following(nil, append(followed, papers...)...), nil, 200, rng())
	met, n := map[string]bool{}, 0
	for _, c := range got {
		if c.Genre != News {
			continue
		}
		n++
		if !met[c.Handle] && today.Sub(c.PublishedAt) != time.Hour {
			t.Fatalf("%s came before the newest of its channel", c.ID)
		}
		met[c.Handle] = true
	}
	if n < 15 || n > 45 {
		t.Fatalf("%d of 200 are news, want about one in eight", n)
	}
}

func TestOneSeedChoosesTheSame(t *testing.T) {
	followed, clips := channels("friend", 30, 3, Music)
	_, others := channels("stranger", 30, 3, Tech)
	once := func() []Clip {
		return choose(append(clips, others...), following(nil, followed...), nil, 60, rand.New(rand.NewPCG(5, 5)))
	}
	if first := once(); !slices.EqualFunc(first, once(), func(a, b Clip) bool { return a.ID == b.ID }) {
		t.Fatal("the same seed chose others")
	}
}
