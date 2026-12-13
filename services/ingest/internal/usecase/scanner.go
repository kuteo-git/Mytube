package usecase

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/lucnguyen/local-youtube/services/ingest/internal/domain"
)

// Scanner keeps the catalog in step with topics.yaml.
//
// It fetches listing metadata only. Nothing here downloads media: a video
// becomes a row that the feed can rank, and bytes are fetched later, if and
// when someone presses play.
type Scanner struct {
	topics domain.TopicSource
	fetch  domain.Downloader
	// channels is YouTube's own browse API. Preferred over the flat playlist
	// listing because it is the only source that carries view counts and upload
	// dates; it is undocumented, so every use falls back to fetch.
	channels domain.ChannelSource
	library  domain.Library
	// Where passes are kept so the Activity page can show more than the last
	// one. Optional: a scanner without it still scans, and the tests that
	// exercise scanning do not need a database to do it.
	scans    domain.ScanStore
	logger   *slog.Logger
	interval time.Duration

	// A scan takes minutes and hits an external service; running two at once
	// would double the request rate for no benefit.
	mu       sync.Mutex
	running  bool
	lastScan domain.ScanResult

	// Videos the live recheck could not get a word out of upstream — a
	// members-only or deleted broadcast. Held for the process's lifetime so the
	// backlog behind them can move; see recheckKnownLive.
	liveRecheckFailed map[string]struct{}
	// Overrides liveRecheckGap. Zero means the constant; a test sets it so a
	// twenty-video quota does not cost eighty seconds of wall clock.
	liveRecheckDelay time.Duration
}

// How long a pass stays on the Activity page.
//
// Thirty days, because the question it answers is asked in days — "this channel
// has stopped producing new videos, has the scan been running?" — and a month
// covers every version of that question anybody has brought to this page.
const scanRetention = 30 * 24 * time.Hour

func NewScanner(
	topics domain.TopicSource,
	fetch domain.Downloader,
	channels domain.ChannelSource,
	library domain.Library,
	scans domain.ScanStore,
	logger *slog.Logger,
	interval time.Duration,
) *Scanner {
	return &Scanner{
		topics:   topics,
		fetch:    fetch,
		channels: channels,
		library:  library,
		scans:    scans,
		logger:   logger,
		interval: interval,
	}
}

// Run scans once at startup, then on the configured interval.
//
// The interval is the whole of how fresh the feed can be — nothing uploaded
// upstream can appear here before a pass has seen it. Hourly is the default and
// is affordable because a pass uses flat listings, which are cheap; the
// expensive part is the per-video metadata fetch, which the scanner
// deliberately does not do. Going much below an hour buys little, since uploads
// do not arrive by the minute, and starts to look like a bot to the source.
//
// startDelay is how long a fresh start waits before its first pass; zero
// scans at once. A restart is not a reason to walk every channel again.
func (s *Scanner) Run(ctx context.Context, startDelay time.Duration) {
	// Off means off, including the pass that used to run before the interval was
	// ever consulted. Two things were wrong with starting regardless: a scan
	// walks every source and takes minutes, so "switch the scanner off" left the
	// heaviest traffic in the system running on every restart — and
	// time.NewTicker panics on a non-positive interval, so the goroutine would
	// then take the service down with it.
	if s.interval <= 0 {
		s.logger.Info("scanner off", "reason", "SCAN_INTERVAL is zero")
		return
	}

	if startDelay > 0 {
		select {
		case <-ctx.Done():
			return
		case <-time.After(startDelay):
		}
	}
	if _, err := s.ScanNow(ctx); err != nil {
		s.logger.Error("initial scan", "error", err)
	}

	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := s.ScanNow(ctx); err != nil {
				s.logger.Error("scheduled scan", "error", err)
			}
		}
	}
}

// RunSubscribed keeps followed channels close to live, on its own timer.
//
// The full pass cannot do this. It walks every source in topics.yaml with flat
// listings, takes minutes, and is deliberately hourly — going below that buys
// little for curated topics and starts to look like a bot. But an hour is the
// whole of how late a followed channel's upload can be, and an hour late is what
// "I never see new videos from my subscriptions" actually was.
//
// This pass is affordable at five-minute intervals because it is not a scan. It
// reads one static XML document per subscribed channel — the same feed the full
// pass already fetches for its dates — and writes metadata only. No listing, no
// per-video metadata fetch, nothing counted against the quota that CLAUDE.md §8.6
// warns about, and no downloads queued: the row exists so the feed can rank it,
// and bytes are still fetched when somebody presses play.
func (s *Scanner) RunSubscribed(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		return
	}
	wait := interval
	timer := time.NewTimer(wait)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			pass, err := s.ScanSubscribed(ctx)
			if err != nil {
				s.logger.Warn("subscribed scan", "error", err)
			}
			next := nextFeedWait(interval, wait, pass)
			if next != wait {
				s.logger.Info("subscribed scan: next pass", "after", next)
			}
			wait = next
			timer.Reset(wait)
		}
	}
}

// feedPass is what one fast pass could read.
type feedPass struct {
	read, unreadable int
}

// The longest the fast pass rests. Past an hour it would be later than the full
// pass, which reads every subscribed channel's feed for its dates anyway.
const feedWaitCeiling = time.Hour

// nextFeedWait is how long the fast pass waits before its next run: doubled,
// up to feedWaitCeiling, while most feeds are refused, and back to base the
// first pass most of them answer.
func nextFeedWait(base, last time.Duration, pass feedPass) time.Duration {
	if pass.unreadable <= pass.read {
		return base
	}
	return min(max(last, base)*2, feedWaitCeiling)
}

// ScanSubscribed upserts recent uploads from every followed channel via RSS.
//
// It deliberately does not take the scan lock. A full pass and this one can
// overlap: both end in an upsert of the same rows with the same values, and
// making the cheap pass wait on the expensive one would give back the latency it
// exists to remove.
func (s *Scanner) ScanSubscribed(ctx context.Context) (feedPass, error) {
	var pass feedPass
	channels, err := s.library.ListSubscribedChannels(ctx)
	if err != nil {
		return pass, err
	}

	// Counted, not logged per channel: a feed server that refuses most channels
	// is one fact, and at Debug it was no fact at all (37 of 40 refused,
	// 2026-11-07, with nothing in the log).
	var lastErr error
	for _, channel := range channels {
		if ctx.Err() != nil {
			return pass, ctx.Err()
		}
		if channel.ID == "" {
			continue
		}
		entries, err := s.fetch.FetchChannelFeed(ctx, channel.ID)
		if err != nil {
			pass.unreadable++
			lastErr = err
			continue
		}
		pass.read++
		for _, entry := range entries {
			// Only genuinely recent uploads. The feed carries fifteen videos and
			// most of them are old news the full pass has already filed; writing
			// them all back every five minutes would be a lot of work to change
			// nothing.
			if entry.PublishedAt.IsZero() ||
				time.Since(entry.PublishedAt) > subscribedFreshWindow {
				continue
			}
			s.upsertFromFeed(ctx, entry, channel)
		}
	}
	if pass.unreadable > 0 {
		s.logger.Warn("subscribed scan: feeds unreadable",
			"failed", pass.unreadable, "channels", len(channels), "last_error", lastErr)
	}
	return pass, nil
}

// How recent an upload has to be for the fast pass to write it.
//
// Matched to the feed's own freshness window: past it, a video is no longer
// something the viewer is waiting for, and the hourly pass will file it with a
// better listing than RSS can give.
const subscribedFreshWindow = 48 * time.Hour

// upsertFromFeed writes one RSS entry as a catalog row.
//
// Failures are logged and skipped rather than returned. One channel whose feed
// has a malformed entry must not stop the other nineteen from being brought up
// to date, and there is nothing for a caller to do about it either way.
func (s *Scanner) upsertFromFeed(
	ctx context.Context, entry domain.RSSEntry, channel domain.SubscribedChannel,
) {
	if entry.Title == "" {
		return
	}

	video := domain.ExternalVideo{
		ID:          entry.VideoID,
		Title:       entry.Title,
		SourceURL:   "https://www.youtube.com/watch?v=" + entry.VideoID,
		PublishedAt: entry.PublishedAt,
		ViewCount:   entry.ViewCount,
		// The feed's own channel id and name, falling back to the subscription
		// record. They agree in every ordinary case; the fallback is for a feed
		// that omits the author block rather than for a disagreement.
		ChannelID:    firstNonEmpty(entry.ChannelID, channel.ID),
		ChannelName:  firstNonEmpty(entry.ChannelName, channel.Name),
		ThumbnailURL: entry.ThumbnailURL,
	}
	if video.ChannelID == "" || video.ChannelName == "" {
		return
	}
	// No topic. RSS does not carry YouTube's category, and guessing one here
	// would file the video permanently under a guess — an already-known video
	// keeps whatever topic it was first given. Unfiled is recoverable; wrong is
	// not.

	if err := s.library.UpsertChannel(ctx, video); err != nil {
		s.logger.Warn("upsert channel from feed", "channel", video.ChannelID, "error", err)
		return
	}
	if local := s.fetch.SaveThumbnail(ctx, video.ThumbnailURL, video.ID); local != "" {
		video.ThumbnailURL = local
	}
	if video.Language == "" && isLatinTitle(video.Title) {
		video.Language = "en"
	}
	// Everything the scanner finds came from a curated source or a subscribed
	// channel's uploads. That is what the scanner is.
	video.DiscoveredVia = "SOURCE"
	if err := s.library.UpsertVideo(ctx, video, "ABSENT"); err != nil {
		s.logger.Warn("upsert video from feed", "video", video.ID, "error", err)
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func (s *Scanner) LastScan() domain.ScanResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := s.lastScan
	result.Running = s.running
	return result
}

// ScanNow backs both the timer and the manual Refresh button.
func (s *Scanner) ScanNow(ctx context.Context) (domain.ScanResult, error) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return domain.ScanResult{}, fmt.Errorf("%w: a scan is already running", domain.ErrInvalid)
	}
	s.running = true
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()

	result := domain.ScanResult{StartedAt: time.Now()}

	config, err := s.topics.Load(ctx)
	if err != nil {
		return result, err
	}

	targets := s.sources(ctx, config)

	// Channel metadata is fetched once per source per scan. It carries the
	// artwork, and it is also the only place the channel's real identity is
	// known: the browse listing returns videos without saying whose they are,
	// so without this every scanned video would be attributed to a synthetic
	// channel invented from the source URL.
	owners := make(map[string]domain.ChannelMetadata, len(targets))
	for _, target := range targets {
		meta, err := s.fetch.ChannelInfo(ctx, target.URL)
		if err != nil {
			s.logger.Warn("channel info", "source", target.URL, "error", err)
			continue
		}
		if meta.ID == "" {
			continue
		}

		owners[target.URL] = meta
		avatar, banner := s.fetch.FetchChannelArtwork(ctx, meta)
		if err := s.library.UpsertChannelArtwork(ctx, meta, avatar, banner); err != nil {
			s.logger.Warn("store channel artwork", "channel", meta.ID, "error", err)
		}
	}

	for _, target := range targets {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}

		seen, added, err := s.scanSource(ctx, target.TopicName, target.URL, owners[target.URL], config.PerSourceLimit)
		result.SourcesScanned++
		result.VideosSeen += seen
		result.VideosAdded += added

		if err != nil {
			// One broken source must not stop the rest: a deleted playlist
			// should cost that topic its videos, not the whole scan.
			result.SourcesFailed++
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", target.URL, err))
			s.logger.Warn("scan source", "topic", target.TopicName, "source", target.URL, "error", err)
		}
	}

	result.Duration = time.Since(result.StartedAt)

	s.mu.Lock()
	s.lastScan = result
	s.mu.Unlock()

	// Written after the in-memory copy, and a failure here is logged rather
	// than returned: the scan has already done its work, and losing the record
	// of a pass is not the same as the pass not happening.
	if s.scans != nil {
		if err := s.scans.RecordScan(ctx, result, scanRetention); err != nil {
			s.logger.Warn("record scan", "error", err)
		}
	}

	s.logger.Info("scan complete",
		"sources", result.SourcesScanned,
		"failed", result.SourcesFailed,
		"seen", result.VideosSeen,
		"added", result.VideosAdded,
		"took", result.Duration.Round(time.Second))
	return result, nil
}

func (s *Scanner) scanSource(
	ctx context.Context,
	topicName, source string,
	owner domain.ChannelMetadata,
	limit int32,
) (seen, added int, err error) {
	videos, err := s.listSource(ctx, source, limit)
	if err != nil {
		return 0, 0, err
	}

	// RSS feeds give exact publish dates for the 15 most recent uploads, which a
	// flat playlist listing never carries. This is a supplementary pass: a channel
	// with no reachable feed still gets scanned, just without the dates the feed
	// would have provided.
	rssByID := s.fetchChannelFeed(ctx, owner.ID)

	for _, v := range videos {
		if v.ID == "" || v.SourceURL == "" {
			continue
		}
		seen++

		// The feed carries exact dates and view counts where the listing does not.
		// Filling gaps rather than overwriting: a value already present from a
		// previous full fetch (Preview) is more trustworthy than RSS.
		if rss, ok := rssByID[v.ID]; ok {
			if v.PublishedAt.IsZero() && !rss.PublishedAt.IsZero() {
				v.PublishedAt = rss.PublishedAt
			}
			if v.ViewCount == 0 && rss.ViewCount > 0 {
				v.ViewCount = rss.ViewCount
			}
		}

		// The topic comes from the source it was found in. An empty topicName
		// marks a subscription: its videos join the library unfiled, because
		// nobody said the channel belongs to a topic. YouTube's own category is
		// filled in later, free of charge, the first time something actually
		// fetches full metadata for the video — see CLAUDE.md §7.
		if topicName != "" {
			v.Topics = []string{topicName}
		}

		applyOwner(&v, owner, isPlaylistSource(source))
		if v.ChannelID == "" || v.ChannelName == "" {
			// Attributing the video to an invented channel would put a row in
			// the catalog that no channel page can ever show.
			s.logger.Warn("skipping video with no known channel", "video", v.ID, "source", source)
			continue
		}

		if err := s.library.UpsertChannel(ctx, v); err != nil {
			s.logger.Warn("upsert channel", "channel", v.ChannelID, "error", err)
			continue
		}

		// Download the thumbnail locally so the frontend never depends on
		// YouTube's CDN. A failure here is decoration lost: UpsertVideo still
		// gets the remote URL as a fallback.
		if local := s.fetch.SaveThumbnail(ctx, v.ThumbnailURL, v.ID); local != "" {
			v.ThumbnailURL = local
		}

		// Detect language from the title's script. Latin-script titles
		// (English, Vietnamese, etc.) are marked "en" so the language
		// filter accepts them. Non-Latin (Arabic, Thai, CJK) stay empty,
		// which hides them when a filter is active.
		if v.Language == "" && v.Title != "" && isLatinTitle(v.Title) {
			v.Language = "en"
		}

		// QUEUED means "known, not on disk". The feed can rank it; pressing
		// play is what turns it into a download.
		v.DiscoveredVia = "SOURCE"
		if err := s.library.UpsertVideo(ctx, v, "ABSENT"); err != nil {
			s.logger.Warn("upsert video", "video", v.ID, "error", err)
			continue
		}
		added++
	}

	return seen, added, nil
}

// fetchChannelFeed reads a channel's RSS feed and returns its entries keyed by
// video id. Returns nil (not an empty map) when the feed is unreachable or the
// channel id is unknown, so the caller can distinguish "nothing to apply" from
// "the feed was empty".
func (s *Scanner) fetchChannelFeed(ctx context.Context, channelID string) map[string]domain.RSSEntry {
	if channelID == "" {
		return nil
	}

	entries, err := s.fetch.FetchChannelFeed(ctx, channelID)
	if err != nil {
		s.logger.Debug("rss feed", "channel", channelID, "error", err)
		return nil
	}

	out := make(map[string]domain.RSSEntry, len(entries))
	for _, e := range entries {
		out[e.VideoID] = e
	}
	return out
}

// applyOwner fills in — and for a channel source, corrects — who a video
// belongs to.
//
// Neither listing reliably names the owner: a flat listing omits it for some
// sources, and the browse listing never carries it at all. Worse, when the flat
// listing does supply one it is often the handle ("@mkbhd") rather than the
// channel id ("UC..."), and the two forms produce two catalog rows for one
// channel — which is how the library ended up with sixty duplicate channels.
//
// For a channel source every video is that channel's, so the metadata fetched
// once for the source is authoritative and its id wins. A playlist is
// different: it can hold videos from many channels, so there the owner only
// fills gaps and never overrides what the listing said.
func applyOwner(v *domain.ExternalVideo, owner domain.ChannelMetadata, fromPlaylist bool) {
	authoritative := !fromPlaylist && owner.ID != ""

	// The listing often supplies a handle ("@mkbhd") where an id belongs.
	// Treat it as empty so the owner can fill in the real UC... id.
	broken := strings.HasPrefix(v.ChannelID, "@")

	if v.ChannelID == "" || broken || authoritative {
		if owner.ID != "" && !strings.HasPrefix(owner.ID, "@") {
			v.ChannelID = owner.ID
		}
	}
	// The name and the handle are the owner's to give only to the owner's own
	// videos. On a playlist the listing names a video's channel by id and
	// often by nothing else, and filling the gaps from the playlist's owner
	// put that owner's handle on somebody else's channel: three subscriptions
	// carried a household member's handle and 25 the importing account's, and
	// every scan of them read the wrong channel.
	if fromPlaylist && v.ChannelID != owner.ID {
		return
	}
	if v.ChannelName == "" || authoritative {
		if owner.Name != "" {
			v.ChannelName = owner.Name
		}
	}
	if v.ChannelHandle == "" || authoritative {
		if owner.Handle != "" {
			v.ChannelHandle = owner.Handle
		}
	}
}

// isPlaylistSource distinguishes a playlist from a channel. Only a channel has
// a single owner that can be applied to every video it lists.
func isPlaylistSource(source string) bool {
	return strings.Contains(source, "list=")
}

// listSource reads a source's videos, preferring YouTube's browse API.
//
// The flat playlist listing yt-dlp produces carries neither view counts nor
// upload dates, which is why almost every card in the library used to show a
// bare title. Browse carries both. It is an undocumented API, so this falls
// back to the flat listing on any failure — a scan that loses view counts is a
// working scan, a scan that fails is not.
//
// Playlist sources are left to yt-dlp: browse addresses channels, and a
// playlist is not one.
func (s *Scanner) listSource(ctx context.Context, source string, limit int32) ([]domain.ExternalVideo, error) {
	if s.channels != nil && !isPlaylistSource(source) {
		videos, err := s.listViaBrowse(ctx, source, limit)
		if err != nil {
			s.logger.Warn("browse listing, falling back to flat listing",
				"source", source, "error", err)
		} else if len(videos) > 0 {
			return videos, nil
		}
	}

	_, videos, err := s.fetch.ListPlaylist(ctx, source, 0, limit)
	if err != nil && hasNoVideosTab(err) {
		// A channel that publishes only Shorts or broadcasts has no Videos
		// tab, and its /videos failed on every scan. Its uploads playlist
		// lists everything it published; Shorts are kept off Home by the
		// Short probe, not by which tab is read.
		if uploads := s.uploadsPlaylistURL(ctx, source); uploads != "" {
			_, videos, err = s.fetch.ListPlaylist(ctx, uploads, 0, limit)
		}
	}
	return videos, err
}

// hasNoVideosTab reports yt-dlp's answer for a channel without a Videos tab.
func hasNoVideosTab(err error) bool {
	return strings.Contains(err.Error(), "does not have a videos tab")
}

// uploadsPlaylistURL is the playlist YouTube keeps of everything a channel has
// uploaded: the channel id with UC turned into UU. Empty when the channel's id
// cannot be known.
func (s *Scanner) uploadsPlaylistURL(ctx context.Context, source string) string {
	id := channelRefFromURL(source)
	if !strings.HasPrefix(id, "UC") && s.channels != nil {
		resolved, err := s.channels.ResolveChannelID(ctx, id)
		if err != nil {
			return ""
		}
		id = resolved
	}
	if !strings.HasPrefix(id, "UC") {
		return ""
	}
	return "https://www.youtube.com/playlist?list=UU" + strings.TrimPrefix(id, "UC")
}

// listViaBrowse pages the browse API until it has enough videos, since one
// browse page is thirty and per_source_limit may be larger.
func (s *Scanner) listViaBrowse(ctx context.Context, source string, limit int32) ([]domain.ExternalVideo, error) {
	browseID, err := s.channels.ResolveChannelID(ctx, channelRefFromURL(source))
	if err != nil {
		return nil, err
	}

	var (
		out   []domain.ExternalVideo
		token string
	)
	for int32(len(out)) < limit {
		page, err := s.channels.ChannelUploads(ctx, browseID, token)
		if err != nil {
			// Whatever arrived so far is still usable; the caller decides
			// whether it is enough to skip the fallback.
			return out, err
		}
		if len(page.Videos) == 0 {
			break
		}

		out = append(out, page.Videos...)
		token = page.NextPageToken
		if token == "" {
			break
		}
		// Continuations address the channel on their own, so the id is only
		// needed for the first request.
		browseID = ""
	}

	if int32(len(out)) > limit {
		out = out[:limit]
	}
	return out, nil
}

// channelRefFromURL reduces a source URL to the handle or channel id the browse
// API addresses channels by.
func channelRefFromURL(source string) string {
	trimmed := strings.TrimSuffix(strings.TrimSuffix(source, "/"), "/videos")
	if idx := strings.LastIndex(trimmed, "/channel/"); idx >= 0 {
		return trimmed[idx+len("/channel/"):]
	}
	if idx := strings.LastIndex(trimmed, "/@"); idx >= 0 {
		return trimmed[idx+1:]
	}
	return trimmed
}

// scanTarget is one thing to scan. An empty TopicName marks a subscription:
// videos from it join the library without being filed under a topic, because
// nobody said the channel belongs to one.
type scanTarget struct {
	TopicName string
	URL       string
}

// sources merges the two content sources this system has.
//
// topics.yaml is curated ahead of time and lives in git. Subscriptions are
// chosen while using the app and live in the database. Merging them here — at
// the point of scanning, rather than by writing subscriptions back into the
// file — keeps the file something the owner edits and the app never touches.
func (s *Scanner) sources(ctx context.Context, config domain.TopicConfig) []scanTarget {
	var targets []scanTarget
	for _, topic := range config.Topics {
		for _, url := range topic.Sources {
			targets = append(targets, scanTarget{TopicName: topic.Name, URL: url})
		}
	}

	channels, err := s.library.ListSubscribedChannels(ctx)
	if err != nil {
		// A subscription list that cannot be read must not stop the curated
		// sources from being scanned.
		s.logger.Warn("list subscribed channels", "error", err)
		return targets
	}

	for _, c := range channels {
		targets = append(targets, scanTarget{URL: channelVideosURL(c)})
	}
	return targets
}

// channelVideosURL addresses a subscription by its channel id, the key its
// row is stored under. It preferred the handle, as more readable, until the
// handles turned out to be the least reliable thing on the row: one had been
// renamed upstream (@MicrosoftWindows answers 404) and 28 were somebody else's
// (see applyOwner). The handle is used only when the id is not a channel id.
func channelVideosURL(c domain.SubscribedChannel) string {
	if strings.HasPrefix(c.ID, "UC") || c.Handle == "" {
		return "https://www.youtube.com/channel/" + c.ID + "/videos"
	}
	handle := c.Handle
	if !strings.HasPrefix(handle, "@") {
		handle = "@" + handle
	}
	return "https://www.youtube.com/" + handle + "/videos"
}

// isLatinTitle reports whether every letter in the title belongs to the Latin
// script. Titles mixing Latin with other scripts are treated as non-Latin.
func isLatinTitle(title string) bool {
	for _, r := range title {
		if unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r) {
			return false
		}
	}
	return true
}
