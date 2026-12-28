package usecase

import (
	"math"
	"time"

	"github.com/lucnguyen/local-youtube/services/recsys/internal/domain"
)

// Home was mostly channels nobody opens.
//
// Measured: channels offered and passed over for two months went on to take
// close to half of the next fortnight's cards, and about a tenth of what was
// watched in it. They were followed channels that post all day, so every upload
// was new, every upload was from a subscription, and nothing in the score ever
// learned that none of them had been wanted. ignoredPenalty reads one video at
// a time, and a channel with forty uploads a day never offers the same one
// often enough to be caught.
//
// A followed channel is still followed: it stands down, it is not removed, and
// watching a few of its videos lifts it again.
const (
	// How far back an offer or a watch still says something about the channel.
	standingWindow = 60 * 24 * time.Hour
	// Fewer offers than this are not an answer.
	standingOfferFloor = 10
	// Offers at which the answer is taken as certain.
	standingOfferCertain = 40
	// The share of its offers a channel has to have watched to be left alone.
	standingWatchedShare = 0.05
	// How much of a video counts as watched here, well past a look at it.
	standingWatchedFraction = 0.3

	// A little over what subscribing gives (2.5), so an ignored subscription
	// ranks like a channel that was never followed.
	weightChannelIgnored = 3.0
)

// How many of the places sampled for one share of the page a channel may hold.
//
// maxPerChannelPerWindow limits the page, and this limits what the page is
// drawn from. Without it one channel held 65 of the 120 places: the page limit
// then deferred nearly all of them, and the videos ranked below had never been
// in the draw to take their turn.
const (
	maxPerChannelInPool = 5
	// For a channel this viewer has watched more than once.
	maxPerFavouriteInPool = 8
	// What makes a favourite: this many videos, each watched at least half way.
	favouriteVideos   = 2
	favouriteFraction = 0.5
)

// ChannelStanding is what a viewer has answered about each channel, read from
// what they were offered and what they watched. Recomputed per request.
type ChannelStanding struct {
	// Videos of the channel put in front of the viewer within standingWindow.
	offered map[string]int
	// Videos of it really watched within standingWindow, offered or not.
	watched map[string]int
	// Videos of it watched half way or more, ever.
	enjoyed map[string]int
}

func buildChannelStanding(
	channelOf map[string]string, profile domain.UserProfile, now time.Time,
) ChannelStanding {
	out := ChannelStanding{
		offered: map[string]int{},
		watched: map[string]int{},
		enjoyed: map[string]int{},
	}
	since := now.Add(-standingWindow)
	for videoID, shownAt := range profile.ShownAt {
		if channelID, ok := channelOf[videoID]; ok && shownAt.After(since) {
			out.offered[channelID]++
		}
	}
	for videoID, fraction := range profile.WatchedFraction {
		channelID, ok := channelOf[videoID]
		if !ok {
			continue
		}
		if fraction >= standingWatchedFraction && profile.WatchedAt[videoID].After(since) {
			out.watched[channelID]++
		}
		if fraction >= favouriteFraction {
			out.enjoyed[channelID]++
		}
	}
	return out
}

// IgnoredFor is how sure it is that this viewer passes over the channel, 0..1.
func (s ChannelStanding) IgnoredFor(channelID string) float64 {
	offered := s.offered[channelID]
	if offered < standingOfferFloor {
		return 0
	}
	certainty := math.Min(1, float64(offered)/standingOfferCertain)
	share := float64(s.watched[channelID]) / float64(offered)
	return certainty * math.Max(0, 1-share/standingWatchedShare)
}

// PoolLimitFor is how many sampled places of one share the channel may hold.
func (s ChannelStanding) PoolLimitFor(channelID string) int {
	if s.enjoyed[channelID] >= favouriteVideos {
		return maxPerFavouriteInPool
	}
	return maxPerChannelInPool
}

// limitChannelsInPool moves a channel's videos past its limit behind the first
// `pool` of their share, so other channels are in the draw. It reorders and
// never drops, and a share too small to fill its pool takes them back.
//
// What the viewer is part way through is left alone: finishing a series is not
// one channel crowding the page.
func limitChannelsInPool(
	ranked []domain.RankedVideo,
	channelOf map[string]string,
	slots map[string]feedSlot,
	limitFor func(channelID string) int,
	pool int,
) []domain.RankedVideo {
	type place struct {
		slot    feedSlot
		channel string
	}
	inPool := map[feedSlot]int{}
	held := map[place]int{}
	out := make([]domain.RankedVideo, 0, len(ranked))
	var behind []domain.RankedVideo

	for _, video := range ranked {
		slot := slots[video.VideoID]
		if slot == slotContinueWatching || slot == slotOther {
			out = append(out, video)
			continue
		}
		at := place{slot, channelOf[video.VideoID]}
		if inPool[slot] >= pool || held[at] >= limitFor(at.channel) {
			behind = append(behind, video)
			continue
		}
		inPool[slot]++
		held[at]++
		out = append(out, video)
	}
	return append(out, behind...)
}
