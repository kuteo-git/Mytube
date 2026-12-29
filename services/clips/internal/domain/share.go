package domain

import "math"

// Share is a region's part of a profile's clips.
type Share struct {
	Of float64
	// How many of its clips are to be among its most viewed: a region held
	// less than the others is pulled back by the best it has.
	MostViewed float64
	// How many of its clips come on end, before the next region has its turn.
	InARow int
}

const (
	leastShare = 0.1
	// The watches before a region is believed half way, and how much more
	// often it comes for holding longer.
	regionDoubt = 20
	regionPull  = 3
	// Videos on Mytube count as so many clips at most, so that the clips
	// watched have the last word.
	mostLeant = 100
	// One long clip left playing says no more than a minute.
	longestHold = 60
	// The clips in which every region has its run: as many as leave the least
	// share one long enough not to be a flicker.
	cycle = 40
	// Two shares this near are one: they come of divisions.
	hair = 1e-9
)

// shares is of the regions chosen, by how long the clips of each hold beside
// those of the others, starting from what is watched on Mytube.
func shares(regions []Region, seen []Watched, lean Lean) map[Region]Share {
	leant := 0
	for _, r := range regions {
		leant += lean.Regions[r]
	}
	held := tallyOf(seen, func(w Watched) (Region, bool) {
		for _, r := range regions {
			if w.Region == r {
				return r, true
			}
		}
		return "", false
	}, longestHold)

	even := 1 / float64(len(regions))
	fromLean := float64(min(leant, mostLeant))
	raw := map[Region]float64{}
	for _, r := range regions {
		start := even
		if leant > 0 {
			start = (fromLean*float64(lean.Regions[r])/float64(leant) + float64(held.all)*even) / (fromLean + float64(held.all))
		}
		raw[r] = start * math.Exp(regionPull*held.sum[r]/(held.n[r]+regionDoubt))
	}

	out := parts(regions, raw)
	for r, s := range out {
		switch {
		case s.Of < leastShare+hair:
			s.MostViewed = 1
		case s.Of < even-hair:
			s.MostViewed = 0.5
		}
		s.InARow = int(math.Round(s.Of * cycle))
		out[r] = s
	}
	return out
}

// parts has them add up to one, none under the least.
func parts(regions []Region, raw map[Region]float64) map[Region]Share {
	out := map[Region]Share{}
	// Raising one to the least can bring another under it.
	for {
		total, free := 0.0, 1.0
		for _, r := range regions {
			if _, least := out[r]; least {
				free -= leastShare
			} else {
				total += raw[r]
			}
		}
		raised := false
		for _, r := range regions {
			if _, least := out[r]; !least && raw[r]/total*free < leastShare {
				out[r], raised = Share{Of: leastShare}, true
			}
		}
		if raised {
			continue
		}
		for _, r := range regions {
			if _, least := out[r]; !least {
				out[r] = Share{Of: raw[r] / total * free}
			}
		}
		return out
	}
}
