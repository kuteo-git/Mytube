package domain

import (
	"math/rand/v2"
	"slices"
	"sort"
)

const (
	// One in this many is from outside the genres chosen, so that a taste can
	// widen.
	oneOutside = 8
	// A followed channel's new clips come first, but not one after another;
	// and a favourite's after them, one clip in five.
	betweenFollowed   = 2
	betweenFavourites = 4
	sameGenreInARow   = 2
)

// LooksBack is how many of the last clips shown the rules ask about: a run of
// each region, and some to spare for shares that have moved since.
const LooksBack = cycle + 8

// Pick is a clip chosen, and how likely each way of reading the taste was to
// choose it there.
type Pick struct {
	Clip
	Odds map[Way]float64
}

// Clips is what was picked.
func Clips(picks []Pick) []Clip {
	out := make([]Clip, len(picks))
	for i, p := range picks {
		out[i] = p.Clip
	}
	return out
}

// Choose picks up to count of pool to be shown after recent (oldest first):
// the taste's regions turn about, a run of each as long as its share, mostly
// the genres it chose, drawn as often as it likes them, and of each genre the
// best. The same channel never comes twice in a row, nor one genre three times,
// while there is anything else. Each pick is by one of the Ways, by the toss of
// a coin.
func Choose(pool []Clip, taste Taste, recent []Clip, count int, random *rand.Rand) []Pick {
	c := chooser{taste: taste, random: random, after: append([]Clip(nil), recent...), left: map[Region][]candidate{}}
	quality := qualities(pool)
	for _, clip := range pool {
		if taste.Hides(clip) {
			continue
		}
		score := (0.5 + quality[clip.ID]) * taste.channel(clip.Handle) * (0.85 + 0.3*random.Float64())
		c.left[clip.Region] = append(c.left[clip.Region], candidate{clip, score})
	}
	var out []Pick
	for len(out) < count {
		next, ok := c.next()
		if !ok {
			break
		}
		out = append(out, next)
		c.after = append(c.after, next.Clip)
	}
	return out
}

type candidate struct {
	Clip
	score float64
}

type chooser struct {
	taste  Taste
	random *rand.Rand
	after  []Clip
	left   map[Region][]candidate
}

func (c *chooser) next() (Pick, bool) {
	for _, region := range c.turns() {
		if len(c.left[region]) > 0 {
			return c.pick(region), true
		}
	}
	return Pick{}, false
}

// turns is the taste's regions in the order they are to be tried: the one whose
// run is not over, then the one last shown longest ago, those never shown in
// any order. Every region has its run in each cycle, long or short: to count
// what each has had would give a region just chosen several runs to catch up.
func (c *chooser) turns() []Region {
	lastAt := map[Region]int{}
	for i, clip := range c.after {
		lastAt[clip.Region] = i + 1
	}
	if region, n := c.run(); n > 0 && n < c.taste.Share(region).InARow {
		lastAt[region] = -1
	}
	turns := slices.Clone(c.taste.Regions())
	c.random.Shuffle(len(turns), func(i, j int) { turns[i], turns[j] = turns[j], turns[i] })
	slices.SortStableFunc(turns, func(a, b Region) int { return lastAt[a] - lastAt[b] })
	return turns
}

// run is the region of the last clip, and how many of it came on end.
func (c *chooser) run() (region Region, n int) {
	for _, clip := range slices.Backward(c.after) {
		if n > 0 && clip.Region != region {
			break
		}
		region, n = clip.Region, n+1
	}
	return region, n
}

func (c *chooser) pick(region Region) Pick {
	left := c.left[region]
	// Tossed once, for both ways are to choose from the same clips.
	mostViewed := c.random.Float64() < c.taste.Share(region).MostViewed
	odds := map[Way]map[string]float64{}
	for _, way := range Ways {
		odds[way] = c.odds(left, way, mostViewed)
	}
	toss := odds[Ways[c.random.IntN(len(Ways))]]
	at, picked := c.random.Float64(), -1
	// In the pool's order, so that one seed always picks the same.
	for i, x := range left {
		if toss[x.ID] == 0 {
			continue
		}
		picked = i
		if at -= toss[x.ID]; at < 0 {
			break
		}
	}
	pick := Pick{left[picked].Clip, map[Way]float64{}}
	for _, way := range Ways {
		pick.Odds[way] = odds[way][pick.ID]
	}
	c.left[region] = slices.Delete(left, picked, picked+1)
	return pick
}

// odds narrows a region's clips rule by rule, dropping any rule that would
// leave nothing, and says how likely each of what is left is to be next.
func (c *chooser) odds(left []candidate, way Way, mostViewed bool) map[string]float64 {
	if n := len(c.after); n > 0 {
		left = keep(left, func(x candidate) bool { return x.Handle != c.after[n-1].Handle })
	}
	for _, first := range []struct {
		of      func(handle string) bool
		between int
	}{
		{func(h string) bool { return c.taste.Followed[h] }, betweenFollowed},
		{func(h string) bool { return c.taste.favourite(h, way) }, betweenFavourites},
	} {
		if slices.ContainsFunc(last(c.after, first.between), func(x Clip) bool { return first.of(x.Handle) }) {
			// Had its turn: out of the draw below too, or it would win its genre's.
			left = keep(left, func(x candidate) bool { return !first.of(x.Handle) })
		} else if slices.ContainsFunc(left, func(x candidate) bool { return first.of(x.Handle) }) {
			return map[string]float64{best(keep(left, func(x candidate) bool { return first.of(x.Handle) })): 1}
		}
	}
	if late := last(c.after, sameGenreInARow); len(late) == sameGenreInARow && late[0].Genre == late[1].Genre {
		left = keep(left, func(x candidate) bool { return x.Genre != late[0].Genre })
	}
	odds := map[string]float64{}
	for _, side := range []struct {
		outside bool
		share   float64
	}{{true, 1.0 / oneOutside}, {false, 1 - 1.0/oneOutside}} {
		byGenre := map[Genre][]candidate{}
		clips := keep(left, func(x candidate) bool { return c.taste.Wants(x.Genre) != side.outside })
		if mostViewed {
			clips = keep(clips, func(x candidate) bool { return x.MostViewed })
		}
		for _, x := range clips {
			byGenre[x.Genre] = append(byGenre[x.Genre], x)
		}
		total := 0.0
		for genre := range byGenre {
			total += c.taste.genre(genre, way)
		}
		for genre, clips := range byGenre {
			odds[best(clips)] += side.share * c.taste.genre(genre, way) / total
		}
	}
	return odds
}

// keep is what of from is ok, or all of it when nothing is.
func keep(from []candidate, ok func(candidate) bool) []candidate {
	var kept []candidate
	for _, x := range from {
		if ok(x) {
			kept = append(kept, x)
		}
	}
	if len(kept) == 0 {
		return from
	}
	return kept
}

func best(of []candidate) string {
	top := of[0]
	for _, x := range of[1:] {
		if x.score > top.score {
			top = x
		}
	}
	return top.ID
}

func last(clips []Clip, n int) []Clip { return clips[max(0, len(clips)-n):] }

// qualities ranks each clip among those of its region and genre, 0 the worst
// and 1 the best, by how many of its viewers kept, passed on or liked it. By
// rank, for a rate that is high for the news is low for a song.
func qualities(pool []Clip) map[string]float64 {
	type group struct {
		region Region
		genre  Genre
	}
	rate := func(c Clip) float64 {
		// A thousand plays of doubt: four likes of ten viewers is not a hit.
		return float64(3*c.Saves+2*c.Shares+c.Likes) / float64(c.Plays+1000)
	}
	groups := map[group][]Clip{}
	for _, c := range pool {
		k := group{c.Region, c.Genre}
		groups[k] = append(groups[k], c)
	}
	out := make(map[string]float64, len(pool))
	for _, clips := range groups {
		sort.Slice(clips, func(i, j int) bool { return rate(clips[i]) < rate(clips[j]) })
		for i, c := range clips {
			out[c.ID] = (float64(i) + 0.5) / float64(len(clips))
		}
	}
	return out
}
