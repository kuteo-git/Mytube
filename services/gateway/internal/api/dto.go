// Package api is the browser-facing edge of the system.
//
// It is the only place that speaks REST/JSON. Everything behind it speaks
// ConnectRPC, and the browser never learns that more than one service exists —
// which is also what keeps CORS and TLS to a single origin, the thing that
// makes a self-signed certificate workable on a TV.
package api

import (
	"time"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
)

// The wire shape below is hand-written rather than protojson-encoded on
// purpose: the client should not have to care about protobuf naming quirks
// (`MEDIA_STATE_READY`, string-encoded int64) just to render a card.

type channelDTO struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Handle          string `json:"handle"`
	AvatarPath      string `json:"avatarPath"`
	BannerPath      string `json:"bannerPath"`
	SubscriberCount int64  `json:"subscriberCount"`
	Verified        bool   `json:"verified"`
	Subscribed      bool   `json:"subscribed"`
}

type watchedChannelDTO struct {
	channelDTO
	VideosWatched int32 `json:"videosWatched"`
	HasNew        bool  `json:"hasNew"`
}

type userStateDTO struct {
	WatchProgress        float32 `json:"watchProgress"`
	WatchPositionSeconds int32   `json:"watchPositionSeconds"`
	Reaction             string  `json:"reaction"`
	InWatchLater         bool    `json:"inWatchLater"`
	// Empty, and left out, for a row never watched (saved for later only).
	LastWatchedAt string `json:"lastWatchedAt,omitempty"`
}

type videoDTO struct {
	ID              string        `json:"id"`
	Title           string        `json:"title"`
	Channel         channelDTO    `json:"channel"`
	DurationSeconds int32         `json:"durationSeconds"`
	ViewCount       int64         `json:"viewCount"`
	PublishedAt     string        `json:"publishedAt"`
	AddedAt         string        `json:"addedAt"`
	ThumbnailPath   string        `json:"thumbnailPath"`
	Description     string        `json:"description"`
	Hashtags        []string      `json:"hashtags"`
	Topics          []string      `json:"topics"`
	MediaState      string        `json:"mediaState"`
	MediaPath       string        `json:"mediaPath"`
	SizeBytes       int64         `json:"sizeBytes"`
	Pinned          bool          `json:"pinned"`
	SourceURL       string        `json:"sourceUrl"`
	LikeCount       int64         `json:"likeCount"`
	Subtitles       []subtitleDTO `json:"subtitles"`
	UserState       *userStateDTO `json:"userState,omitempty"`
	// Why the recommendation service surfaced this video. Empty outside feeds.
	Reason string `json:"reason,omitempty"`
	// On air right now, as catalog decided it. Sent for every video, not only
	// under the Live chip: a broadcast reaches Home through the ordinary
	// recommendation too, and the card there has to know not to print "0:00"
	// where a duration would go.
	IsLiveNow bool `json:"isLiveNow"`
	// yt-dlp's own word. Empty where nobody has asked — which is most of the
	// library, since the live scan visits subscribed channels only.
	LiveStatus string `json:"liveStatus,omitempty"`
	// Whether the catalogue holds this. False only for a suggestion read off
	// YouTube (up_next.go), which a client writes in before opening it.
	InLibrary bool `json:"inLibrary"`
	// movie or episode for a film from the household's Plex; absent for
	// everything from YouTube.
	Kind string `json:"kind,omitempty"`
	// An episode's place in its show.
	Season  int `json:"season,omitempty"`
	Episode int `json:"episode,omitempty"`
}

type subtitleDTO struct {
	Language string `json:"language"`
	Label    string `json:"label"`
	// Served under /media, like the video itself.
	URL       string `json:"url"`
	Generated bool   `json:"generated"`
}

type commentDTO struct {
	ID          string       `json:"id"`
	AuthorLabel string       `json:"authorHandle"`
	AvatarPath  string       `json:"avatarPath"`
	Text        string       `json:"text"`
	PublishedAt string       `json:"publishedAt"`
	LikeCount   int64        `json:"likeCount"`
	PinnedBy    string       `json:"pinnedBy,omitempty"`
	Replies     []commentDTO `json:"replies"`
}

type feedResponse struct {
	Videos        []videoDTO `json:"videos"`
	NextPageToken string     `json:"nextPageToken,omitempty"`
}

type commentsResponse struct {
	Comments []commentDTO `json:"comments"`
	// TotalCount is every comment held, replies too. While Complete is
	// false YouTube has more, read as they are scrolled to, so it is not the
	// video's count.
	TotalCount    int32  `json:"totalCount"`
	NextPageToken string `json:"nextPageToken,omitempty"`
	Complete      bool   `json:"complete"`
	// Unavailable: YouTube refused the rest for now, so the list stops here
	// without being over; asking again later may read on.
	Unavailable bool `json:"unavailable,omitempty"`
}

type fetchCommentsResponse struct {
	Imported int32 `json:"imported"`
	Skipped  bool  `json:"skipped,omitempty"`
	// Set when YouTube would not hand the comments over this time. Not an error
	// and not a permanent state: see handleFetchComments.
	Unavailable bool `json:"unavailable,omitempty"`
}

type suggestionDTO struct {
	Text string `json:"text"`
	// TITLE, TOPIC or CHANNEL.
	Kind       string `json:"kind"`
	VideoCount int32  `json:"videoCount"`
}

type topicDTO struct {
	Name       string `json:"name"`
	VideoCount int32  `json:"videoCount"`
}

type storageResponse struct {
	UsedBytes          int64      `json:"usedBytes"`
	ClipsBytes         int64      `json:"clipsBytes"`
	BudgetBytes        int64      `json:"budgetBytes"`
	DiskFreeBytes      int64      `json:"diskFreeBytes"`
	VideoCount         int32      `json:"videoCount"`
	EvictedCount       int32      `json:"evictedCount"`
	KeptCount          int32      `json:"keptCount"`
	EvictionCandidates []videoDTO `json:"evictionCandidates"`
}

// trimEnumPrefix turns MEDIA_STATE_READY into READY so the client can switch on
// a plain word.
func trimEnumPrefix(value, prefix string) string {
	if len(value) > len(prefix) && value[:len(prefix)] == prefix {
		return value[len(prefix):]
	}
	return value
}

func toChannelDTO(c *catalogv1.Channel) channelDTO {
	if c == nil {
		return channelDTO{}
	}
	return channelDTO{
		ID:              c.GetId(),
		Name:            c.GetName(),
		Handle:          c.GetHandle(),
		AvatarPath:      c.GetAvatarPath(),
		BannerPath:      c.GetBannerPath(),
		SubscriberCount: c.GetSubscriberCount(),
		Verified:        c.GetVerified(),
		Subscribed:      c.GetSubscribed(),
	}
}

func toVideoDTO(v *catalogv1.Video) videoDTO {
	if v == nil {
		return videoDTO{}
	}
	dto := videoDTO{
		ID:              v.GetId(),
		Title:           v.GetTitle(),
		Channel:         toChannelDTO(v.GetChannel()),
		DurationSeconds: v.GetDurationSeconds(),
		ViewCount:       v.GetViewCount(),
		AddedAt:         v.GetAddedAt().AsTime().UTC().Format("2006-01-02T15:04:05Z"),
		ThumbnailPath:   v.GetThumbnailPath(),
		Description:     v.GetDescription(),
		Hashtags:        orEmpty(v.GetHashtags()),
		Topics:          orEmpty(v.GetTopics()),
		MediaState:      trimEnumPrefix(v.GetMediaState().String(), "MEDIA_STATE_"),
		MediaPath:       v.GetMediaPath(),
		SizeBytes:       v.GetSizeBytes(),
		Pinned:          v.GetPinned(),
		SourceURL:       v.GetSourceUrl(),
		LikeCount:       v.GetLikeCount(),
		IsLiveNow:       v.GetIsLiveNow(),
		LiveStatus:      v.GetLiveStatus(),
		InLibrary:       true,
		Kind:            filmKindName[v.GetKind()],
	}

	dto.Subtitles = []subtitleDTO{}
	for _, t := range v.GetSubtitles() {
		dto.Subtitles = append(dto.Subtitles, subtitleDTO{
			Language:  t.GetLanguage(),
			Label:     t.GetLabel(),
			URL:       "/media/" + t.GetPath(),
			Generated: t.GetGenerated(),
		})
	}

	// An unknown upload date is sent as an empty string; the client omits the
	// "x ago" line rather than printing a made-up one.
	if ts := v.GetPublishedAt(); ts != nil {
		dto.PublishedAt = ts.AsTime().UTC().Format("2006-01-02T15:04:05Z")
	}

	if us := v.GetUserState(); us != nil {
		dto.UserState = &userStateDTO{
			WatchProgress:        us.GetWatchProgress(),
			WatchPositionSeconds: us.GetWatchPositionSeconds(),
			Reaction:             trimEnumPrefix(us.GetReaction().String(), "REACTION_"),
			InWatchLater:         us.GetInWatchLater(),
		}
		if at := us.GetLastWatchedAt(); at != nil && at.GetSeconds() > 0 {
			dto.UserState.LastWatchedAt = at.AsTime().UTC().Format("2006-01-02T15:04:05Z")
		}
	}
	return dto
}

func toCommentDTO(c *catalogv1.Comment) commentDTO {
	dto := commentDTO{
		ID:          c.GetId(),
		AuthorLabel: c.GetAuthor().GetHandle(),
		AvatarPath:  c.GetAuthor().GetAvatarPath(),
		Text:        c.GetText(),
		PublishedAt: c.GetPublishedAt().AsTime().UTC().Format("2006-01-02T15:04:05Z"),
		LikeCount:   c.GetLikeCount(),
		PinnedBy:    c.GetPinnedBy(),
		Replies:     []commentDTO{},
	}
	for _, reply := range c.GetReplies() {
		dto.Replies = append(dto.Replies, toCommentDTO(reply))
	}
	return dto
}

// orEmpty keeps JSON arrays as [] rather than null, so the client never has to
// guard against a missing list.
func orEmpty(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

type playlistDTO struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	ItemCount   int32    `json:"itemCount"`
	SourceURL   string   `json:"sourceUrl,omitempty"`
	UpdatedAt   string   `json:"updatedAt"`
	ItemsSynced bool     `json:"itemsSynced"`
	Unavailable bool     `json:"unavailable"`
	Thumbnails  []string `json:"thumbnails"`
	// Whether the video ?videoId= named is already in this list. Absent from
	// the question, absent from the answer — so every existing caller of
	// GET /api/playlists is unaffected by it.
	ContainsVideo bool `json:"containsVideo"`
}

type playlistsResponse struct {
	Playlists []playlistDTO `json:"playlists"`
}

type playlistPageResponse struct {
	Playlist      playlistDTO `json:"playlist"`
	Videos        []videoDTO  `json:"videos"`
	NextPageToken string      `json:"nextPageToken,omitempty"`
}

func toPlaylistDTO(p *catalogv1.Playlist) playlistDTO {
	thumbnails := p.GetThumbnailPaths()
	if thumbnails == nil {
		thumbnails = []string{}
	}
	return playlistDTO{
		ID:          p.GetId(),
		Title:       p.GetTitle(),
		Description: p.GetDescription(),
		ItemCount:   p.GetItemCount(),
		SourceURL:   p.GetSourceUrl(),
		UpdatedAt:   p.GetUpdatedAt().AsTime().Format(time.RFC3339),
		ItemsSynced: p.GetItemsSynced(),
		Unavailable: p.GetUnavailable(),
		Thumbnails:  thumbnails,

		ContainsVideo: p.GetContainsVideo(),
	}
}
