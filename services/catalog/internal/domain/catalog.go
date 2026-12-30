// Package domain holds the catalog entities and the ports the use cases need.
// It knows nothing about Postgres, Connect, or protobuf.
package domain

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound = errors.New("not found")
	ErrInvalid  = errors.New("invalid argument")
	// ErrUnavailable: a service this one depends on did not answer.
	ErrUnavailable = errors.New("unavailable")
)

type MediaState string

const (
	MediaAbsent      MediaState = "ABSENT"
	MediaDownloading MediaState = "DOWNLOADING"
	MediaReady       MediaState = "READY"
	MediaEvicted     MediaState = "EVICTED"
	MediaFailed      MediaState = "FAILED"
	// MediaUnavailable is upstream's final answer: members-only, private or
	// removed. Kept apart from MediaFailed because the next action differs —
	// there is nothing to retry, and the UI must stop offering it.
	MediaUnavailable MediaState = "UNAVAILABLE"
)

// VideoKind says what a row is. Films come from the household's Plex library
// and never reach ranking, search, the Shorts checker or the eviction sweep.
type VideoKind string

const (
	KindYouTube VideoKind = "youtube"
	KindMovie   VideoKind = "movie"
	KindEpisode VideoKind = "episode"
)

// IsFilm reports whether the row belongs to the Plex library.
func (k VideoKind) IsFilm() bool { return k == KindMovie || k == KindEpisode }

type Reaction string

const (
	ReactionNone    Reaction = ""
	ReactionLike    Reaction = "LIKE"
	ReactionDislike Reaction = "DISLIKE"
)

type Channel struct {
	ID              string
	Name            string
	Handle          string
	AvatarPath      string
	BannerPath      string
	SubscriberCount int64
	Verified        bool
	Subscribed      bool
}

// WatchedChannel is a channel one member watched in a window of days.
type WatchedChannel struct {
	Channel Channel
	// Distinct videos of the channel the member watched in the window.
	VideosWatched int32
	// The channel has a video published after the member last watched it.
	HasNew bool
}

type Video struct {
	ID              string
	Title           string
	Channel         Channel
	DurationSeconds int32
	ViewCount       int64
	PublishedAt     time.Time
	AddedAt         time.Time
	ThumbnailPath   string
	Description     string
	Hashtags        []string
	Topics          []string
	MediaState      MediaState
	MediaPath       string
	SizeBytes       int64
	Pinned          bool
	SourceURL       string
	LikeCount       int64
	Subtitles       []SubtitleTrack
	UserState       *VideoUserState
	Language        string
	// SpokenLanguage is the language spoken in the video, from YouTube's
	// automatic captions; empty while nobody has asked. See
	// 0020_spoken_language.sql for why it is not Language.
	SpokenLanguage string
	// How this video reached the library: SOURCE, RELATED or SEARCH. Empty for
	// anything ingested before the column existed, and never guessed at.
	DiscoveredVia string
	// LiveStatus is yt-dlp's own word: "is_live", "is_upcoming", "was_live",
	// "post_live", "not_live", or empty where nobody has asked.
	//
	// IsLiveNow is that word weighed against when it was said — unlike every
	// other field here, this answer expires. It is computed in SQL, in the
	// expression the index serves, so there is exactly one definition of "on
	// air now" and no reader gets to invent a second.
	//
	// A reader asking "was this ever a broadcast?" wants LiveStatus; a reader
	// deciding whether to light a red dot wants IsLiveNow.
	LiveStatus string
	IsLiveNow  bool
	// Kind is KindYouTube unless the row is a film.
	Kind VideoKind
}

// SubtitleTrack is a caption file on disk, fetched with the media.
type SubtitleTrack struct {
	Language  string
	Label     string
	Path      string
	Generated bool
}

type VideoUserState struct {
	WatchProgress        float32
	WatchPositionSeconds int32
	LastWatchedAt        time.Time
	Reaction             Reaction
	InWatchLater         bool
}

type CommentAuthor struct {
	UserID     *string // nil for imported YouTube comments
	Handle     string
	AvatarPath string
}

type Comment struct {
	ID          string
	VideoID     string
	Author      CommentAuthor
	Body        string
	PublishedAt time.Time
	LikeCount   int64
	PinnedBy    *string
	Replies     []Comment
}

// ImportComment is a YouTube comment ready to be batch-inserted into the
// catalog. Its own author is the source platform — not a local user — so the
// author is a handle rather than a user_id.
type ImportComment struct {
	ID              string
	ParentID        string
	AuthorHandle    string
	Text            string
	PublishedAtUnix int64
	LikeCount       int64
	PinnedBy        *string
}

type CommentSort string

const (
	SortTop    CommentSort = "TOP"
	SortNewest CommentSort = "NEWEST"
)

type SuggestionKind string

const (
	SuggestTitle   SuggestionKind = "TITLE"
	SuggestTopic   SuggestionKind = "TOPIC"
	SuggestChannel SuggestionKind = "CHANNEL"
)

type Suggestion struct {
	Text       string
	Kind       SuggestionKind
	VideoCount int32
}

type Topic struct {
	Name       string
	VideoCount int32
}

// VideoFeatures is the projection handed to the recommendation service. It
// carries only what ranking needs — no titles, no descriptions, no user state.
type VideoFeatures struct {
	VideoID         string
	ChannelID       string
	Topics          []string
	Hashtags        []string
	PublishedAt     time.Time
	AddedAt         time.Time
	DurationSeconds int32
	MediaState      MediaState
	Language        string
	ViewCount       int64
	// True only where YouTube has confirmed it. Unknown reads as false, so a
	// video is never withheld from the feed over a question nobody has asked.
	IsShort bool
	// How this video reached the library. Empty where it is not known.
	DiscoveredVia string
	// On air right now — confirmed live and confirmed recently. Ranking uses it
	// for one thing: a broadcast is exempt from the 365-day age filter, because
	// a 24/7 stream's publish date is the day it was switched on rather than
	// the age of anything anybody would watch. Measured: ABC News Live was
	// published 479 days ago and was dropped from Home outright.
	IsLive bool
}

// CacheUsage is what the cache takes, and what it may.
type CacheUsage struct {
	Used int64
	// The short videos' part of Used.
	Clips  int64
	Budget int64
}

type StorageUsage struct {
	UsedBytes int64
	// The short videos' part of UsedBytes.
	ClipsBytes         int64
	BudgetBytes        int64
	DiskFreeBytes      int64
	VideoCount         int32
	EvictedCount       int32
	KeptCount          int32
	EvictionCandidates []Video
}

// Playlist is one member's collection. Watch Later is deliberately not one:
// it has no name, cannot be created and cannot be deleted.
type Playlist struct {
	ID          string
	UserID      string
	Title       string
	Description string
	ItemCount   int32
	// The YouTube playlist this was imported from. Empty when made here.
	SourceURL string
	UpdatedAt time.Time
	// A few thumbnails for the card on the playlists page, in playlist order.
	ThumbnailPaths []string
	// Whether the contents have been read from upstream yet.
	ItemsSynced bool
	// Upstream lists it but will not hand it over.
	Unavailable bool
	// Whether the video ListPlaylists was asked about is already in this list.
	// Meaningless, and false, when it was asked about none.
	ContainsVideo bool
}

// StalePlaylist is what the importer needs to go and read one again: which
// playlist, whose, and where from. Carries user_id, which Playlist does not —
// the importer acts for a member rather than answering one.
type StalePlaylist struct {
	ID        string
	UserID    string
	SourceURL string
}

type Page struct {
	Size   int32
	Offset int32
}

// CachedVideo is what the sweep needs to know about a folder under MEDIA_ROOT.
type CachedVideo struct {
	ID           string
	MediaPath    string
	Pinned       bool
	Film         bool
	LastAccessed time.Time
}

// SpareClip is a short video that may be deleted.
type SpareClip struct {
	ID     string
	Bytes  int64
	UsedAt time.Time
	// Somebody has seen it, and it is not shown to them again.
	Seen bool
}

// Clips is the clips service. Its files share the cache's budget, and it alone
// knows which of them may go.
type Clips interface {
	Spare(ctx context.Context) ([]SpareClip, error)
	Evict(ctx context.Context, id string) error
}

// EvictionRepository is the slice of the repository the sweep needs. Kept
// narrow so the sweep can be tested without a database.
type EvictionRepository interface {
	// CachedVideos answers for the ids the catalog has; the rest are absent.
	CachedVideos(ctx context.Context, ids []string) (map[string]CachedVideo, error)
	MarkEvicted(ctx context.Context, videoID string) error
}

// Repository is the port the use cases depend on. The Postgres adapter is one
// implementation; tests can supply another without touching business logic.
type Repository interface {
	GetVideo(ctx context.Context, videoID, userID string) (Video, error)
	// BatchGetVideos must return videos in the order the ids were given, so a
	// ranking produced elsewhere survives hydration. Missing ids are skipped.
	BatchGetVideos(ctx context.Context, videoIDs []string, userID string) ([]Video, error)
	SearchVideos(ctx context.Context, query, userID string, page Page) ([]Video, error)
	Suggest(ctx context.Context, query string, limit int32) ([]Suggestion, error)
	ListChannelVideos(ctx context.Context, channelID, userID string, page Page) ([]Video, error)
	GetChannel(ctx context.Context, channelID, userID string) (Channel, int32, error)
	// By the name a pasted address usually carries. See the note on the query.
	GetChannelByHandle(ctx context.Context, handle, userID string) (Channel, int32, error)
	// DeleteUserData removes everything keyed to one member, or counts it when
	// dryRun is set. One method for both: see UserDataCounts.
	DeleteUserData(ctx context.Context, userID string, dryRun bool) (UserDataCounts, error)
	ListTopics(ctx context.Context, minVideoCount int32) ([]Topic, error)
	// The library in id order, limit at a time: those after the id given, from
	// the start for "".
	ListVideoFeatures(ctx context.Context, after string, limit int32) ([]VideoFeatures, error)

	UpsertChannel(ctx context.Context, c Channel) (Channel, error)
	UpsertVideo(ctx context.Context, v Video) (Video, error)
	SetMediaState(ctx context.Context, videoID string, state MediaState, mediaPath string, sizeBytes int64, subtitles []SubtitleTrack) error
	// SetShort records YouTube's answer about one video. Stored as a tri-state:
	// unset means nobody has asked, which is what the checker looks for.
	SetShort(ctx context.Context, videoID string, isShort bool) error
	// SetSpokenLanguage records the language spoken in one video.
	SetSpokenLanguage(ctx context.Context, videoID, language string) error
	// ChannelSpokenLanguages returns the commonest spoken language among each
	// channel's answered videos. A channel with none is absent.
	ChannelSpokenLanguages(ctx context.Context, channelIDs []string) (map[string]string, error)
	// ListUncheckedShorts returns videos with no answer yet, newest first.
	ListUncheckedShorts(ctx context.Context, limit int32) ([]string, error)
	// ListLive returns the broadcasts on air now from channels this user
	// follows. Unbounded on purpose: the set is a few dozen at most, and a
	// truncated "everything on air" would be a list that quietly lies.
	ListLive(ctx context.Context, userID string) ([]Video, error)
	// ListStaleLive returns the rows that still say `is_live` but whose claim is
	// older than ListLive will accept, most recent claim first. Household-wide and
	// not per member: a broadcast's liveness is a fact about the broadcast.
	ListStaleLive(ctx context.Context, limit int32) ([]string, error)
	FindBySourceURL(ctx context.Context, sourceURL, userID string) (Video, error)

	ListComments(ctx context.Context, videoID string, sort CommentSort, page Page) (CommentPage, error)
	CreateComment(ctx context.Context, c Comment, parentID *string) (Comment, error)
	// ImportComments batch-inserts YouTube comments. Idempotent: rows whose id
	// already exists are skipped (ON CONFLICT DO NOTHING). Returns the number
	// of rows actually inserted.
	ImportComments(ctx context.Context, videoID string, comments []ImportComment) (int32, error)

	RecordWatchProgress(ctx context.Context, userID, videoID string, positionSeconds int32, watchedFraction float32) error
	ForgetWatchProgress(ctx context.Context, userID string, videoIDs []string) error
	SetReaction(ctx context.Context, userID, videoID string, reaction Reaction) (int64, error)

	// ListPlaylists answers "which lists does this member have". A non-empty
	// videoID also answers "and which of them hold this video", on every row —
	// one query rather than one per playlist.
	ListPlaylists(ctx context.Context, userID, videoID string) ([]Playlist, error)
	GetPlaylist(ctx context.Context, playlistID, userID string) (Playlist, error)
	ListPlaylistVideos(ctx context.Context, playlistID, userID string, page Page) ([]Video, error)
	CreatePlaylist(ctx context.Context, p Playlist) (Playlist, error)
	// AddPlaylistItem appends a video to the end of the playlist. Appending
	// rather than inserting is what keeps an imported order intact. Adding a
	// video the list already holds is success and changes nothing.
	AddPlaylistItem(ctx context.Context, playlistID, userID, videoID string) error
	// RemovePlaylistItem takes a video out. Removing an absent one is success.
	RemovePlaylistItem(ctx context.Context, playlistID, userID, videoID string) error
	UpdatePlaylist(ctx context.Context, playlistID, userID, title, description string) (Playlist, error)
	// DeletePlaylist drops the playlist; playlist_items cascades with it.
	DeletePlaylist(ctx context.Context, playlistID, userID string) error
	// ImportPlaylistItems appends the given videos in order, skipping any the
	// playlist already holds, and records that the contents were read now.
	ImportPlaylistItems(ctx context.Context, playlistID, userID string, videoIDs []string, complete bool) (int32, error)
	ImportWatchLater(ctx context.Context, userID string, videoIDs []string, complete bool) error
	// ListStalePlaylists returns imported playlists whose contents were read
	// longest ago, never-synced first.
	ListStalePlaylists(ctx context.Context, limit int32) ([]StalePlaylist, error)
	ListUnreadPlaylists(ctx context.Context, limit int32) ([]StalePlaylist, error)
	MarkPlaylistUnavailable(ctx context.Context, playlistID, userID string) error
	// PruneImportedPlaylists drops imported playlists the member no longer has
	// upstream. An empty keep-list is refused rather than obeyed.
	PruneImportedPlaylists(ctx context.Context, userID string, keepSourceURLs []string) (int32, error)
	ListWatchLater(ctx context.Context, userID string, page Page) ([]Video, error)
	SetSubscription(ctx context.Context, userID, channelID string, subscribed bool) error
	ListSubscriptions(ctx context.Context, userID string) ([]Channel, error)
	// ListAllSubscribedChannels is every member's subscriptions, deduplicated.
	// The scanner's question: a channel is worth following because somebody
	// follows it, not because a particular member does.
	ListAllSubscribedChannels(ctx context.Context) ([]Channel, error)
	ListHistory(ctx context.Context, userID string, page Page) ([]Video, error)
	// ListMostWatchedChannels is the member's channels watched in the last
	// days, most videos first, a tie to the more recently watched.
	ListMostWatchedChannels(ctx context.Context, userID string, days, limit int32) ([]WatchedChannel, error)

	GetStorageUsage(ctx context.Context) (StorageUsage, error)
	SetPinned(ctx context.Context, userID, videoID string, pinned bool) error
	ListPinnedVideos(ctx context.Context, userID string, page Page) ([]Video, error)
}

// UserDataCounts is what one member owns in this catalog, table by table.
//
// Named per table rather than totalled, because these numbers are read out to
// somebody deciding whether to delete a profile, and "889 videos watched" stops
// a person in a way "1,354 rows" does not.
//
// What is absent from this list is the point of it: videos and channels. They
// carry no user_id — they belong to the household — and `videos.channel_id ->
// channels ON DELETE CASCADE` means removing a channel would take every video
// of it, and with them every other member's history, reactions and playlists.
type UserDataCounts struct {
	Subscriptions int64
	WatchProgress int64
	Reactions     int64
	Saved         int64
	WatchLater    int64
	Playlists     int64
	Comments      int64
}

// CommentPage is one page of a video's top-level comments, each with its
// replies.
type CommentPage struct {
	Comments []Comment
	// Total counts every comment held, replies too.
	Total int32
	// Whole: YouTube's comments were all imported at once, before they were
	// read a page at a time, so there are no more to ask for.
	Whole bool
}
