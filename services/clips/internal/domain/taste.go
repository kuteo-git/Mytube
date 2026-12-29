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

// long is a watch that says the clip was liked.
func (w Watched) long() bool { return w.feeling() >= 1 }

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

// Way is how a liking is read from what was watched. Two are tried side by
// side, until what was watched of each says which is the better.
type Way string

const (
	// By what each watch says for or against, adding up.
	ByFeeling Way = "feeling"
	// By how long a genre's clips hold beside the profile's others, which tells
	// apart genres that are all half watched; and a channel is a favourite for a
	// like, a save or a second long watch, not for one.
	BySeconds Way = "seconds"
)

var Ways = []Way{ByFeeling, BySeconds}

// Taste is how much a profile wants each genre and channel, 1 being neither
// more nor less than any other.
type Taste struct {
	Chosen   map[Genre]bool
	regions  []Region
	Followed map[string]bool
	disliked map[string]bool
	genres   map[Way]map[Genre]float64
	channels map[string]float64
	// Liked enough to be read for more, the strongest first.
	favourites []string
	// Those of them that are so by seconds too.
	sure map[string]bool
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
	// By seconds: the clips before a genre is believed half way, and how much
	// more often it comes for holding longer. Three makes a genre watched for
	// twelve seconds beside one for five some four times as frequent.
	secondsDoubt = 8
	secondsPull  = 3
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
	t.genres = map[Way]map[Genre]float64{
		ByFeeling: learn(seen, func(w Watched) Genre { return w.Genre }, genreDoubt),
		BySeconds: learnSeconds(seen),
	}
	t.channels = learn(seen, func(w Watched) string { return w.Handle }, channelDoubt)
	t.sure = map[string]bool{}
	long := map[string]int{}
	for _, w := range seen {
		if w.long() {
			long[w.Handle]++
		}
		if w.Reaction == Like || w.Saved || long[w.Handle] >= 2 {
			t.sure[w.Handle] = true
		}
	}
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
		out[k] = weight(s / (n[k] + doubt))
	}
	return out
}

// learnSeconds goes by the logarithm, or one clip left playing would be worth
// ten that were watched.
func learnSeconds(seen []Watched) map[Genre]float64 {
	mean := 0.0
	for _, w := range seen {
		mean += math.Log1p(w.seconds()) / float64(len(seen))
	}
	sum, n := map[Genre]float64{}, map[Genre]float64{}
	for _, w := range seen {
		sum[w.Genre] += math.Log1p(w.seconds()) - mean
		n[w.Genre]++
	}
	out := map[Genre]float64{}
	for g, s := range sum {
		out[g] = weight(secondsPull * s / (n[g] + secondsDoubt))
	}
	return out
}

func weight(liking float64) float64 { return math.Min(3, math.Max(0.2, math.Exp(liking))) }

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
// from a channel not followed and is for children, or a clip of that channel
// was disliked.
func (t Taste) Hides(c Clip) bool {
	return !slices.Contains(t.Regions(), c.Region) || !t.Followed[c.Handle] && (t.disliked[c.Handle] || c.ForChildren())
}

// Favourites are the channels liked without being followed, up to most: by
// feeling, which has all that are so by seconds.
func (t Taste) Favourites(most int) []string { return t.favourites[:min(most, len(t.favourites))] }

func (t Taste) favourite(handle string, way Way) bool {
	return slices.Contains(t.favourites, handle) && (way == ByFeeling || t.sure[handle])
}

// Seeks is whether a channel's clips are wanted for being its own, whatever
// their genre.
func (t Taste) Seeks(handle string) bool { return t.Followed[handle] || t.favourite(handle, ByFeeling) }

func (t Taste) genre(g Genre, way Way) float64 {
	if w, ok := t.genres[way][g]; ok {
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
