package domain

import "math"

// Watched is one clip a profile has seen, and what it made of it.
type Watched struct {
	Genre     Genre
	Handle    string
	WatchedS  float64
	DurationS float64
	Reaction  Reaction
	Saved     bool
}

// feeling is what a watch says: a like is worth three clips seen out.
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
	if w.DurationS > 0 {
		switch seen := w.WatchedS / w.DurationS; {
		case seen >= 0.9:
			sum++
		case w.WatchedS < 3 && seen < 0.3:
			sum--
		}
	}
	return sum
}

// Taste is how much a profile wants each genre and channel, 1 being neither
// more nor less than any other.
type Taste struct {
	Chosen   map[Genre]bool
	Followed map[string]bool
	disliked map[string]bool
	genres   map[Genre]float64
	channels map[string]float64
}

// The watches it takes before a genre or a channel is believed half way: one
// skipped clip says little of its genre, and more of its channel.
const (
	genreDoubt   = 12
	channelDoubt = 2
)

// NewTaste is of the genres chosen, the channels followed, those a clip of
// which was disliked, and what was watched.
func NewTaste(chosen []Genre, followed, disliked []string, seen []Watched) Taste {
	t := Taste{Chosen: map[Genre]bool{}, Followed: map[string]bool{}, disliked: map[string]bool{}}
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

// Hides is whether a channel is never shown: one clip of it was disliked, and
// it is not followed.
func (t Taste) Hides(handle string) bool { return t.disliked[handle] && !t.Followed[handle] }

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
