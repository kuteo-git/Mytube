package domain

import (
	"math"
	"slices"
	"sort"
)

// Watched is one clip a profile has seen, and what it made of it.
type Watched struct {
	Region    Region
	Genre     Genre
	Handle    string
	WatchedS  float64
	DurationS float64
	Reaction  Reaction
	Saved     bool
}

// feeling is what a watch says: a like is worth three clips watched for long.
// In seconds and not in shares alone, or a long clip watched for half a minute
// says nothing and a short one that looped twice says all.
func (w Watched) feeling() float64 {
	sum := 0.0
	switch w.Reaction {
	case Like:
		sum += 3
	case Dislike:
		sum -= 4
	}
	if w.Saved {
		sum += 3
	}
	share := 0.0
	if w.DurationS > 0 {
		share = w.WatchedS / w.DurationS
	}
	seenOut := share >= 0.9
	switch {
	case w.WatchedS >= 30, seenOut && w.WatchedS >= 10:
		sum++
	case w.WatchedS >= 15, seenOut:
		sum += 0.5
	case w.DurationS > 0 && w.WatchedS < 3 && share < 0.3:
		sum--
	}
	return sum
}

// seconds is how long the clip held, a like or a save counting as a minute.
func (w Watched) seconds() float64 {
	switch {
	case w.Reaction == Dislike:
		return 0
	case w.Reaction == Like || w.Saved:
		return max(w.WatchedS, 60)
	}
	return w.WatchedS
}

// Taste is how much a profile wants each genre and channel, 1 being neither
// more nor less than any other.
type Taste struct {
	Chosen   map[Genre]bool
	regions  []Region
	Followed map[string]bool
	disliked map[string]bool
	// What was watched on Mytube.
	Lean Lean
	// By the clips watched and the lean.
	genres   map[Genre]float64
	shares   map[Region]Share
	channels map[string]float64
	// Liked enough to be read for more, and of a genre chosen; the strongest
	// first.
	favourites []string
}

// The watches it takes before a genre or a channel is believed half way: one
// skipped clip says little of its genre, and more of its channel.
const (
	genreDoubt   = 12
	channelDoubt = 2
	// A channel wanted this much is a favourite: from one like, one save or one
	// long watch, until some thirteen clips of it leave no mark or three are
	// skipped.
	favouriteFrom = 1.2
)

// NewTaste is of the genres and regions chosen, the channels followed, those a
// clip of which was disliked, what was watched, the latest first, and what was
// watched on Mytube.
func NewTaste(chosen []Genre, regions []Region, followed, disliked []string, seen []Watched, lean Lean) Taste {
	t := Taste{Chosen: map[Genre]bool{}, regions: regions, Followed: map[string]bool{}, disliked: map[string]bool{},
		Lean: lean, genres: map[Genre]float64{}, channels: map[string]float64{}}
	for _, g := range chosen {
		t.Chosen[g] = true
	}
	for _, h := range followed {
		t.Followed[h] = true
	}
	for _, h := range disliked {
		t.disliked[h] = true
	}
	felt := feelings(seen, func(w Watched) Genre { return w.Genre })
	for _, g := range Genres {
		t.genres[g] = weight(felt.sum[g], felt.n[g], genreDoubt, lean.genre(g))
	}
	t.shares = shares(t.Regions(), seen, lean)
	of := feelings(seen, func(w Watched) string { return w.Handle })
	for h, sum := range of.sum {
		t.channels[h] = weight(sum, of.n[h], channelDoubt, 0)
	}
	met := map[string]bool{}
	for _, w := range seen {
		if h := w.Handle; !met[h] && t.Wants(w.Genre) && !t.Followed[h] && !t.disliked[h] && t.channel(h) >= favouriteFrom {
			t.favourites = append(t.favourites, h)
		}
		met[w.Handle] = true
	}
	sort.SliceStable(t.favourites, func(i, j int) bool { return t.channel(t.favourites[i]) > t.channel(t.favourites[j]) })
	return t
}

// tally is how much was made of each of something, and how many clips say so.
type tally[K comparable] struct {
	sum, n map[K]float64
	all    int
}

func feelings[K comparable](seen []Watched, of func(Watched) K) tally[K] {
	t := tally[K]{sum: map[K]float64{}, n: map[K]float64{}}
	for _, w := range seen {
		t.sum[of(w)] += w.feeling()
		t.n[of(w)]++
	}
	return t
}

// tallyOf is how long the clips of each hold, more or less than those of all
// that count. By the logarithm, or one clip left playing would be worth ten
// that were watched.
func tallyOf[K comparable](seen []Watched, of func(Watched) (K, bool), longest float64) tally[K] {
	t := tally[K]{sum: map[K]float64{}, n: map[K]float64{}}
	mean := 0.0
	for _, w := range seen {
		if k, counts := of(w); counts {
			held := math.Log1p(min(w.seconds(), longest))
			t.sum[k] += held
			t.n[k]++
			t.all++
			mean += held
		}
	}
	for k := range t.sum {
		t.sum[k] -= mean / float64(t.all) * t.n[k]
	}
	return t
}

// weight is how much something is wanted, as it leans until it is watched:
// the lean counts as so many watches as there is doubt.
func weight(liking, n, doubt, lean float64) float64 {
	return math.Min(3, math.Max(0.2, math.Exp((liking+doubt*lean)/(n+doubt))))
}

// Wants is whether a genre is among those chosen; with none chosen, any is. What
// is watched has no say: a genre is unticked by somebody who may watch it all
// day.
func (t Taste) Wants(g Genre) bool { return len(t.Chosen) == 0 || t.Chosen[g] }

// Share is a chosen region's part of the clips.
func (t Taste) Share(r Region) Share { return t.shares[r] }

// Regions is where the clips are from, never none.
func (t Taste) Regions() []Region {
	if len(t.regions) == 0 {
		return firstRegions
	}
	return t.regions
}

// Hides is whether a clip is never shown: it is from a region not chosen, or
// from a channel not followed and is for children, or a clip of that channel
// was disliked.
func (t Taste) Hides(c Clip) bool {
	return !slices.Contains(t.Regions(), c.Region) || !t.Followed[c.Handle] && (t.disliked[c.Handle] || c.ForChildren())
}

// Favourites are the channels liked without being followed, up to most.
func (t Taste) Favourites(most int) []string { return t.favourites[:min(most, len(t.favourites))] }

func (t Taste) favourite(handle string) bool { return slices.Contains(t.favourites, handle) }

// Seeks is whether a clip is wanted for its channel: a channel followed, or one
// liked and of a genre chosen.
func (t Taste) Seeks(c Clip) bool {
	return t.Followed[c.Handle] || t.favourite(c.Handle) && t.Wants(c.Genre)
}

func (t Taste) genre(g Genre) float64 {
	if w, ok := t.genres[g]; ok {
		return w
	}
	return 1
}

func (t Taste) channel(handle string) float64 {
	if w, ok := t.channels[handle]; ok {
		return w
	}
	return 1
}
