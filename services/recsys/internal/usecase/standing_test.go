package usecase

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/lucnguyen/local-youtube/services/recsys/internal/domain"
)

func ptrBool(v bool) *bool { return &v }

// channelLibrary holds n videos of each channel, a month old so that none of
// them is a new upload.
func channelLibrary(now time.Time, perChannel map[string]int) []domain.VideoFeatures {
	var out []domain.VideoFeatures
	for channel, n := range perChannel {
		for i := 0; i < n; i++ {
			out = append(out, domain.VideoFeatures{
				VideoID:         fmt.Sprintf("%s-%03d", channel, i),
				ChannelID:       channel,
				PublishedAt:     now.Add(-30 * 24 * time.Hour),
				AddedAt:         now.Add(-30 * 24 * time.Hour),
				DurationSeconds: 600,
			})
		}
	}
	return out
}

// offer marks the channel's first n videos as shown a week ago, and the first
// `watched` of those as watched to the middle.
func offer(p *domain.UserProfile, channel string, n, watched int, now time.Time) {
	if p.ShownAt == nil {
		p.ShownAt = map[string]time.Time{}
		p.WatchedAt = map[string]time.Time{}
		p.ImpressionCounts = map[string]int{}
	}
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("%s-%03d", channel, i)
		p.ShownAt[id] = now.Add(-7 * 24 * time.Hour)
		p.ImpressionCounts[id] = 1
		if i < watched {
			p.WatchedFraction[id] = 0.5
			p.WatchedAt[id] = now.Add(-6 * 24 * time.Hour)
		}
	}
}

func TestAChannelOfferedOftenAndNeverWatchedStandsDown(t *testing.T) {
	now := time.Now()
	library := channelLibrary(now, map[string]int{"ignored": 100, "watched": 100, "new": 100})
	profile := emptyProfile()
	offer(&profile, "ignored", 40, 0, now)
	offer(&profile, "watched", 40, 4, now)

	standing := buildChannelStanding(channelsOf(library), profile, now)

	if got := standing.IgnoredFor("ignored"); got != 1 {
		t.Errorf("40 offers and no watch = %v, want 1", got)
	}
	if got := standing.IgnoredFor("watched"); got != 0 {
		t.Errorf("one offer in ten watched = %v, want 0", got)
	}
	if got := standing.IgnoredFor("new"); got != 0 {
		t.Errorf("a channel never offered = %v, want 0", got)
	}
}

// Nine offers are not an answer yet, and twenty are half as sure as forty.
func TestIgnoringAChannelTakesEvidence(t *testing.T) {
	now := time.Now()
	library := channelLibrary(now, map[string]int{"nine": 50, "twenty": 50, "once": 50})
	profile := emptyProfile()
	offer(&profile, "nine", 9, 0, now)
	offer(&profile, "twenty", 20, 0, now)
	offer(&profile, "once", 40, 1, now)

	standing := buildChannelStanding(channelsOf(library), profile, now)

	if got := standing.IgnoredFor("nine"); got != 0 {
		t.Errorf("nine offers = %v, want 0", got)
	}
	if got := standing.IgnoredFor("twenty"); math.Abs(got-0.5) > 1e-9 {
		t.Errorf("twenty offers = %v, want 0.5", got)
	}
	// One of forty is 2.5%, half of the share that clears a channel.
	if got := standing.IgnoredFor("once"); math.Abs(got-0.5) > 1e-9 {
		t.Errorf("one watched of forty = %v, want 0.5", got)
	}
}

func TestOffersOlderThanTwoMonthsAreForgotten(t *testing.T) {
	now := time.Now()
	library := channelLibrary(now, map[string]int{"c": 50})
	profile := emptyProfile()
	offer(&profile, "c", 40, 0, now.Add(-70*24*time.Hour))

	if got := buildChannelStanding(channelsOf(library), profile, now).IgnoredFor("c"); got != 0 {
		t.Errorf("offers of ten weeks ago = %v, want 0", got)
	}
}

func TestAnIgnoredChannelScoresLowerAndSaysWhy(t *testing.T) {
	now := time.Now()
	library := channelLibrary(now, map[string]int{"ignored": 60, "other": 60})
	profile := emptyProfile()
	profile.Subscribed = map[string]bool{"ignored": true, "other": true}
	offer(&profile, "ignored", 40, 0, now)

	score := func(tuning Tuning, id string) ScoreBreakdown {
		ranker := NewRanker(stubStore{profile: profile}, stubFeatures{features: library})
		out, err := ranker.ExplainFeed(context.Background(), "u", "", DefaultFeedMix, nil, tuning)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range out {
			if b.VideoID == id {
				return b
			}
		}
		t.Fatalf("%s is missing", id)
		return ScoreBreakdown{}
	}

	// 050 of each was never offered, so only the channel can tell them apart.
	ignored, other := score(Tuning{}, "ignored-050"), score(Tuning{}, "other-050")
	if diff := other.Score - ignored.Score; math.Abs(diff-weightChannelIgnored) > 1e-9 {
		t.Errorf("the ignored channel trails by %v, want %v", diff, weightChannelIgnored)
	}
	if got := ignored.Components()["ignored_channel"]; got != -weightChannelIgnored {
		t.Errorf("the working says %v, want %v", got, -weightChannelIgnored)
	}

	off := Tuning{ChannelBalance: ptrBool(false)}
	if a, b := score(off, "ignored-050").Score, score(off, "other-050").Score; math.Abs(a-b) > 1e-9 {
		t.Errorf("switched off, the channels still differ: %v and %v", a, b)
	}
}

// The measured case: one channel posting all day held 65 of the 120 places
// that are sampled, and nothing below them could ever reach the page.
func TestOneChannelCannotFillThePool(t *testing.T) {
	now := time.Now()
	channels := map[string]int{"loud": 400}
	for i := 0; i < 60; i++ {
		channels[fmt.Sprintf("quiet%02d", i)] = 3
	}
	library := channelLibrary(now, channels)
	profile := emptyProfile()
	profile.Subscribed = map[string]bool{}
	for c := range channels {
		profile.Subscribed[c] = true
	}
	// Liked, so that every one of its videos outscores every other channel's.
	profile.WatchedFraction["loud-000"] = 0.9
	profile.WatchedAt = map[string]time.Time{"loud-000": now.Add(-40 * 24 * time.Hour)}

	loudIn := func(tuning Tuning) (count, served int) {
		ranker := NewRanker(stubStore{profile: profile}, stubFeatures{features: library})
		page, err := ranker.GetFeedPage(context.Background(), "u", "", "", 100, 0,
			FeedMix{Subscribed: 100}, nil, tuning)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, v := range page.Videos {
			seen[v.VideoID] = true
			if len(v.VideoID) > 4 && v.VideoID[:4] == "loud" {
				count++
			}
		}
		return count, len(seen) + page.Remaining
	}

	got, served := loudIn(Tuning{})
	if got > maxPerChannelInPool {
		t.Errorf("the loud channel took %d of the first 100, want at most %d", got, maxPerChannelInPool)
	}
	// 580 videos, less the one already watched.
	if served != 579 {
		t.Errorf("%d videos are reachable, want all 579: the limit reorders, it never drops", served)
	}
	if off, _ := loudIn(Tuning{ChannelBalance: ptrBool(false)}); off <= maxPerChannelInPool {
		t.Errorf("switched off, the loud channel has %d: this library does not show the fault", off)
	}
}

func TestAFavouriteChannelIsAllowedMore(t *testing.T) {
	now := time.Now()
	library := channelLibrary(now, map[string]int{"favourite": 10, "tried": 10})
	profile := emptyProfile()
	profile.WatchedFraction = map[string]float32{
		"favourite-000": 0.5, "favourite-001": 1, "tried-000": 1, "tried-001": 0.4,
	}

	standing := buildChannelStanding(channelsOf(library), profile, now)

	if got := standing.PoolLimitFor("favourite"); got != maxPerFavouriteInPool {
		t.Errorf("two videos watched to the middle = %d, want %d", got, maxPerFavouriteInPool)
	}
	if got := standing.PoolLimitFor("tried"); got != maxPerChannelInPool {
		t.Errorf("one video watched to the middle = %d, want %d", got, maxPerChannelInPool)
	}
}

func TestThePoolLimitLeavesUnfinishedVideosAlone(t *testing.T) {
	ranked := make([]domain.RankedVideo, 0, 20)
	slots := map[string]feedSlot{}
	channelOf := map[string]string{}
	for i := 0; i < 20; i++ {
		id := fmt.Sprintf("v%02d", i)
		ranked = append(ranked, domain.RankedVideo{VideoID: id, Score: float64(20 - i)})
		slots[id] = slotContinueWatching
		channelOf[id] = "series"
	}

	got := limitChannelsInPool(ranked, channelOf, slots, func(string) int { return 5 }, 120)

	for i := range ranked {
		if got[i].VideoID != ranked[i].VideoID {
			t.Fatalf("position %d moved from %s to %s", i, ranked[i].VideoID, got[i].VideoID)
		}
	}
}

// The watch page asks for its Popular row without a token. With the ordering
// known by viewer and topic alone, whichever mix was asked for first was served
// to both.
func TestAnotherMixIsAnotherOrdering(t *testing.T) {
	now := time.Now()
	library := channelLibrary(now, map[string]int{"followed": 60, "stranger": 60})
	profile := emptyProfile()
	profile.Subscribed = map[string]bool{"followed": true}
	ranker := NewRanker(stubStore{profile: profile}, stubFeatures{features: library})

	strangers := func(mix FeedMix) int {
		page, err := ranker.GetFeedPage(context.Background(), "u", "", "", 24, 0, mix, nil, Tuning{})
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, v := range page.Videos {
			if v.VideoID[:8] == "stranger" {
				n++
			}
		}
		return n
	}

	if strangers(FeedMix{Subscribed: 50, Discovery: 50}) == 0 {
		t.Fatal("half of the mix is for the unfamiliar, and none was served")
	}
	if got := strangers(FeedMix{Subscribed: 100}); got != 0 {
		t.Errorf("%d unfamiliar videos in a mix that has none: another mix's ordering was served", got)
	}
}
