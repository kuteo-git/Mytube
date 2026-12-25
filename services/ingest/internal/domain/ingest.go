// Package domain holds the ingest entities and ports.
package domain

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound = errors.New("not found")
	ErrInvalid  = errors.New("invalid argument")
	// ErrNoProgressiveFormat is returned when upstream only offers adaptive
	// streams. A bare <video> element cannot play those, so instant playback is
	// simply unavailable for that video and the caller must wait for the copy.
	ErrNoProgressiveFormat = errors.New("no directly playable format available")
	// ErrJobNotRunning is what a heartbeat reports when the job it belongs to is
	// no longer running — cancelled, most often, by a viewer leaving the page.
	// The worker runs in its own process, so the job row is the only place the
	// two can speak, and the heartbeat is the only moment a transfer in flight
	// listens.
	ErrJobNotRunning = errors.New("job is no longer running")
)

type JobState string

const (
	JobQueued    JobState = "QUEUED"
	JobRunning   JobState = "RUNNING"
	JobSucceeded JobState = "SUCCEEDED"
	JobFailed    JobState = "FAILED"
	JobCancelled JobState = "CANCELLED"
)

type Job struct {
	ID              string
	SourceURL       string
	VideoID         string
	Title           string
	State           JobState
	PreferredHeight int32
	Progress        float32
	DownloadedBytes int64
	TotalBytes      int64
	ErrorMessage    string
	Attempts        int32
	RequestedBy     string
	CreatedAt       time.Time
	FinishedAt      *time.Time
}

// ExternalVideo is metadata resolved from upstream, before anything is stored.
type ExternalVideo struct {
	ID              string
	Title           string
	ChannelID       string
	ChannelName     string
	ChannelHandle   string
	DurationSeconds int32
	ViewCount       int64
	ThumbnailURL    string
	SourceURL       string
	PublishedAt     time.Time
	Description     string
	// Topic names a new video is filed under, taken from YouTube's own category
	// (e.g. "Science & Technology", "Gaming") — see CLAUDE.md §7 for the
	// reversal of the earlier "categories are too coarse" decision. Only
	// populated for videos the scanner has not seen before; an already-known
	// video keeps whatever topic it was first given, and is never re-fetched.
	Topics    []string
	Hashtags  []string
	InLibrary bool
	// How this video was reached: SOURCE, RELATED or SEARCH. Set by whichever
	// path found it, and empty where nobody said.
	DiscoveredVia string
	// Category is the first entry of YouTube's own category list for this
	// video. Only present when the caller did a full metadata fetch (Preview);
	// a flat playlist listing never carries it.
	Category string
	// Language is the video's primary language, as reported by yt-dlp on a full
	// metadata fetch or detected from the title when yt-dlp did not carry one.
	// Empty when neither source could determine it.
	Language string
	// IsLive marks a broadcast still in progress.
	//
	// A flat listing reports this perfectly well, contrary to what this comment
	// said for a release. Measured on ABC News, one request each: the /streams
	// tab carried live_status on 40 of 40 entries — 1 is_live, 39 was_live —
	// while the /videos tab carried it on none and listed no broadcast at all.
	// The field yt-dlp fills is `live_status`, not `is_live`, and
	// isStillBroadcasting has always read that one first; believing the old
	// comment is why nothing here ever looked.
	IsLive bool
	// LiveStatus is yt-dlp's own word, kept because "was_live" is worth having
	// and a boolean collapses it into "not live".
	//
	// One of "is_live", "is_upcoming", "was_live", "post_live", "not_live", or
	// empty where nobody asked. The player needs the difference: it is what
	// tells a broadcast from its recording without going back to YouTube.
	LiveStatus string
}

// ChannelMetadata is everything a channel page needs that a flat video listing
// does not carry. Fetched once per source per scan rather than per video.
type ChannelMetadata struct {
	ID              string
	Name            string
	Handle          string
	AvatarURL       string
	BannerURL       string
	SubscriberCount int64
	Verified        bool
}

// StreamLocation is a short-lived, directly playable upstream URL.
type StreamLocation struct {
	URL       string
	Height    int32
	MimeType  string
	ExpiresAt time.Time
}

// DownloadResult describes what landed on disk.
type DownloadResult struct {
	// Relative to the media root, e.g. "dQw4w9WgXcQ/720p.mp4".
	MediaPath string
	SizeBytes int64
	Subtitles []SubtitleTrack
}

// SubtitleTrack is a caption file written next to the media file.
type SubtitleTrack struct {
	Language  string
	Label     string
	Path      string
	Generated bool
}

// Progress is reported by the downloader while a job runs.
type Progress struct {
	Fraction        float32
	DownloadedBytes int64
	TotalBytes      int64
}

// RSSEntry is one video from a channel's RSS feed. It carries just the fields
// a flat playlist listing cannot supply: exact publish dates and view counts.
// Only the 15 most recent uploads are present — older videos need Preview.
type RSSEntry struct {
	VideoID     string
	PublishedAt time.Time
	ViewCount   int64
	// Enough to build a catalog row without any other call.
	//
	// The scan pass only ever used this to fill in dates and view counts on rows
	// a listing had already produced, so these went unread. The fast pass over
	// subscribed channels has no listing behind it — the feed is the whole of
	// what it knows — and a video with no title is not a row anybody can be shown.
	Title        string
	ChannelID    string
	ChannelName  string
	ThumbnailURL string
}

// YouTubeComment is a single comment fetched from YouTube via yt-dlp's
// --write-comments. Every comment is returned at once — yt-dlp has no
// pagination — so the gateway batches them into catalog and the frontend
// paginates from there.
type YouTubeComment struct {
	ID              string
	ParentID        string
	Author          string
	AuthorID        string
	Text            string
	PublishedAtUnix int64
	LikeCount       int64
	PinnedBy        *string
}

// Storyboard is the scrub-preview sheets for one video, as they sit on disk.
//
// Everything here is a fact about files under the media root. A client finds the
// still for a moment by dividing — `frame = floor(t / IntervalSeconds)`, then
// `sheet = frame / (Rows*Columns)` with the remainder giving the row and column
// inside it — which is the same arithmetic in Kotlin and in TypeScript. That is
// the reason this answers with numbers and paths rather than with a rendered
// image: two clients, one set of facts, and no server-side cropping per scrub.
type Storyboard struct {
	// The size of one still, in pixels.
	TileWidth  int32
	TileHeight int32
	// The grid inside each sheet.
	Rows    int32
	Columns int32
	// How much of the video one still stands for.
	//
	// Taken from a sheet's own duration rather than from the video's, because
	// the last sheet is usually only partly filled: dividing the video's length
	// by the total number of slots would stretch every still's share by however
	// much of that last sheet is blank, and the preview would drift further the
	// longer somebody scrubbed.
	IntervalSeconds float64
	// The sheets in order, as paths relative to the media root.
	Sprites []string
}

// UploadWindow is how recently a searched video must have been uploaded.
type UploadWindow int

const (
	AnyTime UploadWindow = iota
	UploadedToday
	UploadedThisWeek
	UploadedThisMonth
	UploadedThisYear
)

// Downloader is the port over the external tool. Keeping it an interface is
// what lets the use cases be exercised without touching the network.
type Downloader interface {
	Search(ctx context.Context, query string, limit int32, within UploadWindow) ([]ExternalVideo, error)
	// SearchChannel searches one channel's own videos.
	SearchChannel(ctx context.Context, channelID, query string, limit int32) ([]ExternalVideo, error)
	Preview(ctx context.Context, url string) (ExternalVideo, error)
	// Storyboard copies a video's scrub-preview sheets into the media root, or
	// answers with the ones already copied.
	//
	// ErrNotFound for a video that has none — a Short too brief for a ladder, or
	// an upload YouTube has not finished processing. That is a fact about the
	// video rather than a failure here, and the page it was asked for is whole
	// without a preview.
	Storyboard(ctx context.Context, videoURL, videoID string) (Storyboard, error)
	// offset skips entries already scanned, which is how the library is
	// deepened past the most recent few dozen uploads.
	ListPlaylist(ctx context.Context, url string, offset, limit int32) (string, []ExternalVideo, error)
	ResolveStream(ctx context.Context, videoURL string) (StreamLocation, error)
	// FetchSubtitles runs ahead of the media transfer so captions are usable
	// while the viewer is still watching the upstream stream. It never returns
	// an error: a video without captions is a working video.
	//
	// `refused` separates the two outcomes that look identical from here and
	// want opposite responses — upstream turning the request away, which is
	// worth asking about again later, from a video that simply has no captions,
	// which is finished. yt-dlp exits 0 for both and says which in its stderr.
	FetchSubtitles(ctx context.Context, videoURL, videoID string, height int32) (tracks []SubtitleTrack, refused bool)
	Download(ctx context.Context, videoURL, videoID string, height int32, onProgress func(Progress)) (DownloadResult, error)
	// ChannelInfo reads a channel's own metadata — artwork, handle, subscriber
	// count — none of which appears in a flat playlist listing.
	ChannelInfo(ctx context.Context, channelURL string) (ChannelMetadata, error)
	// ResolveLive lists the HLS playlists of a broadcast still in progress.
	// Live publishes no https file at all, so the adaptive resolve finds
	// nothing; what it does publish is HLS.
	ResolveLive(ctx context.Context, videoURL string, maxHeight int32) (LiveStream, error)
	// FetchChannelArtwork downloads the avatar and banner and returns their
	// paths under the media root. A failure to fetch either is decoration lost,
	// never an error: the returned path is simply empty.
	FetchChannelArtwork(ctx context.Context, m ChannelMetadata) (avatarPath, bannerPath string)
	// SaveThumbnail downloads a video thumbnail into the media root and
	// returns its relative path, or "" on failure.
	SaveThumbnail(ctx context.Context, url, videoID string) string
	// FetchChannelFeed reads a channel's RSS feed and returns up to 15 entries
	// with exact publish dates and view counts — neither of which a flat
	// playlist listing carries. An error is a missed opportunity, not a failed
	// scan: the feed is supplementary.
	FetchChannelFeed(ctx context.Context, channelID string) ([]RSSEntry, error)
	// FetchComments reads YouTube comments for a video via yt-dlp's
	// --write-comments: the first max top-level ones in YouTube's top order,
	// with no replies, or with max 0 every comment and reply at once.
	FetchComments(ctx context.Context, videoURL string, max int) ([]YouTubeComment, error)
}

// JobStore is the ingest-owned persistence port.
type JobStore interface {
	Enqueue(ctx context.Context, job Job) (Job, error)
	Get(ctx context.Context, jobID string) (Job, error)
	// hideDismissed drops jobs somebody has cleared off the Activity page.
	//
	// A parameter rather than a rule, because two callers read this list for
	// different reasons. The Activity page is being tidied and wants them gone;
	// the player is watching for its own download to land and must be shown
	// every job there is. Filtering for both would mean dismissing a completed
	// job could leave a player waiting for a copy that had already arrived —
	// the same fault, from a new direction, as a job falling off the end of
	// this list (CLAUDE.md §8b).
	List(ctx context.Context, activeOnly, hideDismissed bool, limit int32) ([]Job, error)
	Cancel(ctx context.Context, jobID string) error
	// Dismiss hides a finished job. Only terminal states can be dismissed:
	// hiding something still running would leave work with no way to see it.
	Dismiss(ctx context.Context, jobID string) error
	// DismissByState hides every job with a given state. Returns how many were
	// dismissed so the caller can tell whether there was anything to clear.
	DismissByState(ctx context.Context, state string) (int64, error)
	// CancelForVideo stops any queued or running transfer for a video and
	// reports how many it stopped. Zero is not an error.
	CancelForVideo(ctx context.Context, videoID string) (int, error)
	// Claim atomically takes the oldest queued job and marks it running.
	// Returns ErrNotFound when the queue is empty.
	Claim(ctx context.Context, lease time.Duration) (Job, error)
	Heartbeat(ctx context.Context, jobID string, lease time.Duration, p Progress) error
	MarkResolved(ctx context.Context, jobID, videoID, title string) error
	Finish(ctx context.Context, jobID string, state JobState, errorMessage string) error
	// ReleaseExpired returns jobs whose worker died back to the queue.
	ReleaseExpired(ctx context.Context) (int, error)
	// RequeueFailed puts one failed transfer back on the queue if any is due,
	// waiting backoff[attempts] since it failed. False means none was.
	//
	// One at a time: there is a single worker slot, so requeueing several at
	// once only produces a burst of requests to an address that has just been
	// refusing them.
	RequeueFailed(ctx context.Context, backoff []time.Duration) (Job, bool, error)

	// Caption fetches upstream refused, kept so they can be asked for again
	// after the wave has passed rather than only while a viewer is waiting.
	RecordSubtitleRefusal(ctx context.Context, r SubtitleRetry) error
	ClearSubtitleRetry(ctx context.Context, sourceURL string) error
	// ClearSubtitleRetryForVideo is the same thing reached from the other side:
	// leaving the watch page knows the video id, not the URL it was stored under.
	ClearSubtitleRetryForVideo(ctx context.Context, videoID string) error
	// DueSubtitleRetry hands back one video whose wait has elapsed, oldest
	// first. False means none was due. One at a time, for RequeueFailed's
	// reason: one address, and a burst is what upstream is already refusing.
	DueSubtitleRetry(ctx context.Context, backoff []time.Duration) (SubtitleRetry, bool, error)

	// LastFailureFor reports when the most recent failed transfer of a URL
	// finished. Found is false when none ever has.
	//
	// It answers "was this just tried?", which is a different question from
	// "has this been refused for good" (UnavailableSourceFor) and needs a
	// different answer: a 403 that lasts ten minutes is not a members-only
	// video, and must not be recorded as one.
	LastFailureFor(ctx context.Context, sourceURL string) (time.Time, bool, error)

	// MarkUnavailable records that upstream has permanently refused a URL.
	// Idempotent: the first refusal is the one kept, because the first is when
	// it started being true.
	MarkUnavailable(ctx context.Context, u UnavailableSource) error
	// UnavailableSourceFor reports a recorded refusal, if there is one.
	UnavailableSourceFor(ctx context.Context, sourceURL string) (UnavailableSource, bool, error)
	// ClearUnavailable forgets a refusal, so the URL can be tried again. Only a
	// person asking for it gets here — see Ingest.RetryJob.
	ClearUnavailable(ctx context.Context, sourceURL string) error
	// UnreportedUnavailable lists refusals the catalogue has not been told
	// about yet, so a restart can finish what a catalog outage interrupted.
	UnreportedUnavailable(ctx context.Context, limit int32) ([]UnavailableSource, error)
	// MarkUnavailableReported records that catalog now knows.
	MarkUnavailableReported(ctx context.Context, sourceURL string) error
}

// UnavailableSource is a URL upstream will not hand over, and why.
type UnavailableSource struct {
	SourceURL   string
	VideoID     string
	Reason      UnavailableReason
	Detail      string
	FirstSeenAt time.Time
}

// Library is the port over the catalog service. Ingest never writes to
// catalog's database; it calls the service.
type Library interface {
	FindBySourceURL(ctx context.Context, sourceURL string) (videoID string, found bool, err error)
	UpsertChannel(ctx context.Context, v ExternalVideo) error
	UpsertVideo(ctx context.Context, v ExternalVideo, state string) error
	SetMediaState(ctx context.Context, videoID, state, mediaPath string, sizeBytes int64, subtitles []SubtitleTrack) error
	SourceURLFor(ctx context.Context, videoID string) (string, error)
	// UpsertChannelArtwork records artwork already downloaded to the media root.
	UpsertChannelArtwork(ctx context.Context, m ChannelMetadata, avatarPath, bannerPath string) error
	ListSubscribedChannels(ctx context.Context) ([]SubscribedChannel, error)
	// ListVideosNeedingBackfill returns videos the catalogue holds with either no
	// topic assigned or no published_at. A scan cannot supply either — flat listings
	// carry no category or date — so this is how the backfill finds its work.
	ListVideosNeedingBackfill(ctx context.Context, limit int32) ([]VideoRef, error)
	// ListUncheckedShorts returns videos nobody has asked YouTube about yet.
	ListUncheckedShorts(ctx context.Context, limit int32) ([]string, error)
	// ListStaleLive returns the rows that still say they are on air but whose
	// claim has expired, most recent claim first. See the live scan's recheck for
	// what is done with them.
	ListStaleLive(ctx context.Context, limit int32) ([]string, error)
	// SetShort records the answer for one video.
	SetShort(ctx context.Context, videoID string, isShort bool) error
	// SetSubscription records that a household member follows a channel.
	//
	// Per user by nature: importing one person's subscriptions must not
	// subscribe anybody else. The videos are shared — that is what a household
	// library is — and the relationships are not.
	SetSubscription(ctx context.Context, userID, channelID string, subscribed bool) error
	// SetLiked records a like a member already gave the video on YouTube.
	SetLiked(ctx context.Context, userID, videoID string) error
	// UpsertPlaylist records one of the member's YouTube playlists by name, and
	// returns the local playlist it maps to. Idempotent on (user, source).
	UpsertPlaylist(ctx context.Context, userID, sourceURL, title string) (string, error)
	// ImportPlaylistItems appends the videos to a playlist, in order. Never
	// removes: see the subscription import for why.
	// ImportPlaylistItems makes the playlist match what was read. complete says
	// whether the whole playlist was seen: only then may anything be removed.
	ImportPlaylistItems(ctx context.Context, playlistID, userID string, videoIDs []string, complete bool) error
	// ImportWatchLater does the same for the member's Watch later.
	ImportWatchLater(ctx context.Context, userID string, videoIDs []string, complete bool) error
	// ListStalePlaylists returns imported playlists whose contents were read
	// longest ago, never-synced first.
	ListStalePlaylists(ctx context.Context, limit int32) ([]StalePlaylist, error)
	// ListUnreadPlaylists is the ones never read, which the first fill takes all of.
	ListUnreadPlaylists(ctx context.Context, limit int32) ([]StalePlaylist, error)
	// MarkPlaylistUnavailable records upstream's refusal, so it is asked once.
	MarkPlaylistUnavailable(ctx context.Context, playlistID, userID string) error
	// PruneImportedPlaylists drops imported playlists the member no longer has.
	PruneImportedPlaylists(ctx context.Context, userID string, keepSourceURLs []string) error
}

// AccountScanStatus is what the account pass in flight is doing.
//
// Kept on the server rather than returned to whoever pressed the button: a first
// fill reads every playlist a member has and takes minutes, so the pass outlives
// the request that started it, and a browser that reloads has to be able to ask
// again rather than lose sight of it.
type AccountScanStatus struct {
	Running    bool
	StartedAt  time.Time
	DurationMs int64
	// What it is doing now, in words meant for the settings screen: "reading
	// subscriptions", "reading playlists (7 of 28)". Empty when idle.
	Phase string
	// Playlists whose contents have been read this pass, and how many this pass
	// set out to read. Together they are the progress bar.
	PlaylistsRead  int
	PlaylistsTotal int

	Accounts       int
	Subscriptions  int
	Playlists      int
	Videos         int
	PlaylistVideos int
	Expired        int
	// What went wrong without stopping the pass, newest last. Bounded.
	Errors []string
}

// StalePlaylist is a playlist whose contents are due to be read again.
type StalePlaylist struct {
	ID        string
	UserID    string
	SourceURL string
}

// ShortChecker answers the one question duration cannot.
//
// Asked of YouTube directly, because nothing in a listing marks a Short apart —
// not the URL a listing hands back, which is an ordinary /watch link, and not
// the length. Measured: 14- and 9-second videos are ordinary clips and 40- and
// 59-second ones are Shorts.
type ShortChecker interface {
	// IsShort reports whether YouTube serves this id as a Short.
	IsShort(ctx context.Context, videoID string) (bool, error)
}

// VideoRef is the little a backfill needs to know about a video: which one,
// where to fetch it from, and which field it is missing.
type VideoRef struct {
	VideoID   string
	SourceURL string
	// True when the video has topics but no published_at. Set separately from
	// MissingDuration because it changes what the backfill may conclude: a video
	// that only lacks metadata is finished by whatever Preview returns, while
	// one that lacks a topic needs a category to exist upstream.
	MissingPublishedAt bool
	// True when the stored duration is zero, which is what a card showing 0:00
	// is reading. RSS carries no duration, and for a while the upsert let it
	// write that absence over a real one.
	MissingDuration bool
}

// SubscribedChannel is a channel a user chose to follow. Subscriptions are a
// content source alongside topics.yaml: the file is what the owner curated
// ahead of time, a subscription is what someone chose while using the system.
// Both feed the same scanner.
type SubscribedChannel struct {
	ID     string
	Handle string
	Name   string
}

// ChannelUploads is one page of a channel's videos, plus the ordering choices
// YouTube itself offers for that channel. The sort names are whatever YouTube
// returned ("Latest", "Popular", "Oldest") rather than a fixed list, so a
// channel that offers fewer of them cannot produce a control that does nothing.
type ChannelUploads struct {
	Videos        []ExternalVideo
	SortOptions   []SortOption
	NextPageToken string
	// AvatarURL is the channel's picture, taken from the same response rather
	// than fetched. Empty when the listing came from the flat-playlist
	// fallback, which carries no header at all.
	AvatarURL string
}

// SortOption is one ordering, carrying the opaque token that selects it.
type SortOption struct {
	Label string
	Token string
}

// ChannelPlaylist is one playlist a channel published, as the channel page's
// Playlists tab shows it: enough to draw a card and open it, no more.
type ChannelPlaylist struct {
	ID           string
	Title        string
	ThumbnailURL string
	// VideoCount is zero when YouTube stated none, which the UI renders as "no
	// count" rather than as the lie that the playlist is empty.
	VideoCount int32
}

// ChannelPlaylists is a page of a channel's own playlists.
type ChannelPlaylists struct {
	Playlists     []ChannelPlaylist
	NextPageToken string
}

// PlaylistVideos is a page of the videos inside one playlist. The videos carry
// the same shape as a channel's uploads, since YouTube sends both as lockups.
type PlaylistVideos struct {
	// Title is the playlist's own title, from its header. Empty on a
	// continuation page, which carries no header.
	Title         string
	Videos        []ExternalVideo
	NextPageToken string
}

// ChannelSource lists a channel's uploads with real view counts and upload
// dates — neither of which a flat playlist listing carries. Implemented over
// YouTube's internal browse API, so callers must tolerate it failing and fall
// back to the flat listing.
//
// ChannelPlaylists and PlaylistVideos have no flat fallback: a channel's
// playlists and an arbitrary playlist's contents are only reachable through the
// browse API, so a caller treats their failure as "no playlists" rather than
// falling back to anything.
type ChannelSource interface {
	ResolveChannelID(ctx context.Context, channel string) (string, error)
	ChannelUploads(ctx context.Context, browseID, pageToken string) (ChannelUploads, error)
	ChannelPlaylists(ctx context.Context, browseID, pageToken string) (ChannelPlaylists, error)
	PlaylistVideos(ctx context.Context, playlistID, pageToken string) (PlaylistVideos, error)
}

// RelatedSource is the port over YouTube's watch-next panel. It is deliberately
// separate from Downloader: it speaks to a different, undocumented API, and
// callers are required to treat its failure as "no results" rather than as an
// error worth surfacing.
type RelatedSource interface {
	// Related reads one page of the panel: the first when pageToken is empty,
	// otherwise the page the last one's NextPageToken names.
	Related(ctx context.Context, videoID, pageToken string) (RelatedPage, error)
}

// RelatedPage is one page of the watch-next panel, in YouTube's order.
type RelatedPage struct {
	Videos []ExternalVideo
	// Empty on the last page.
	NextPageToken string
}

// CursorStore remembers how far into each source the library has been filled,
// so deepening resumes rather than re-reading the same first page forever.
type CursorStore interface {
	NextOffset(ctx context.Context, sourceURL string) (int32, error)
	AdvanceOffset(ctx context.Context, sourceURL string, by int32) error
}

// LiveRendition is one of YouTube's own HLS playlists for a broadcast in
// progress, handed over as it stands rather than rebuilt.
type LiveRendition struct {
	URL       string
	Codec     string
	Width     int
	Height    int
	Bitrate   int
	AudioOnly bool
}

// LiveStream is what a live video offers. Empty renditions with IsLive false is
// the ordinary answer for a video that is not broadcasting.
type LiveStream struct {
	IsLive     bool
	Renditions []LiveRendition

	// CaptionsURL is the broadcast's live caption feed, empty when it has none.
	//
	// A rolling HLS playlist rather than a file: five-second segments, each its
	// own small WebVTT. Some streams publish one and some do not, which is why
	// this is reported rather than assumed — see the charter.
	CaptionsURL  string
	CaptionsLang string
}

// SubtitleRetry is a caption fetch upstream turned away, waiting to be asked
// again.
//
// Not a Job. `jobs` is about transferring a video, and every reader of it — the
// activity page, the worker's single slot, the Retry button — would have to
// learn about a kind of job that transfers nothing.
type SubtitleRetry struct {
	SourceURL string
	VideoID   string
	// The rendition the caption filenames are derived from, so a retry writes
	// the names the first attempt would have.
	Height    int32
	Attempts  int32
	LastError string
}
