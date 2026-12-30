// Package usecase holds the catalog application logic: validation, defaults
// and orchestration. It depends on domain ports only.
package usecase

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lucnguyen/local-youtube/services/catalog/internal/domain"
)

const (
	defaultPageSize = 24
	maxPageSize     = 100
	maxBatchSize    = 200
	// How many videos one Short-check pass may ask about.
	//
	// Matches the metadata backfill's 200. Each answer is an HTTP request to
	// YouTube, and §8 of the charter is about exactly this: a pass is always
	// bounded, and a zero limit means this number rather than "all of them".
	maxShortCheckBatch = 200
	// Rows per ListStaleLive. Smaller than the Shorts batch by an order of
	// magnitude, because each of these costs a full metadata request where a
	// Shorts check costs a cheap one, and because the caller spaces them four
	// seconds apart — a batch it cannot finish inside one pass is a batch whose
	// tail is asked for again next time and never reached.
	maxStaleLiveBatch = 50
	// The server's own ceiling on how many playlists one importer pass may be
	// handed, whichever list it asks for.
	//
	// Each is a request to YouTube on a credentialed session. The caller picks
	// the real number — small for the hourly re-read, large for the one-time
	// first fill — and this only stops a caller asking for thousands.
	maxStalePlaylists = 100
)

type Catalog struct {
	repo domain.Repository
	// What the cache holds and may hold; the Evictor knows.
	cache func() domain.CacheUsage
	now   func() time.Time
	newID func() string
}

func NewCatalog(repo domain.Repository, cache func() domain.CacheUsage) *Catalog {
	return &Catalog{
		repo:  repo,
		cache: cache,
		now:   time.Now,
		newID: func() string { return uuid.NewString() },
	}
}

func clampPage(size, offset int32) domain.Page {
	if size <= 0 {
		size = defaultPageSize
	}
	if size > maxPageSize {
		size = maxPageSize
	}
	if offset < 0 {
		offset = 0
	}
	return domain.Page{Size: size, Offset: offset}
}

func (c *Catalog) GetVideo(ctx context.Context, videoID, userID string) (domain.Video, error) {
	if videoID == "" {
		return domain.Video{}, fmt.Errorf("%w: video_id is required", domain.ErrInvalid)
	}
	return c.repo.GetVideo(ctx, videoID, userID)
}

func (c *Catalog) BatchGetVideos(ctx context.Context, ids []string, userID string) ([]domain.Video, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > maxBatchSize {
		return nil, fmt.Errorf("%w: at most %d ids per batch", domain.ErrInvalid, maxBatchSize)
	}
	return c.repo.BatchGetVideos(ctx, ids, userID)
}

func (c *Catalog) SearchVideos(ctx context.Context, query, userID string, size, offset int32) ([]domain.Video, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	return c.repo.SearchVideos(ctx, query, userID, clampPage(size, offset))
}

// Suggest powers type-ahead. It stays deliberately cheap: a couple of ILIKE
// scans over a few thousand rows costs under a millisecond, and the query runs
// on every keystroke after a debounce.
func (c *Catalog) Suggest(ctx context.Context, query string, limit int32) ([]domain.Suggestion, error) {
	query = strings.TrimSpace(query)
	// Below three characters almost everything matches, which is noise rather
	// than help.
	if len([]rune(query)) < 3 {
		return nil, nil
	}
	if limit <= 0 || limit > 20 {
		limit = 10
	}
	return c.repo.Suggest(ctx, query, limit)
}

func (c *Catalog) ListChannelVideos(ctx context.Context, channelID, userID string, size, offset int32) ([]domain.Video, error) {
	if channelID == "" {
		return nil, fmt.Errorf("%w: channel_id is required", domain.ErrInvalid)
	}
	return c.repo.ListChannelVideos(ctx, channelID, userID, clampPage(size, offset))
}

func (c *Catalog) GetChannel(ctx context.Context, channelID, userID string) (domain.Channel, int32, error) {
	if channelID == "" {
		return domain.Channel{}, 0, fmt.Errorf("%w: channel_id is required", domain.ErrInvalid)
	}
	return c.repo.GetChannel(ctx, channelID, userID)
}

// GetChannelByHandle finds a channel the way a pasted address names it.
//
// Separate from GetChannel rather than a second argument to it, because the two
// take different keys and a single function taking either would have to decide
// which one it was given — a decision the caller has already made.
func (c *Catalog) GetChannelByHandle(ctx context.Context, handle, userID string) (domain.Channel, int32, error) {
	if handle == "" {
		return domain.Channel{}, 0, fmt.Errorf("%w: handle is required", domain.ErrInvalid)
	}
	return c.repo.GetChannelByHandle(ctx, handle, userID)
}

// DeleteUserData removes everything this catalog holds about one member, or
// counts it when dryRun is set.
//
// The empty id is refused rather than treated as "everybody". A request with no
// profile header falls back to DEV_USER_ID (§6b), which is where every
// pre-picker browser's history lives — a blank id reaching the repository would
// delete exactly that.
func (c *Catalog) DeleteUserData(
	ctx context.Context, userID string, dryRun bool,
) (domain.UserDataCounts, error) {
	if userID == "" {
		return domain.UserDataCounts{}, fmt.Errorf("%w: user_id is required", domain.ErrInvalid)
	}
	return c.repo.DeleteUserData(ctx, userID, dryRun)
}

// ListTopics powers the home chip bar and the sidebar. A minimum count of one
// keeps the UI from offering a filter that would produce an empty grid.
func (c *Catalog) ListTopics(ctx context.Context, minVideoCount int32) ([]domain.Topic, error) {
	if minVideoCount <= 0 {
		minVideoCount = 1
	}
	return c.repo.ListTopics(ctx, minVideoCount)
}

// ListVideoFeatures serves the recommendation service. The page cap is higher
// than the UI default because recsys pulls the whole library in a few calls.
//
// Answers with the id to go on after, empty once the library is read.
func (c *Catalog) ListVideoFeatures(ctx context.Context, size int32, after string) ([]domain.VideoFeatures, string, error) {
	if size <= 0 || size > 1000 {
		size = 1000
	}
	features, err := c.repo.ListVideoFeatures(ctx, after, size)
	if err != nil || len(features) < int(size) {
		return features, "", err
	}
	return features, features[len(features)-1].VideoID, nil
}

func (c *Catalog) UpsertChannel(ctx context.Context, ch domain.Channel) (domain.Channel, error) {
	if ch.ID == "" || strings.TrimSpace(ch.Name) == "" {
		return domain.Channel{}, fmt.Errorf("%w: channel id and name are required", domain.ErrInvalid)
	}
	return c.repo.UpsertChannel(ctx, ch)
}

func (c *Catalog) UpsertVideo(ctx context.Context, v domain.Video) (domain.Video, error) {
	switch {
	case v.ID == "":
		return domain.Video{}, fmt.Errorf("%w: video id is required", domain.ErrInvalid)
	case strings.TrimSpace(v.Title) == "":
		return domain.Video{}, fmt.Errorf("%w: title is required", domain.ErrInvalid)
	case v.Channel.ID == "":
		return domain.Video{}, fmt.Errorf("%w: channel id is required", domain.ErrInvalid)
	case v.SourceURL == "":
		return domain.Video{}, fmt.Errorf("%w: source url is required", domain.ErrInvalid)
	}
	if v.MediaState == "" {
		v.MediaState = domain.MediaAbsent
	}
	// PublishedAt stays zero when the caller does not know it; the repository
	// stores NULL rather than inventing a date.
	return c.repo.UpsertVideo(ctx, v)
}

func (c *Catalog) SetMediaState(ctx context.Context, videoID string, state domain.MediaState, mediaPath string, sizeBytes int64, subtitles []domain.SubtitleTrack) error {
	if videoID == "" {
		return fmt.Errorf("%w: video_id is required", domain.ErrInvalid)
	}
	switch state {
	case domain.MediaAbsent, domain.MediaDownloading, domain.MediaReady,
		domain.MediaEvicted, domain.MediaFailed, domain.MediaUnavailable:
	default:
		return fmt.Errorf("%w: unknown media state %q", domain.ErrInvalid, state)
	}
	return c.repo.SetMediaState(ctx, videoID, state, mediaPath, sizeBytes, subtitles)
}

// SetShort records YouTube's answer about one video.
func (c *Catalog) SetShort(ctx context.Context, videoID string, isShort bool) error {
	if videoID == "" {
		return fmt.Errorf("%w: video_id is required", domain.ErrInvalid)
	}
	return c.repo.SetShort(ctx, videoID, isShort)
}

// SetSpokenLanguage records the language spoken in one video.
func (c *Catalog) SetSpokenLanguage(ctx context.Context, videoID, language string) error {
	if videoID == "" || language == "" {
		return fmt.Errorf("%w: video_id and language are required", domain.ErrInvalid)
	}
	return c.repo.SetSpokenLanguage(ctx, videoID, language)
}

// ChannelSpokenLanguages returns the language each channel usually speaks.
func (c *Catalog) ChannelSpokenLanguages(ctx context.Context, channelIDs []string) (map[string]string, error) {
	if len(channelIDs) == 0 {
		return map[string]string{}, nil
	}
	return c.repo.ChannelSpokenLanguages(ctx, channelIDs)
}

// ListUncheckedShorts returns videos nobody has asked YouTube about yet.
//
// A zero limit means the server's own bound rather than "all of them", the same
// rule the metadata backfill follows: each answer is an HTTP request to
// YouTube, and an unbounded pass is how a caller accidentally asks for
// thousands in a row.
func (c *Catalog) ListUncheckedShorts(ctx context.Context, limit int32) ([]string, error) {
	if limit <= 0 || limit > maxShortCheckBatch {
		limit = maxShortCheckBatch
	}
	return c.repo.ListUncheckedShorts(ctx, limit)
}

// ListStaleLive returns the broadcasts whose liveness nobody has confirmed
// lately.
//
// Bounded exactly as ListUncheckedShorts is, and for a sharper version of the
// same reason: one answer to this costs a *full* metadata request upstream, and
// this library has been blocked once for making too many of those.
func (c *Catalog) ListStaleLive(ctx context.Context, limit int32) ([]string, error) {
	if limit <= 0 || limit > maxStaleLiveBatch {
		limit = maxStaleLiveBatch
	}
	return c.repo.ListStaleLive(ctx, limit)
}

// ListLive passes straight through. No limit, no ordering choice, no ranking:
// every one of those would be this layer deciding something about a list whose
// whole promise is that it is complete.
func (c *Catalog) ListLive(ctx context.Context, userID string) ([]domain.Video, error) {
	return c.repo.ListLive(ctx, userID)
}

func (c *Catalog) FindBySourceURL(ctx context.Context, sourceURL, userID string) (domain.Video, error) {
	if sourceURL == "" {
		return domain.Video{}, fmt.Errorf("%w: source_url is required", domain.ErrInvalid)
	}
	return c.repo.FindBySourceURL(ctx, sourceURL, userID)
}

func (c *Catalog) ListComments(ctx context.Context, videoID string, sort domain.CommentSort, size, offset int32) (domain.CommentPage, error) {
	if videoID == "" {
		return domain.CommentPage{}, fmt.Errorf("%w: video_id is required", domain.ErrInvalid)
	}
	if sort != domain.SortNewest {
		sort = domain.SortTop
	}
	return c.repo.ListComments(ctx, videoID, sort, clampPage(size, offset))
}

func (c *Catalog) CreateComment(ctx context.Context, videoID, userID, handle, body string, parentID *string) (domain.Comment, error) {
	body = strings.TrimSpace(body)
	switch {
	case videoID == "":
		return domain.Comment{}, fmt.Errorf("%w: video_id is required", domain.ErrInvalid)
	case userID == "":
		return domain.Comment{}, fmt.Errorf("%w: user_id is required", domain.ErrInvalid)
	case body == "":
		return domain.Comment{}, fmt.Errorf("%w: comment body cannot be empty", domain.ErrInvalid)
	}

	return c.repo.CreateComment(ctx, domain.Comment{
		ID:          c.newID(),
		VideoID:     videoID,
		Author:      domain.CommentAuthor{UserID: &userID, Handle: handle},
		Body:        body,
		PublishedAt: c.now(),
	}, parentID)
}

// ImportComments passes YouTube comments through to the repository in one batch.
func (c *Catalog) ImportComments(ctx context.Context, videoID string, comments []domain.ImportComment) (int32, error) {
	if videoID == "" {
		return 0, fmt.Errorf("%w: video_id is required", domain.ErrInvalid)
	}
	return c.repo.ImportComments(ctx, videoID, comments)
}

// RecordWatchProgress is also what refreshes last_accessed_at, so watching a
// video is what protects it from eviction — not merely seeing it in a grid.
func (c *Catalog) RecordWatchProgress(ctx context.Context, userID, videoID string, positionSeconds int32, watchedFraction float32) error {
	if userID == "" || videoID == "" {
		return fmt.Errorf("%w: user_id and video_id are required", domain.ErrInvalid)
	}
	if watchedFraction < 0 {
		watchedFraction = 0
	}
	if watchedFraction > 1 {
		watchedFraction = 1
	}
	if positionSeconds < 0 {
		positionSeconds = 0
	}
	return c.repo.RecordWatchProgress(ctx, userID, videoID, positionSeconds, watchedFraction)
}

// ForgetWatchProgress marks videos unwatched for one member.
func (c *Catalog) ForgetWatchProgress(ctx context.Context, userID string, videoIDs []string) error {
	if userID == "" {
		return fmt.Errorf("%w: user_id is required", domain.ErrInvalid)
	}
	if len(videoIDs) == 0 {
		return nil
	}
	return c.repo.ForgetWatchProgress(ctx, userID, videoIDs)
}

func (c *Catalog) SetReaction(ctx context.Context, userID, videoID string, reaction domain.Reaction) (int64, error) {
	if userID == "" || videoID == "" {
		return 0, fmt.Errorf("%w: user_id and video_id are required", domain.ErrInvalid)
	}
	switch reaction {
	case domain.ReactionLike, domain.ReactionDislike, domain.ReactionNone:
	default:
		return 0, fmt.Errorf("%w: unknown reaction %q", domain.ErrInvalid, reaction)
	}
	return c.repo.SetReaction(ctx, userID, videoID, reaction)
}

func (c *Catalog) ListWatchLater(ctx context.Context, userID string, size, offset int32) ([]domain.Video, error) {
	if userID == "" {
		return nil, fmt.Errorf("%w: user_id is required", domain.ErrInvalid)
	}
	return c.repo.ListWatchLater(ctx, userID, clampPage(size, offset))
}

func (c *Catalog) SetSubscription(ctx context.Context, userID, channelID string, subscribed bool) error {
	if userID == "" || channelID == "" {
		return fmt.Errorf("%w: user_id and channel_id are required", domain.ErrInvalid)
	}
	return c.repo.SetSubscription(ctx, userID, channelID, subscribed)
}

func (c *Catalog) ListSubscriptions(ctx context.Context, userID string) ([]domain.Channel, error) {
	if userID == "" {
		return nil, fmt.Errorf("%w: user_id is required", domain.ErrInvalid)
	}
	return c.repo.ListSubscriptions(ctx, userID)
}

// The shelf's window when the caller leaves it unset, and the most it may ask.
const (
	mostWatchedDays     = 30
	mostWatchedMaxDays  = 365
	mostWatchedLimit    = 12
	mostWatchedMaxLimit = 50
)

func (c *Catalog) ListMostWatchedChannels(ctx context.Context, userID string, days, limit int32) ([]domain.WatchedChannel, error) {
	if userID == "" {
		return nil, fmt.Errorf("%w: user_id is required", domain.ErrInvalid)
	}
	return c.repo.ListMostWatchedChannels(ctx, userID,
		bounded(days, mostWatchedDays, mostWatchedMaxDays),
		bounded(limit, mostWatchedLimit, mostWatchedMaxLimit))
}

// bounded is n, or fallback when n is unset or negative, and never past most.
func bounded(n, fallback, most int32) int32 {
	if n <= 0 {
		return fallback
	}
	return min(n, most)
}

func (c *Catalog) ListAllSubscribedChannels(ctx context.Context) ([]domain.Channel, error) {
	return c.repo.ListAllSubscribedChannels(ctx)
}

func (c *Catalog) ListHistory(ctx context.Context, userID string, size, offset int32) ([]domain.Video, error) {
	if userID == "" {
		return nil, fmt.Errorf("%w: user_id is required", domain.ErrInvalid)
	}
	return c.repo.ListHistory(ctx, userID, clampPage(size, offset))
}

func (c *Catalog) GetStorageUsage(ctx context.Context) (domain.StorageUsage, error) {
	usage, err := c.repo.GetStorageUsage(ctx)
	cache := c.cache()
	usage.UsedBytes, usage.ClipsBytes, usage.BudgetBytes = cache.Used, cache.Clips, cache.Budget
	return usage, err
}

func (c *Catalog) SetPinned(ctx context.Context, userID, videoID string, pinned bool) error {
	if videoID == "" {
		return fmt.Errorf("%w: video_id is required", domain.ErrInvalid)
	}
	// Required rather than defaulted. Saving is per member now, and a save with
	// no member is a row on a shelf nobody can see and nobody can take back —
	// while still pinning the file against eviction for good.
	if userID == "" {
		return fmt.Errorf("%w: user_id is required", domain.ErrInvalid)
	}
	return c.repo.SetPinned(ctx, userID, videoID, pinned)
}

func (c *Catalog) ListPinnedVideos(ctx context.Context, userID string, size, offset int32) ([]domain.Video, error) {
	if userID == "" {
		return nil, fmt.Errorf("%w: user_id is required", domain.ErrInvalid)
	}
	return c.repo.ListPinnedVideos(ctx, userID, clampPage(size, offset))
}

// ---------------------------------------------------------------------------
// Playlists
// ---------------------------------------------------------------------------

func (c *Catalog) ListPlaylists(ctx context.Context, userID, videoID string) ([]domain.Playlist, error) {
	if userID == "" {
		return nil, fmt.Errorf("%w: user_id is required", domain.ErrInvalid)
	}
	return c.repo.ListPlaylists(ctx, userID, videoID)
}

func (c *Catalog) GetPlaylist(ctx context.Context, playlistID, userID string, size, offset int32) (domain.Playlist, []domain.Video, error) {
	if playlistID == "" || userID == "" {
		return domain.Playlist{}, nil, fmt.Errorf("%w: playlist_id and user_id are required", domain.ErrInvalid)
	}
	p, err := c.repo.GetPlaylist(ctx, playlistID, userID)
	if err != nil {
		return domain.Playlist{}, nil, err
	}
	vs, err := c.repo.ListPlaylistVideos(ctx, playlistID, userID, clampPage(size, offset))
	return p, vs, err
}

func (c *Catalog) CreatePlaylist(ctx context.Context, userID, title, description, sourceURL string) (domain.Playlist, error) {
	title = strings.TrimSpace(title)
	if userID == "" {
		return domain.Playlist{}, fmt.Errorf("%w: user_id is required", domain.ErrInvalid)
	}
	// A list with no name cannot be told from another on the playlists page, and
	// there is nowhere else its identity could come from.
	if title == "" {
		return domain.Playlist{}, fmt.Errorf("%w: title is required", domain.ErrInvalid)
	}
	return c.repo.CreatePlaylist(ctx, domain.Playlist{
		ID:          c.newID(),
		UserID:      userID,
		Title:       title,
		Description: strings.TrimSpace(description),
		SourceURL:   sourceURL,
	})
}

// AddPlaylistItem puts one video into one of the member's own playlists.
// Adding one that is already there is success: the sheet driving this may be
// saved twice, and a duplicate must not read as a failure.
func (c *Catalog) AddPlaylistItem(ctx context.Context, playlistID, userID, videoID string) error {
	if playlistID == "" || userID == "" || videoID == "" {
		return fmt.Errorf("%w: playlist_id, user_id and video_id are required", domain.ErrInvalid)
	}
	return c.repo.AddPlaylistItem(ctx, playlistID, userID, videoID)
}

// RemovePlaylistItem takes one video out. Removing an absent one is success,
// for the same reason.
func (c *Catalog) RemovePlaylistItem(ctx context.Context, playlistID, userID, videoID string) error {
	if playlistID == "" || userID == "" || videoID == "" {
		return fmt.Errorf("%w: playlist_id, user_id and video_id are required", domain.ErrInvalid)
	}
	return c.repo.RemovePlaylistItem(ctx, playlistID, userID, videoID)
}

func (c *Catalog) UpdatePlaylist(
	ctx context.Context, playlistID, userID, title, description string,
) (domain.Playlist, error) {
	title = strings.TrimSpace(title)
	if playlistID == "" || userID == "" {
		return domain.Playlist{}, fmt.Errorf("%w: playlist_id and user_id are required", domain.ErrInvalid)
	}
	// The same rule CreatePlaylist states: a list with no name cannot be told
	// from another on the playlists page.
	if title == "" {
		return domain.Playlist{}, fmt.Errorf("%w: title is required", domain.ErrInvalid)
	}
	return c.repo.UpdatePlaylist(ctx, playlistID, userID, title, strings.TrimSpace(description))
}

func (c *Catalog) DeletePlaylist(ctx context.Context, playlistID, userID string) error {
	if playlistID == "" || userID == "" {
		return fmt.Errorf("%w: playlist_id and user_id are required", domain.ErrInvalid)
	}
	return c.repo.DeletePlaylist(ctx, playlistID, userID)
}

func (c *Catalog) ImportPlaylistItems(ctx context.Context, playlistID, userID string, videoIDs []string, complete bool) (int32, error) {
	if playlistID == "" || userID == "" {
		return 0, fmt.Errorf("%w: playlist_id and user_id are required", domain.ErrInvalid)
	}
	if len(videoIDs) == 0 {
		return 0, nil
	}
	return c.repo.ImportPlaylistItems(ctx, playlistID, userID, videoIDs, complete)
}

func (c *Catalog) ImportWatchLater(ctx context.Context, userID string, videoIDs []string, complete bool) error {
	if userID == "" {
		return fmt.Errorf("%w: user_id is required", domain.ErrInvalid)
	}
	if len(videoIDs) == 0 {
		return nil
	}
	return c.repo.ImportWatchLater(ctx, userID, videoIDs, complete)
}

// ListStalePlaylists is bounded for the same reason the metadata backfill is:
// each answer costs a request to YouTube, on the one session that carries a
// name. A zero limit means the bound rather than "all of them".
func (c *Catalog) ListStalePlaylists(ctx context.Context, limit int32) ([]domain.StalePlaylist, error) {
	return c.repo.ListStalePlaylists(ctx, clampPlaylistBatch(limit))
}

func (c *Catalog) ListUnreadPlaylists(ctx context.Context, limit int32) ([]domain.StalePlaylist, error) {
	return c.repo.ListUnreadPlaylists(ctx, clampPlaylistBatch(limit))
}

func (c *Catalog) MarkPlaylistUnavailable(ctx context.Context, playlistID, userID string) error {
	if playlistID == "" || userID == "" {
		return fmt.Errorf("%w: playlist_id and user_id are required", domain.ErrInvalid)
	}
	return c.repo.MarkPlaylistUnavailable(ctx, playlistID, userID)
}

func clampPlaylistBatch(limit int32) int32 {
	if limit <= 0 || limit > maxStalePlaylists {
		return maxStalePlaylists
	}
	return limit
}

func (c *Catalog) PruneImportedPlaylists(ctx context.Context, userID string, keepSourceURLs []string) (int32, error) {
	if userID == "" {
		return 0, fmt.Errorf("%w: user_id is required", domain.ErrInvalid)
	}
	return c.repo.PruneImportedPlaylists(ctx, userID, keepSourceURLs)
}
