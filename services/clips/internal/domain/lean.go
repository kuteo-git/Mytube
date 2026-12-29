package domain

import (
	"math"
	"slices"
	"strings"
	"time"
)

// Lean is the way a profile leans before its clips say anything: how many of
// the last videos it watched on Mytube are from each region and of each genre.
type Lean struct {
	Regions map[Region]int `json:"regions"`
	Genres  map[Genre]int  `json:"genres"`
	ReadAt  time.Time      `json:"-"`
}

// Video is one a profile watched on Mytube: the language spoken in it, as
// "en", and its topics.
type Video struct {
	Language string
	Topics   []string
}

// YouTube says where few videos are from; what is spoken says it as well for
// the regions there are.
var ofLanguage = map[string]Region{"vi": VN, "en": US, "ko": KR, "ja": JP}

const (
	// The pull of the genre watched most on Mytube, of which no clip was seen.
	mostLean = 1.5
	// Fewer videos than this of it pull less.
	leanDoubt = 10
)

func LeanOf(videos []Video) Lean {
	l := Lean{Regions: map[Region]int{}, Genres: map[Genre]int{}}
	for _, v := range videos {
		if region, ok := ofLanguage[v.Language]; ok {
			l.Regions[region]++
		}
		counted := map[Genre]bool{}
		for _, topic := range v.Topics {
			if g, ok := ofTopic[strings.ToLower(topic)]; ok && !counted[g] {
				counted[g] = true
				l.Genres[g]++
			}
		}
	}
	return l
}

// genre is the logarithm of the pull towards a genre.
func (l Lean) genre(g Genre) float64 {
	most := leanDoubt
	for _, n := range l.Genres {
		most = max(most, n)
	}
	return math.Log(mostLean) * float64(l.Genres[g]) / float64(most)
}

// mostGuessed keeps a guess a choice: with every genre in it, it says nothing.
const mostGuessed = 5

// Guess is the genres a profile probably likes, the most watched first. Nil
// when what it watched says nothing.
func (l Lean) Guess() []Genre {
	var out []Genre
	for _, g := range Genres {
		if l.Genres[g] > 0 {
			out = append(out, g)
		}
	}
	slices.SortStableFunc(out, func(a, b Genre) int { return l.Genres[b] - l.Genres[a] })
	return out[:min(len(out), mostGuessed)]
}
