package domain

import (
	"math"
	"slices"
	"sort"
)

// Watched is one clip a profile has seen, and what it made of it.
type Watched struct {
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

// Taste is how much a profile wants each genre and channel, 1 being neither
// more nor less than any other.
type Taste struct {
	Chosen   map[Genre]bool
	regions  []Region
	Followed map[string]bool
	disliked map[string]bool
	genres   map[Genre]float64
	channels map[string]float64
	// Liked enough to be read for more, the strongest first.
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
// clip of which was disliked, and what was watched, the latest first.
func NewTaste(chosen []Genre, regions []Region, followed, disliked []string, seen []Watched) Taste {
	t := Taste{Chosen: map[Genre]bool{}, regions: regions, Followed: map[string]bool{}, disliked: map[string]bool{}}
	for _, g := range chosen {
		t.Chosen[g] = true
	}
	for _, h := range followed {
		t.Followed[h] = true
	}
	for _, h := range disliked {
		t.disliked[h] = true
	}
	t.genres = learn(seen, func(w Watched) Genre { return w.Genre }, genreDoubt)
	t.channels = learn(seen, func(w Watched) string { return w.Handle }, channelDoubt)
	met := map[string]bool{}
	for _, w := range seen {
		if h := w.Handle; !met[h] && !t.Followed[h] && !t.disliked[h] && t.channel(h) >= favouriteFrom {
			t.favourites = append(t.favourites, h)
		}
		met[w.Handle] = true
	}
	sort.SliceStable(t.favourites, func(i, j int) bool { return t.channel(t.favourites[i]) > t.channel(t.favourites[j]) })
	return t
}

func learn[K comparable](seen []Watched, of func(Watched) K, doubt float64) map[K]float64 {
	sum, n := map[K]float64{}, map[K]float64{}
	for _, w := range seen {
		sum[of(w)] += w.feeling()
		n[of(w)]++
	}
	out := map[K]float64{}
	for k, s := range sum {
		out[k] = math.Min(3, math.Max(0.2, math.Exp(s/(n[k]+doubt))))
	}
	return out
}

// Wants is whether a genre is among those chosen; with none chosen, any is.
func (t Taste) Wants(g Genre) bool { return len(t.Chosen) == 0 || t.Chosen[g] }

// Regions is where the clips are from, never none.
func (t Taste) Regions() []Region {
	if len(t.regions) == 0 {
		return firstRegions
	}
	return t.regions
}

// Hides is whether a clip is never shown: it is from a region not chosen, or
// its channel has a clip disliked and is not followed.
func (t Taste) Hides(c Clip) bool {
	return !slices.Contains(t.Regions(), c.Region) || t.disliked[c.Handle] && !t.Followed[c.Handle]
}

// Favourites are the channels liked without being followed, up to most.
func (t Taste) Favourites(most int) []string { return t.favourites[:min(most, len(t.favourites))] }

func (t Taste) favourite(handle string) bool { return slices.Contains(t.favourites, handle) }

// Seeks is whether a channel's clips are wanted for being its own, whatever
// their genre.
func (t Taste) Seeks(handle string) bool { return t.Followed[handle] || t.favourite(handle) }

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
