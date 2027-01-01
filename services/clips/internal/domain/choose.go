package domain

import (
	"math/rand/v2"
	"slices"
	"sort"
	"time"
)

const (
	// Of the clips shown, those of channels followed, while there are any; and
	// of those, the news of the last days, or a hundred other channels would
	// leave it no turn.
	followedShare = 0.8
	newsShare     = 1.0 / 8
	// Of the others, those of channels liked without being followed: a like is
	// to bring that channel back.
	favouriteShare  = 0.5
	sameGenreInARow = 2
	// How long news is new.
	newsLasts = 48 * time.Hour
)

// The clips between two of one channel: as many as the channels left allow.
var between = []int{20, 10, 5, 1, 0}

// LooksBack is how many of the last clips shown the rules ask about.
var LooksBack = between[0]

// Choose picks up to count of pool to be shown after recent (oldest first): of
// each region by its share, shuffled, four in five of channels followed and the
// others of the genres chosen. Those of other genres come when nothing else is
// left.
func Choose(pool []Clip, taste Taste, recent []Clip, count int, now time.Time, random *rand.Rand) []Clip {
	quality := qualities(pool)
	var wanted, others []candidate
	for _, clip := range pool {
		if taste.Hides(clip) {
			continue
		}
		x := candidate{clip, (0.5 + quality[clip.ID]) * taste.channel(clip.Handle) * (0.85 + 0.3*random.Float64())}
		if taste.Followed[clip.Handle] || taste.Wants(clip.Genre) {
			wanted = append(wanted, x)
		} else {
			others = append(others, x)
		}
	}
	c := chooser{taste: taste, now: now, random: random, after: slices.Clone(recent)}
	var out []Clip
	for _, left := range [][]candidate{wanted, others} {
		for len(left) > 0 && len(out) < count {
			next := c.next(left)
			out, c.after = append(out, next), append(c.after, next)
			left = slices.DeleteFunc(left, func(x candidate) bool { return x.ID == next.ID })
		}
	}
	return out
}

type candidate struct {
	Clip
	score float64
}

type chooser struct {
	taste  Taste
	now    time.Time
	random *rand.Rand
	after  []Clip
}

// next is one of left, which is never empty.
func (c *chooser) next(left []candidate) Clip {
	clips := c.rested(c.inRegion(left))
	followed, others := split(clips, func(x candidate) bool { return c.taste.Followed[x.Handle] })
	if c.turn(followedShare, followed, others) {
		if news, rest := split(followed, c.fresh); c.turn(newsShare, news, rest) {
			return c.ofAChannel(news)
		}
		return c.ofAChannel(followed)
	}
	favourites, strangers := split(others, func(x candidate) bool { return c.taste.favourite(x.Handle) })
	if c.turn(favouriteShare, favourites, strangers) {
		return c.ofAChannel(favourites)
	}
	return c.ofAGenre(strangers)
}

// rested is what is left of channels not shown of late.
func (c *chooser) rested(left []candidate) []candidate {
	for _, n := range between {
		recent := map[string]bool{}
		for _, x := range last(c.after, n) {
			recent[x.Handle] = true
		}
		if rested, _ := split(left, func(x candidate) bool { return !recent[x.Handle] }); len(rested) > 0 {
			return rested
		}
	}
	return left
}

// turn is whether the first of two has it: by its share, or for being alone.
func (c *chooser) turn(share float64, first, second []candidate) bool {
	toss := c.random.Float64()
	return len(second) == 0 || len(first) > 0 && toss < share
}

// inRegion draws a region by its share. What came before has no say in it, or
// somebody would see a pattern.
func (c *chooser) inRegion(clips []candidate) []candidate {
	region := draw(c.random, clips, func(x candidate) Region { return x.Region }, func(r Region) float64 { return c.taste.Share(r).Of })
	return keep(clips, func(x candidate) bool { return x.Region == region })
}

// ofAChannel draws a channel as often as it is liked, and not the best of them
// all, or a few would have every turn.
func (c *chooser) ofAChannel(clips []candidate) Clip {
	clips = c.varied(clips)
	handle := draw(c.random, clips, func(x candidate) string { return x.Handle }, c.taste.channel)
	clips = keep(clips, func(x candidate) bool { return x.Handle == handle })
	if c.taste.Followed[handle] {
		if news, _ := split(clips, func(x candidate) bool { return x.Genre == News }); len(news) > 0 {
			return slices.MaxFunc(news, func(a, b candidate) int { return a.PublishedAt.Compare(b.PublishedAt) }).Clip
		}
	}
	return best(clips)
}

// ofAGenre draws a genre as often as it is liked, and gives its best: of
// channels not known there is nothing else to go by.
func (c *chooser) ofAGenre(clips []candidate) Clip {
	clips = c.varied(clips)
	if c.random.Float64() < c.taste.Share(clips[0].Region).MostViewed {
		clips = keep(clips, func(x candidate) bool { return x.MostViewed })
	}
	genre := draw(c.random, clips, func(x candidate) Genre { return x.Genre }, c.taste.genre)
	return best(keep(clips, func(x candidate) bool { return x.Genre == genre }))
}

// varied is without the genre the last clips were all of.
func (c *chooser) varied(clips []candidate) []candidate {
	late := last(c.after, sameGenreInARow)
	if len(late) < sameGenreInARow || late[0].Genre != late[1].Genre {
		return clips
	}
	return keep(clips, func(x candidate) bool { return x.Genre != late[0].Genre })
}

func (c *chooser) fresh(x candidate) bool { return FreshNews(x.Clip, c.now) }

// FreshNews is whether a clip is news, and new.
func FreshNews(c Clip, now time.Time) bool {
	return c.Genre == News && now.Sub(c.PublishedAt) < newsLasts
}

// draw is one of the kinds the clips are of, by weight. In the clips' order, so
// that one seed always draws the same.
func draw[K comparable](random *rand.Rand, clips []candidate, of func(candidate) K, weight func(K) float64) (drawn K) {
	met := map[K]bool{}
	total := 0.0
	for _, x := range clips {
		k := of(x)
		if met[k] {
			continue
		}
		met[k] = true
		total += weight(k)
		if len(met) == 1 || random.Float64()*total < weight(k) {
			drawn = k
		}
	}
	return drawn
}

func split(from []candidate, is func(candidate) bool) (yes, no []candidate) {
	for _, x := range from {
		if is(x) {
			yes = append(yes, x)
		} else {
			no = append(no, x)
		}
	}
	return yes, no
}

// keep is what of from is ok, or all of it when nothing is.
func keep(from []candidate, ok func(candidate) bool) []candidate {
	kept, _ := split(from, ok)
	if len(kept) == 0 {
		return from
	}
	return kept
}

func best(of []candidate) Clip {
	top := of[0]
	for _, x := range of[1:] {
		if x.score > top.score {
			top = x
		}
	}
	return top.Clip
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
