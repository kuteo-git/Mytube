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

// Choose picks up to count of pool to be shown after recent (oldest first):
// the taste's regions turn about, mostly the genres it chose, drawn as often as
// it likes them, and of each genre the best. The same channel never comes twice
// in a row, nor one genre three times, while there is anything else.
func Choose(pool []Clip, taste Taste, recent []Clip, count int, random *rand.Rand) []Clip {
	c := chooser{taste: taste, random: random, after: append([]Clip(nil), recent...), left: map[Region][]candidate{}}
	quality := qualities(pool)
	for _, clip := range pool {
		if taste.Hides(clip) {
			continue
		}
		score := (0.5 + quality[clip.ID]) * taste.channel(clip.Handle) * (0.85 + 0.3*random.Float64())
		c.left[clip.Region] = append(c.left[clip.Region], candidate{clip, score})
	}
	var out []Clip
	for len(out) < count {
		next, ok := c.next()
		if !ok {
			break
		}
		out = append(out, next)
		c.after = append(c.after, next)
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

func (c *chooser) next() (Clip, bool) {
	for _, region := range c.turns() {
		if len(c.left[region]) > 0 {
			return c.take(region, c.from(region)), true
		}
	}
	return Clip{}, false
}

// turns is the taste's regions, the one last shown longest ago first and those
// never shown in any order. A count of what each has had would be as even, but
// give a region just chosen several clips in a row to catch up.
func (c *chooser) turns() []Region {
	lastAt := map[Region]int{}
	for i, clip := range c.after {
		lastAt[clip.Region] = i + 1
	}
	turns := slices.Clone(c.taste.Regions())
	c.random.Shuffle(len(turns), func(i, j int) { turns[i], turns[j] = turns[j], turns[i] })
	slices.SortStableFunc(turns, func(a, b Region) int { return lastAt[a] - lastAt[b] })
	return turns
}

// from narrows the region's clips rule by rule, dropping any rule that would
// leave nothing, and gives the best of what is left.
func (c *chooser) from(region Region) string {
	left := c.left[region]
	keep := func(ok func(candidate) bool) {
		var kept []candidate
		for _, x := range left {
			if ok(x) {
				kept = append(kept, x)
			}
		}
		if len(kept) > 0 {
			left = kept
		}
	}

	if n := len(c.after); n > 0 {
		keep(func(x candidate) bool { return x.Handle != c.after[n-1].Handle })
	}
	for _, first := range []struct {
		of      func(handle string) bool
		between int
	}{
		{func(h string) bool { return c.taste.Followed[h] }, betweenFollowed},
		{c.taste.favourite, betweenFavourites},
	} {
		if slices.ContainsFunc(last(c.after, first.between), func(x Clip) bool { return first.of(x.Handle) }) {
			// Had its turn: out of the draw below too, or it would win its genre's.
			keep(func(x candidate) bool { return !first.of(x.Handle) })
		} else if slices.ContainsFunc(left, func(x candidate) bool { return first.of(x.Handle) }) {
			keep(func(x candidate) bool { return first.of(x.Handle) })
			return best(left)
		}
	}
	if late := last(c.after, sameGenreInARow); len(late) == sameGenreInARow && late[0].Genre == late[1].Genre {
		keep(func(x candidate) bool { return x.Genre != late[0].Genre })
	}
	outside := c.random.IntN(oneOutside) == 0
	keep(func(x candidate) bool { return c.taste.Wants(x.Genre) != outside })
	genre := c.draw(left)
	keep(func(x candidate) bool { return x.Genre == genre })
	return best(left)
}

// draw picks a genre among the candidates', as often as the taste wants it.
func (c *chooser) draw(from []candidate) Genre {
	there := map[Genre]bool{}
	total := 0.0
	for _, x := range from {
		if !there[x.Genre] {
			there[x.Genre] = true
			total += c.taste.genre(x.Genre)
		}
	}
	at := c.random.Float64() * total
	// In the list's order, so that one seed always draws the same.
	picked := from[0].Genre
	for _, g := range Genres {
		if !there[g] {
			continue
		}
		picked = g
		if at -= c.taste.genre(g); at < 0 {
			break
		}
	}
	return picked
}

func (c *chooser) take(region Region, id string) Clip {
	left := c.left[region]
	for i, x := range left {
		if x.ID == id {
			c.left[region] = append(left[:i:i], left[i+1:]...)
			return x.Clip
		}
	}
	return Clip{}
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
