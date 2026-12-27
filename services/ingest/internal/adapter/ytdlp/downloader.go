// Package ytdlp implements domain.Downloader on top of the yt-dlp binary.
//
// go-ytdlp gives typed, generated bindings over the CLI and manages the
// yt-dlp/ffmpeg binaries itself, which is why this service is written in Go
// rather than Python despite yt-dlp being a Python project.
package ytdlp

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lrstanley/go-ytdlp"
	"github.com/lucnguyen/local-youtube/services/ingest/internal/adapter/proxycfg"
	"github.com/lucnguyen/local-youtube/services/ingest/internal/domain"
)

// rssFeed is the Atom feed YouTube publishes per channel. Only the fields the
// scanner needs are modelled; the rest is ignored.
type rssFeed struct {
	XMLName xml.Name   `xml:"feed"`
	Entries []rssEntry `xml:"entry"`
}

type rssEntry struct {
	VideoID   string        `xml:"http://www.youtube.com/xml/schemas/2015 videoId"`
	ChannelID string        `xml:"http://www.youtube.com/xml/schemas/2015 channelId"`
	Title     string        `xml:"title"`
	Published string        `xml:"published"`
	Author    rssAuthor     `xml:"author"`
	Media     rssMediaGroup `xml:"http://search.yahoo.com/mrss/ group"`
}

type rssAuthor struct {
	Name string `xml:"name"`
}

type rssMediaGroup struct {
	Thumbnail rssMediaThumbnail `xml:"http://search.yahoo.com/mrss/ thumbnail"`
	Community rssMediaCommunity `xml:"http://search.yahoo.com/mrss/ community"`
}

type rssMediaThumbnail struct {
	URL string `xml:"url,attr"`
}

type rssMediaCommunity struct {
	Statistics rssMediaStatistics `xml:"http://search.yahoo.com/mrss/ statistics"`
}

type rssMediaStatistics struct {
	Views string `xml:"views,attr"`
}

// Upstream URLs are signed and time limited. This is deliberately shorter than
// the real expiry so a client re-resolves before playback breaks mid-video.
const streamTTL = 90 * time.Minute

// Languages worth storing. Fetching every caption track a popular video has
// would write dozens of files nobody reads.
const subtitleLanguages = "en,vi"

// How long to wait before asking for captions again, per attempt.
//
// Four attempts over about a minute and a half, inside the three-minute budget
// the caller already allows (`subtitleFetchTimeout`). One entry per *wait*, so
// the number of attempts is one more than the number of delays — written down
// because the first version read `len(delays)-1` and gave two attempts five
// seconds apart, which measured on 2JajSt59wqc was over before the wave was.
//
// Growing rather than flat: a refusal that survives twenty seconds is not the
// same weather as one that clears in five, and asking again at the same rate is
// how a wave becomes a ban (§8 risk 6).
var subtitleRetryDelays = []time.Duration{5 * time.Second, 20 * time.Second, 60 * time.Second}

type Downloader struct {
	// extractInfo stands in for yt-dlp in tests: a video's formats, asked in
	// full or, with a visitor_data, by the fast path. Nil runs yt-dlp.
	extractInfo func(ctx context.Context, videoURL, visitor string) (*ytdlp.ExtractedInfo, error)
	// fast is the fast path's state; nil is the process's own.
	fast *fastPath

	mediaRoot string
	// Where the caption passes say what happened. They used to say nothing at
	// all — `_, _ = cmd.Run(...)` — and a caption fetch that YouTube refused was
	// indistinguishable from a video that has no captions: an empty folder
	// either way, no line anywhere. It cost a debugging session to find out
	// that the answer had been 429.
	logger *slog.Logger
}

// New prepares the downloader, resolving yt-dlp on first use.
//
// AllowVersionMismatch, so the yt-dlp already on PATH is used rather than
// rejected for not being the exact build this library pins. Two reasons, both
// learned the hard way.
//
// The pinned version goes into ~/Library/Caches/go-ytdlp, and that directory is
// not ours — it was emptied, the running service went on calling a path that no
// longer existed, and every resolve and every download failed with "no such
// file or directory" until someone read the log. A binary from the system
// package manager does not evaporate between restarts.
//
// And the version this library pins is older than the one this project needs.
// CLAUDE.md records yt-dlp 2026.02.04 returning only itag 18 — 360p, no
// adaptive formats at all — where 2026.07.04 returns the full ladder. Pinning
// backwards would reintroduce that silently: playback would still work, just
// never above 360p.
func New(ctx context.Context, mediaRoot string, logger *slog.Logger) *Downloader {
	ytdlp.MustInstall(ctx, &ytdlp.InstallOptions{AllowVersionMismatch: true})
	return &Downloader{mediaRoot: mediaRoot, logger: logger}
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// isStillBroadcasting reports whether the download would never end.
//
// "Upcoming" counts, because yt-dlp waits for such a stream to begin and then
// records it. "Was live" and "post live" do not: those have a finite recording,
// which is an ordinary video however it was made.
func isStillBroadcasting(info *ytdlp.ExtractedInfo) bool {
	if info.LiveStatus != nil {
		switch *info.LiveStatus {
		case ytdlp.ExtractedLiveStatusIsLive, ytdlp.ExtractedLiveStatusIsUpcoming:
			return true
		default:
			return false
		}
	}
	return deref(info.IsLive)
}

// liveStatus is yt-dlp's own word for what kind of thing this is, passed
// through rather than reduced to a boolean.
//
// A flat listing fills it — that is the measurement the Live chip rests on — so
// this costs nothing beyond the listing the scanner was making anyway. Empty
// when yt-dlp said nothing, which is not the same as "not a broadcast" and must
// not be recorded as one.
func liveStatus(info *ytdlp.ExtractedInfo) string {
	if info.LiveStatus != nil {
		return string(*info.LiveStatus)
	}
	// The older field, still filled by some extractors. Only a true value is
	// worth reading: false here means "no live_status either", which is silence
	// rather than an answer.
	if deref(info.IsLive) {
		return "is_live"
	}
	return ""
}

func toExternal(info *ytdlp.ExtractedInfo) domain.ExternalVideo {
	v := domain.ExternalVideo{
		ID:              info.ID,
		Title:           deref(info.Title),
		ChannelID:       deref(info.ChannelID),
		ChannelName:     deref(info.Channel),
		DurationSeconds: int32(deref(info.Duration)),
		ViewCount:       int64(deref(info.ViewCount)),
		ThumbnailURL:    deref(info.Thumbnail),
		SourceURL:       deref(info.WebpageURL),
		Description:     deref(info.Description),
		IsLive:          isStillBroadcasting(info),
		LiveStatus:      liveStatus(info),
	}

	// Flat listings carry no per-entry channel at all: yt-dlp reports the
	// owner once, on the playlist, as playlist_uploader. Without this fallback
	// every scanned video would be attributed to whatever the caller guessed.
	if v.ChannelName == "" {
		v.ChannelName = deref(info.Uploader)
	}
	if v.ChannelName == "" {
		v.ChannelName = deref(info.PlaylistUploader)
	}
	if v.ChannelID == "" {
		v.ChannelID = deref(info.UploaderID)
	}
	if v.ChannelID == "" {
		v.ChannelID = deref(info.PlaylistUploaderID)
	}
	if handle := deref(info.UploaderID); handle != "" {
		v.ChannelHandle = handle
	} else {
		v.ChannelHandle = deref(info.PlaylistUploaderID)
	}
	if v.SourceURL == "" && info.ID != "" {
		v.SourceURL = "https://www.youtube.com/watch?v=" + info.ID
	}

	// The widest still on offer, in preference to the single "thumbnail" field.
	//
	// That field is hqdefault — 480×360 — while the array routinely carries
	// maxresdefault at 1920×1080. A card on a three-column grid is around 560
	// points wide and twice that on a retina screen, so the small one arrives
	// visibly soft; it was chosen only because it happened to be the field with
	// the obvious name.
	if best := widestThumbnail(info.Thumbnails); best != "" {
		v.ThumbnailURL = best
	}
	// Flat listings sometimes carry neither. The canonical still is derivable
	// from the id and exists for every video, which is what makes it a
	// fallback rather than a guess.
	if v.ThumbnailURL == "" && info.ID != "" {
		v.ThumbnailURL = "https://i.ytimg.com/vi/" + info.ID + "/hqdefault.jpg"
	}

	v.ThumbnailURL = canonicalThumbnail(v.ThumbnailURL)

	// yt-dlp returns free-form tags; keep only the hashtag-looking ones so the
	// UI does not fill up with noise.
	for _, tag := range info.Tags {
		if strings.HasPrefix(tag, "#") {
			v.Hashtags = append(v.Hashtags, tag)
		}
	}

	// Categories are absent from flat-playlist listings and present only on a
	// full per-video fetch (Preview). A video can carry more than one; the
	// first is YouTube's primary classification and what becomes the topic.
	if len(info.Categories) > 0 {
		v.Category = info.Categories[0]
	}

	if ts := deref(info.Timestamp); ts > 0 {
		v.PublishedAt = time.Unix(int64(ts), 0).UTC()
	} else if raw := deref(info.UploadDate); len(raw) == 8 {
		if parsed, err := time.Parse("20060102", raw); err == nil {
			v.PublishedAt = parsed
		}
	}
	// PublishedAt is deliberately left zero when unknown. Flat listings omit
	// upload dates, and defaulting to now would render as "1 minute ago" on
	// every card — a plausible-looking lie is worse than a blank.

	// Language comes from yt-dlp, and only on full metadata fetches
	// (Preview). Flat playlist listings and the browse API carry none,
	// so a video arrives with no language until someone opens it.
	if info.ExtractedFormat != nil {
		if lang := deref(info.Language); lang != "" {
			v.Language = lang
		}
	}

	return v
}

func (d *Downloader) Search(ctx context.Context, query string, limit int32, within domain.UploadWindow) ([]domain.ExternalVideo, error) {
	limit = searchLimit(limit)

	result, err := run(ctx, searchCommand().PlaylistEnd(int(limit)), searchTarget(query, limit, within))
	if err != nil {
		return nil, fmt.Errorf("search %q: %w", query, err)
	}

	infos, err := result.GetExtractedInfo()
	if err != nil {
		return nil, err
	}

	return searchResults(infos), nil
}

// SearchChannel lists what a channel's own search box answers, titles in
// Vietnamese: with no language asked for, YouTube answered a third of a
// Vietnamese series with its titles translated into English, and those
// episodes were not found by their names (2026-12-25: 38 of 47, then 47).
func (d *Downloader) SearchChannel(ctx context.Context, channelID, query string, limit int32) ([]domain.ExternalVideo, error) {
	limit = min(max(limit, 1), channelSearchMost)
	result, err := run(ctx, newCommand(purposeListing, proxycfg.Listings).
		ExtractorArgs("youtubetab:approximate_date").
		ExtractorArgs("youtube:lang=vi").
		FlatPlaylist().
		DumpJSON().
		NoWarnings().
		PlaylistEnd(int(limit)), channelSearchTarget(channelID, query))
	if err != nil {
		return nil, fmt.Errorf("search channel %q for %q: %w", channelID, query, err)
	}
	infos, err := result.GetExtractedInfo()
	if err != nil {
		return nil, err
	}
	videos := searchResults(infos)
	for i := range videos {
		// An upload shared with another channel names neither or both.
		videos[i].ChannelID = channelID
	}
	return videos, nil
}

// channelSearchMost is the most one channel search lists: about two seconds
// for each hundred.
const channelSearchMost = 300

func channelSearchTarget(channelID, query string) string {
	return "https://www.youtube.com/channel/" + url.PathEscape(channelID) + "/search?query=" + url.QueryEscape(query)
}

// uploadFilter is YouTube's `sp` search parameter for videos only, uploaded
// within the window: a protobuf whose filter field 2 holds the upload date
// (field 1: 2 today, 3 this week, 4 this month, 5 this year) and the type
// (field 2: 1 video).
var uploadFilter = map[domain.UploadWindow]string{
	domain.UploadedToday:     "EgQIAhAB",
	domain.UploadedThisWeek:  "EgQIAxAB",
	domain.UploadedThisMonth: "EgQIBBAB",
	domain.UploadedThisYear:  "EgQIBRAB",
}

// searchTarget is what yt-dlp is asked to list: `ytsearchN:` for any time,
// which has no filter, else YouTube's results page with its filter, cut to
// limit by the command.
func searchTarget(query string, limit int32, within domain.UploadWindow) string {
	sp, ok := uploadFilter[within]
	if !ok {
		return fmt.Sprintf("ytsearch%d:%s", limit, query)
	}
	return "https://www.youtube.com/results?search_query=" + url.QueryEscape(query) + "&sp=" + sp
}

// searchLimit is the page size actually asked of YouTube: 20 when none is
// given, and at most 50. Capped rather than reset — callers page by asking for
// a larger page, and a reset made the third page shorter than the second.
func searchLimit(limit int32) int32 {
	if limit <= 0 {
		return 20
	}
	return min(limit, 50)
}

// videoID is the shape of a YouTube video id; a channel's is 24 characters
// starting UC, a playlist's longer still.
var videoID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// searchCommand is a flat playlist search: listing metadata only, no
// formats resolved, which is what keeps search fast and reduces upstream load.
// The listing says only "6 months ago"; approximate_date turns that into a
// date from the same page, where a true date would be a request per video.
func searchCommand() *ytdlp.Command {
	return newCommand(purposeListing, proxycfg.Listings).
		ExtractorArgs("youtubetab:approximate_date").
		FlatPlaylist().
		DumpJSON().
		NoWarnings()
}

// searchResults keeps the videos a search answered with. `ytsearchN:` also
// answers with channels and playlists — a singer's name finds the singer's
// channel — and listed as videos they open nothing.
func searchResults(infos []*ytdlp.ExtractedInfo) []domain.ExternalVideo {
	videos := make([]domain.ExternalVideo, 0, len(infos))
	for _, info := range infos {
		if !videoID.MatchString(info.ID) {
			continue
		}
		videos = append(videos, toExternal(info))
	}
	return videos
}

func (d *Downloader) Preview(ctx context.Context, url string) (domain.ExternalVideo, error) {
	result, err := run(ctx, newCommand(purposeMedia, proxycfg.Listings).
		SkipDownload().
		NoPlaylist().
		DumpJSON().
		NoWarnings(), url)
	if err != nil {
		return domain.ExternalVideo{}, fmt.Errorf("preview %q: %w", url, err)
	}

	infos, err := result.GetExtractedInfo()
	if err != nil {
		return domain.ExternalVideo{}, err
	}
	if len(infos) == 0 {
		return domain.ExternalVideo{}, domain.ErrNotFound
	}
	return toExternal(infos[0]), nil
}

// offset skips entries already scanned, which is how the library is deepened
// past the most recent few dozen uploads. yt-dlp's playlist range is 1-based
// and inclusive at both ends.
func (d *Downloader) ListPlaylist(ctx context.Context, url string, offset, limit int32) (string, []domain.ExternalVideo, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	start := offset + 1
	end := offset + limit

	result, err := run(ctx, newCommand(purposeListing, proxycfg.Listings).
		FlatPlaylist().
		DumpJSON().
		PlaylistItems(fmt.Sprintf("%d:%d", start, end)).
		NoWarnings(), url)
	if err != nil {
		return "", nil, fmt.Errorf("playlist %q: %w", url, err)
	}

	infos, err := result.GetExtractedInfo()
	if err != nil {
		return "", nil, err
	}

	var (
		title  string
		videos []domain.ExternalVideo
	)
	for _, info := range infos {
		if len(info.Entries) > 0 {
			title = deref(info.Title)
			for _, entry := range info.Entries {
				videos = append(videos, toExternal(entry))
			}
			continue
		}
		if info.ID != "" {
			videos = append(videos, toExternal(info))
		}
	}
	return title, videos, nil
}

// ResolveStream picks a progressive format: one file carrying both video and
// audio. Adaptive streams are excluded on purpose — a bare <video> element
// cannot play separate tracks, and in practice this caps instant playback at
// whatever muxed rendition upstream still publishes.
// A resolved URL is verified before it is handed over, and refused ones are
// resolved again: see verify.go for what is being guarded against and for the
// measurements. Returning a URL that has just been measured as dead is what
// made a video answer the player with a format error while its download
// succeeded in the same second.
func (d *Downloader) ResolveStream(ctx context.Context, videoURL string) (domain.StreamLocation, error) {
	var lastErr error
	for range resolveAttempts {
		location, err := d.resolveStreamOnce(ctx, videoURL)
		if err != nil {
			return domain.StreamLocation{}, err
		}
		lastErr = verifyURL(ctx, location.URL)
		if lastErr == nil {
			return location, nil
		}
		if ctx.Err() != nil {
			return domain.StreamLocation{}, ctx.Err()
		}
	}
	// Nothing playable to offer. Deliberately the same answer as a video that
	// publishes no progressive format at all: both mean "a bare video element
	// cannot start this now", and both are answered by waiting for the file.
	return domain.StreamLocation{}, fmt.Errorf("%w: every resolved url was refused (%v)", domain.ErrNoProgressiveFormat, lastErr)
}

func (d *Downloader) resolveStreamOnce(ctx context.Context, videoURL string) (domain.StreamLocation, error) {
	result, err := run(ctx, newCommand(purposeMedia, proxycfg.Media).
		SkipDownload().
		NoPlaylist().
		DumpJSON().
		NoWarnings(), videoURL)
	if err != nil {
		return domain.StreamLocation{}, fmt.Errorf("resolve %q: %w", videoURL, err)
	}

	infos, err := result.GetExtractedInfo()
	if err != nil {
		return domain.StreamLocation{}, err
	}
	if len(infos) == 0 {
		return domain.StreamLocation{}, domain.ErrNotFound
	}

	var best *ytdlp.ExtractedFormat
	for _, format := range infos[0].Formats {
		if format.URL == "" {
			continue
		}
		vcodec, acodec := deref(format.VCodec), deref(format.ACodec)
		if vcodec == "" || vcodec == "none" || acodec == "" || acodec == "none" {
			continue // adaptive: video-only or audio-only
		}
		if protocol := deref(format.Protocol); protocol != "https" && protocol != "http" {
			continue // m3u8 and dash need a media-source pipeline
		}
		if extension := deref(format.Extension); extension != "mp4" {
			continue // widest browser support
		}
		if best == nil || deref(format.Height) > deref(best.Height) {
			best = format
		}
	}

	if best == nil {
		return domain.StreamLocation{}, domain.ErrNoProgressiveFormat
	}

	return domain.StreamLocation{
		URL:       best.URL,
		Height:    int32(deref(best.Height)),
		MimeType:  "video/mp4",
		ExpiresAt: time.Now().Add(streamTTL),
	}, nil
}

// widestThumbnail picks the largest still, preferring JPEG at equal width.
//
// The preference is not aesthetic: this is meant to end up on a television
// browser, and WebP is the format those are least likely to decode — the same
// reasoning that picks h264 over AV1 for the video itself.
//
// Entries whose dimensions yt-dlp did not report are counted as zero rather
// than skipped, so a list of nothing but unmeasured entries still yields one.
// canonicalThumbnail drops the query from a still's URL, except where the
// query is what makes the URL work.
//
// yt-dlp's thumbnail URLs carry sqp and rs query parameters that sometimes
// cause YouTube to serve a generic grey placeholder instead of the real still,
// and for the standard names (hqdefault, maxresdefault, …) the bare URL always
// works. A *custom* crop — hq720_custom_N.jpg — is the exception: YouTube
// serves it only with the signature it handed out, and the bare path is a 404.
// Measured on three "phone" search results: 200 with the query, 404 without,
// six URLs out of six — which drew a grey box on every such card.
func canonicalThumbnail(url string) string {
	idx := strings.IndexByte(url, '?')
	if idx < 0 || strings.Contains(url[:idx], "_custom_") {
		return url
	}
	return url[:idx]
}

func widestThumbnail(thumbnails []*ytdlp.ExtractedThumbnail) string {
	var (
		best      string
		bestWidth int
		bestIsJPG bool
	)
	for _, t := range thumbnails {
		if t == nil || t.URL == "" {
			continue
		}
		width := deref(t.Width)
		isJPG := !strings.Contains(t.URL, ".webp")

		switch {
		case best == "":
		case width > bestWidth:
		case width == bestWidth && isJPG && !bestIsJPG:
		default:
			continue
		}
		best, bestWidth, bestIsJPG = t.URL, width, isJPG
	}
	return best
}

// mediaPaths derives the per-video directory and the media file path. Both the
// media transfer and the subtitle pass need them, and the subtitle filenames
// are derived from the media target, so the two must agree exactly.
func (d *Downloader) mediaPaths(videoID string, height int32) (dir, target string) {
	if height <= 0 {
		height = 1080
	}
	dir = filepath.Join(d.mediaRoot, videoID)
	target = filepath.Join(dir, fmt.Sprintf("%dp.mp4", height))
	return dir, target
}

// FetchSubtitles writes the caption files and reports what landed. It runs
// before the media transfer: captions are tiny and the viewer is watching a
// lower-quality upstream stream in the meantime, which is exactly when they are
// most wanted.
func (d *Downloader) FetchSubtitles(ctx context.Context, videoURL, videoID string, height int32) ([]domain.SubtitleTrack, bool) {
	dir, target := d.mediaPaths(videoID, height)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, false
	}
	// Already on disk: nothing to fetch and nothing to publish. Two callers now
	// reach this — the download worker and the request that starts playback —
	// and whichever arrives second must not spend a second round of requests on
	// captions that are already there. Returning nothing rather than the
	// existing tracks is deliberate: the caller publishes what it is given, and
	// the tracks it would be given here have already been published by the
	// caller that fetched them.
	if len(collectSubtitles(dir, videoID, true)) > 0 {
		return nil, false
	}
	return d.fetchSubtitles(ctx, videoURL, dir, videoID, target)
}

// downloadFormat mirrors remuxFormat in remux.go: h264 first, then anything at
// the height, then any muxed file at all. The two are deliberately the same
// shape — they decide what plays on the same television, and letting them drift
// apart means the downloaded copy can be unplayable where the stream was fine.
const downloadFormat = "bestvideo[height<=%d][vcodec^=avc1]+bestaudio[ext=m4a]/" +
	"bestvideo[height<=%d]+bestaudio/best[height<=%d]"

// Download fetches a local copy. It asks for a muxed mp4 so the result is
// directly seekable over HTTP range requests without a remux step, and moves
// the moov atom to the front so playback can start before the file is complete.
func (d *Downloader) Download(ctx context.Context, videoURL, videoID string, height int32, onProgress func(domain.Progress)) (domain.DownloadResult, error) {
	dir, target := d.mediaPaths(videoID, height)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return domain.DownloadResult{}, err
	}

	cmd := newCommand(purposeMedia, proxycfg.Media).
		// Same codec preference as the live remux, and for the same reason.
		//
		// Without it yt-dlp takes whatever is "best", which on YouTube today
		// means AV1 — measured on this library, 32 of 34 downloaded files were
		// AV1 and the remaining two VP9, with not a single h264 among them. AV1
		// is smaller and it decodes fine in a current desktop browser, but the
		// stated destination for this system is a television browser, and that
		// is exactly where it is least likely to be supported. The remux path
		// already asked for h264; the download quietly did not, so the copy that
		// replaces the stream could be the one that will not play.
		//
		// The fallbacks matter as much as the preference: a video published
		// without h264 still downloads, just not in the preferred codec.
		Format(fmt.Sprintf(downloadFormat, height, height, height)).
		MergeOutputFormat("mp4").
		PostProcessorArgs("ffmpeg:-movflags +faststart").
		NoPlaylist().
		NoWarnings().
		NoPart().
		// Start each attempt from zero.
		//
		// NoPart above writes straight to the final names, and CLAUDE.md §8b
		// recorded the consequence as "yt-dlp cannot resume, so the next attempt
		// starts from zero". Only the first half was true: yt-dlp does try to
		// resume, and with no part file it resumes *into the finished name* — so
		// a track a cancelled attempt had already completed made it ask for a
		// range beginning at the end of the file, and YouTube answered
		// **416 Requested range not satisfiable**. The download then failed, and
		// went on failing: every retry found the same file and asked the same
		// impossible question. One cancelled download poisoned that video for
		// good, which is not a state anything else in this system can get into.
		//
		// Measured on `2el-stE5mGM`: a 131MB audio track left complete beside a
		// 3.3GB video track left partial, and five consecutive job failures.
		//
		// The cost is the one already accepted: cancelling loses what was
		// fetched. Keeping the bytes instead would mean dropping NoPart so that
		// partial data lives in `.part` files — resumable, but also litter that
		// nothing in the eviction sweep knows how to collect.
		NoContinue().
		// A dropped request must not lose the whole transfer. A DASH transfer is
		// hundreds of requests, so over a long video the chance of meeting one
		// bad one approaches certainty.
		//
		// These cover a request that fails on its own. They do **not** cover the
		// 403 this library meets most: that refusal belongs to the signed URL,
		// which yt-dlp resolves once at start-up, so a retry throws the same
		// dead URL at the same host and is refused identically. Only a new
		// process resolves again, and the worker is what starts one — see the
		// note beside the retry in usecase/worker.go.
		Retries("5").
		FragmentRetries("5").
		Output(target)

	if onProgress != nil {
		cmd = cmd.ProgressFunc(time.Second, func(update ytdlp.ProgressUpdate) {
			var fraction float32
			if update.TotalBytes > 0 {
				fraction = float32(update.DownloadedBytes) / float32(update.TotalBytes)
			}
			onProgress(domain.Progress{
				Fraction:        fraction,
				DownloadedBytes: int64(update.DownloadedBytes),
				TotalBytes:      int64(update.TotalBytes),
			})
		})
	}

	if _, err := run(ctx, cmd, videoURL); err != nil {
		return domain.DownloadResult{}, fmt.Errorf("download %q: %w", videoURL, err)
	}

	info, err := os.Stat(target)
	if err != nil {
		return domain.DownloadResult{}, fmt.Errorf("downloaded file missing: %w", err)
	}

	// Captions are fetched by FetchSubtitles, in a separate pass run before this
	// one. Asking for them in the same command means a caption failure — a 429
	// is common — aborts the whole download, losing a video that was otherwise
	// fine. Optional data must not be able to break required data.
	return domain.DownloadResult{
		MediaPath: filepath.Join(videoID, filepath.Base(target)),
		SizeBytes: info.Size(),
		Subtitles: collectSubtitles(dir, videoID, true),
	}, nil
}

// fetchSubtitles runs two passes so the result can say truthfully whether a
// track was written by a human or by a machine. yt-dlp gives both the same
// filename, so the only way to tell them apart is to ask for them separately.
//
// The two passes run at the same time, into a directory each.
//
// They used to run one after the other, and told authored from automatic by
// *order*: whatever existed after the first pass was written by a human. That
// made the second pass wait on the first for no reason other than the naming
// collision — and captions are wanted precisely during the early seconds when
// the viewer is watching the lower-quality upstream stream, so the wait was
// spent exactly where it hurt. Writing each pass somewhere of its own answers
// the same question by *place* instead, and neither has to wait.
//
// It never returns an error. A video without captions is a working video.
func (d *Downloader) fetchSubtitles(ctx context.Context, videoURL, dir, videoID, target string) ([]domain.SubtitleTrack, bool) {
	base := filepath.Base(target)
	authoredDir := filepath.Join(dir, ".subs-authored")
	autoDir := filepath.Join(dir, ".subs-auto")

	// Leftovers from an interrupted run would be read as this run's results.
	_ = os.RemoveAll(authoredDir)
	_ = os.RemoveAll(autoDir)
	if err := os.MkdirAll(authoredDir, 0o755); err != nil {
		return nil, false
	}
	if err := os.MkdirAll(autoDir, 0o755); err != nil {
		return nil, false
	}
	defer func() {
		_ = os.RemoveAll(authoredDir)
		_ = os.RemoveAll(autoDir)
	}()

	// Refused, not empty — so ask again.
	//
	// The caption endpoint answers 429 in waves, the way §4 records googlevideo
	// doing for media, and a wave passes in seconds. Nothing retried: the error
	// was thrown away, the folder was left empty, and the video had no captions
	// for as long as the page stayed open — with the translation and the
	// read-aloud, which are built on that .vtt, gone with them. Reported on
	// tgjYMym_0-c, a video with automatic captions in both languages.
	//
	// Only when nothing at all landed *and* upstream said it was refusing. A
	// video that genuinely has no captions is finished on the first pass and
	// must not cost three full extracts every time somebody presses play.
	for attempt := 0; ; attempt++ {
		var wg sync.WaitGroup
		var authoredRefused, autoRefused bool
		wg.Add(2)
		go func() {
			defer wg.Done()
			authoredRefused = d.runSubtitlePass(ctx, videoURL, filepath.Join(authoredDir, base), false)
		}()
		go func() {
			defer wg.Done()
			autoRefused = d.runSubtitlePass(ctx, videoURL, filepath.Join(autoDir, base), true)
		}()
		wg.Wait()

		tracks := mergeSubtitlePasses(authoredDir, autoDir, dir, videoID)
		if len(tracks) > 0 || !(authoredRefused || autoRefused) {
			return tracks, false
		}
		if attempt >= len(subtitleRetryDelays) {
			// Refused throughout. Said out loud and reported upwards: the sweep
			// asks again in minutes rather than in the seconds available here,
			// which is the difference between a viewer's window and upstream's.
			d.logger.Warn("subtitles refused", "url", videoURL, "attempts", attempt+1)
			return tracks, true
		}

		wait := subtitleRetryDelays[attempt]
		d.logger.Info("subtitles refused, waiting", "url", videoURL, "wait", wait)
		select {
		case <-ctx.Done():
			return nil, false
		case <-time.After(wait):
		}
	}
}

// mergeSubtitlePasses moves both passes' files into the video's directory,
// authored first so a language a human captioned is never replaced by the
// machine's version of the same language.
func mergeSubtitlePasses(authoredDir, autoDir, dir, videoID string) []domain.SubtitleTrack {
	var tracks []domain.SubtitleTrack
	taken := map[string]struct{}{}

	for _, pass := range []struct {
		dir       string
		generated bool
	}{{authoredDir, false}, {autoDir, true}} {
		for _, track := range collectSubtitles(pass.dir, videoID, true) {
			if _, already := taken[track.Language]; already {
				continue
			}
			name := filepath.Base(track.Path)
			if err := os.Rename(filepath.Join(pass.dir, name), filepath.Join(dir, name)); err != nil {
				continue
			}
			taken[track.Language] = struct{}{}
			track.Generated = pass.generated
			track.Path = filepath.Join(videoID, name)
			tracks = append(tracks, track)
		}
	}
	return tracks
}

// runSubtitlePass reports whether upstream refused, which is not the same as
// there being nothing to fetch.
//
// yt-dlp exits 0 in both cases and writes the refusal to stderr, so the caller
// cannot tell them apart from the exit code or from an empty folder. It matters
// because they want opposite responses: a video with no captions is finished,
// and a video whose captions were refused is worth asking about again.
func (d *Downloader) runSubtitlePass(ctx context.Context, videoURL, target string, automatic bool) (refused bool) {
	// YouTube rate-limits the caption endpoint far more aggressively than the
	// media one and answers 429 readily. Pacing requests and retrying is what
	// makes captions arrive at all; failing costs nothing.
	//
	// `--sleep-subtitles` is separate from `--sleep-requests` and this endpoint
	// is exactly what it is for: measured on tgjYMym_0-c, the English track
	// landed and the Vietnamese one was refused in the same run, a second apart.
	cmd := newCommand(purposeMedia, proxycfg.Captions).
		SkipDownload().
		SubLangs(subtitleLanguages).
		ConvertSubs("vtt").
		SleepRequests(1).
		SleepSubtitles(2).
		Retries("3").
		NoPlaylist().
		NoWarnings().
		Output(target)

	if automatic {
		cmd = cmd.WriteAutoSubs()
	} else {
		cmd = cmd.WriteSubs()
	}

	kind := "authored"
	if automatic {
		kind = "automatic"
	}

	res, err := run(ctx, cmd, videoURL)
	stderr := ""
	if res != nil {
		stderr = strings.TrimSpace(res.Stderr)
	}
	if err != nil || stderr != "" {
		d.logger.Warn("subtitle pass",
			"kind", kind, "url", videoURL, "error", err, "stderr", tail(stderr, 512))
	}
	return isRateLimited(stderr) || isRateLimited(errString(err))
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// tail keeps the end of a message, which is where yt-dlp puts the reason.
func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

// isRateLimited matches upstream's own wording for "ask again later".
//
// Narrow on purpose, like domain.ClassifyUnavailable: anything broader would
// have a video that genuinely has no captions asked about three times, every
// time somebody presses play on it, against the address §8 risk 6 counts.
func isRateLimited(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "429") ||
		strings.Contains(lower, "too many requests") ||
		strings.Contains(lower, "rate limit")
}

// collectSubtitles reads back what yt-dlp wrote. The filenames follow
// "<base>.<lang>.vtt", and there is no reliable way to know in advance which
// languages exist, so the directory is the source of truth.
func collectSubtitles(dir, videoID string, _ bool) []domain.SubtitleTrack {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	var tracks []domain.SubtitleTrack
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".vtt") {
			continue
		}

		// "720p.en.vtt" -> "en"; "720p.en-orig.vtt" -> "en-orig".
		parts := strings.Split(strings.TrimSuffix(name, ".vtt"), ".")
		if len(parts) < 2 {
			continue
		}
		language := parts[len(parts)-1]

		tracks = append(tracks, domain.SubtitleTrack{
			Language: language,
			Label:    subtitleLabel(language),
			Path:     filepath.Join(videoID, name),
			// Set by the caller, which knows which pass produced the file.
		})
	}
	return tracks
}

func subtitleLabel(language string) string {
	switch strings.ToLower(strings.SplitN(language, "-", 2)[0]) {
	case "en":
		return "English"
	case "vi":
		return "Tiếng Việt"
	default:
		return strings.ToUpper(language)
	}
}

// ChannelInfo reads a channel's own metadata by asking yt-dlp for the channel
// URL with no entries at all. `--playlist-items 0` is the cheap way to do it:
// it returns the container's metadata and skips every video in it.
func (d *Downloader) ChannelInfo(ctx context.Context, channelURL string) (domain.ChannelMetadata, error) {
	result, err := run(ctx, newCommand(purposeListing, proxycfg.Listings).
		DumpSingleJSON().
		FlatPlaylist().
		PlaylistItems("0").
		NoWarnings(), channelURL)
	if err != nil {
		return domain.ChannelMetadata{}, fmt.Errorf("channel info %q: %w", channelURL, err)
	}

	var payload struct {
		ID         string `json:"channel_id"`
		Uploader   string `json:"uploader"`
		Channel    string `json:"channel"`
		UploaderID string `json:"uploader_id"`
		Followers  int64  `json:"channel_follower_count"`
		Thumbnails []struct {
			URL string `json:"url"`
			ID  string `json:"id"`
		} `json:"thumbnails"`
	}
	if err := json.Unmarshal([]byte(result.Stdout), &payload); err != nil {
		return domain.ChannelMetadata{}, fmt.Errorf("channel info %q: %w", channelURL, err)
	}

	name := payload.Channel
	if name == "" {
		name = payload.Uploader
	}

	meta := domain.ChannelMetadata{
		ID:              payload.ID,
		Name:            name,
		Handle:          payload.UploaderID,
		SubscriberCount: payload.Followers,
	}

	// yt-dlp labels channel artwork by aspect: "avatar_uncropped" is the round
	// picture, "banner_uncropped" the wide header. Falling back to the widest
	// image for the banner is safe; falling back for the avatar is not, because
	// a wide image in a round frame looks broken.
	for _, t := range payload.Thumbnails {
		switch {
		case strings.HasPrefix(t.ID, "avatar"):
			meta.AvatarURL = t.URL
		case strings.HasPrefix(t.ID, "banner"):
			meta.BannerURL = t.URL
		}
	}
	return meta, nil
}

// saveChannelImage downloads artwork into the media root and returns its path
// relative to that root, or "" if there was nothing to fetch. Artwork is
// optional decoration: a failure here must never fail a scan.
func (d *Downloader) saveChannelImage(ctx context.Context, url, channelID, kind string) string {
	if url == "" {
		return ""
	}

	dir := filepath.Join(d.mediaRoot, "channels", channelID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return ""
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return ""
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return ""
	}

	name := kind + ".jpg"
	if err := writePicture(filepath.Join(dir, name), resp.Body); err != nil {
		return ""
	}
	return filepath.Join("channels", channelID, name)
}

// writePicture replaces a picture and keeps the date of the one it replaces.
// The catalog removes the cache's least recently used files by that date, and
// a scan rewriting a picture nobody looked at is not a use of it.
//
// It is moved into place whole: half a picture still begins as one, so nothing
// that reads it later could tell.
func writePicture(path string, body io.Reader) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = io.Copy(tmp, body)
	if err := errors.Join(err, tmp.Chmod(0o644), tmp.Close()); err != nil {
		return err
	}
	if before, err := os.Stat(path); err == nil {
		if err := os.Chtimes(tmp.Name(), before.ModTime(), before.ModTime()); err != nil {
			return err
		}
	}
	return os.Rename(tmp.Name(), path)
}

// saveThumbnail downloads the best available thumbnail for a video.
// Tries maxresdefault (1920×1080), then sddefault (640×480), then the
// URL passed in (usually hqdefault at 480×360). Cards are ~560 px wide
// and twice that on retina — the larger stills are the difference between
// sharp and soft.
func (d *Downloader) saveThumbnail(ctx context.Context, url, videoID string) string {
	if videoID == "" {
		return ""
	}

	dir := filepath.Join(d.mediaRoot, "thumbnails")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}

	candidates := []string{
		"https://i.ytimg.com/vi/" + videoID + "/maxresdefault.jpg",
		"https://i.ytimg.com/vi/" + videoID + "/sddefault.jpg",
	}
	if url != "" {
		candidates = append(candidates, url)
	}

	for _, u := range candidates {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			continue
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			continue
		}

		err = writePicture(filepath.Join(dir, videoID+".jpg"), resp.Body)
		resp.Body.Close()
		if err != nil {
			continue
		}
		return filepath.Join("thumbnails", videoID+".jpg")
	}
	return ""
}

// SaveThumbnail is the domain adapter.
func (d *Downloader) SaveThumbnail(ctx context.Context, url, videoID string) string {
	return d.saveThumbnail(ctx, url, videoID)
}

// FetchChannelFeed reads a channel's public RSS feed.
//
// YouTube publishes the 15 most recent uploads per channel — enough to cover
// every video a scan brings in, because a scan looks at the most recent N and
// the feed's window contains that. The feed carries exact timestamps and
// accurate view counts, neither of which a flat playlist listing returns.
//
// A failure here is a missed opportunity, not a failed scan: the caller
// continues with whatever the listing already provided.
func (d *Downloader) FetchChannelFeed(ctx context.Context, channelID string) ([]domain.RSSEntry, error) {
	url := "https://www.youtube.com/feeds/videos.xml?channel_id=" + channelID

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("rss fetch %q: %w", channelID, err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("rss fetch %q: %w", channelID, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("rss fetch %q: HTTP %d", channelID, resp.StatusCode)
	}

	var feed rssFeed
	if err := xml.NewDecoder(resp.Body).Decode(&feed); err != nil {
		return nil, fmt.Errorf("rss parse %q: %w", channelID, err)
	}

	entries := make([]domain.RSSEntry, 0, len(feed.Entries))
	for _, e := range feed.Entries {
		if e.VideoID == "" {
			continue
		}
		entry := domain.RSSEntry{
			VideoID:      e.VideoID,
			Title:        e.Title,
			ChannelID:    e.ChannelID,
			ChannelName:  e.Author.Name,
			ThumbnailURL: e.Media.Thumbnail.URL,
		}

		if e.Published != "" {
			if parsed, err := time.Parse(time.RFC3339, e.Published); err == nil {
				entry.PublishedAt = parsed
			}
		}
		if e.Media.Community.Statistics.Views != "" {
			if views, err := strconv.ParseInt(e.Media.Community.Statistics.Views, 10, 64); err == nil {
				entry.ViewCount = views
			}
		}

		entries = append(entries, entry)
	}
	return entries, nil
}

// commentArgs asks for the first max top-level comments, YouTube's top ones,
// and no replies. It names the client too: yt-dlp keeps only the last
// extractor-args given for a site, so newCommand's own is lost beside it.
func commentArgs(client string, max int) string {
	args := fmt.Sprintf("youtube:max_comments=%d,%d,0;comment_sort=top", max, max)
	if client != "" {
		args += ";player_client=" + client
	}
	return args
}

func (d *Downloader) FetchComments(ctx context.Context, videoURL string, max int) ([]domain.YouTubeComment, error) {
	cmd := newCommand(purposeMedia, proxycfg.Comments)
	if max > 0 {
		// yt-dlp cannot carry on from where an earlier run stopped, so a
		// later page reads the first ones again; top-level only keeps each
		// run to one request per twenty.
		cmd = cmd.ExtractorArgs(commentArgs(loadConfig().playerClient, max))
	}
	result, err := run(ctx, cmd.
		SkipDownload().
		WriteComments().
		DumpJSON().
		NoPlaylist().
		NoWarnings(), videoURL)
	if err != nil {
		return nil, fmt.Errorf("fetch comments %q: %w", videoURL, err)
	}

	infos, err := result.GetExtractedInfo()
	if err != nil {
		return nil, err
	}
	if len(infos) == 0 {
		return nil, nil
	}

	raw := infos[0].Comments
	comments := make([]domain.YouTubeComment, 0, len(raw))
	for _, c := range raw {
		yc := domain.YouTubeComment{
			ID:       deref(c.ID),
			ParentID: deref(c.Parent),
			Author:   deref(c.Author),
			AuthorID: deref(c.AuthorID),
			Text:     deref(c.Text),
		}
		if c.Timestamp != nil {
			yc.PublishedAtUnix = int64(*c.Timestamp)
		}
		if c.LikeCount != nil {
			yc.LikeCount = int64(*c.LikeCount)
		}
		if c.IsPinned != nil && *c.IsPinned {
			pinnedBy := deref(c.Author)
			yc.PinnedBy = &pinnedBy
		}
		// "root" means top-level, not a reply.
		if yc.ParentID == "root" {
			yc.ParentID = ""
		}
		comments = append(comments, yc)
	}
	return comments, nil
}

// FetchChannelArtwork downloads the avatar and banner and returns their paths
// under the media root.
func (d *Downloader) FetchChannelArtwork(ctx context.Context, m domain.ChannelMetadata) (avatarPath, bannerPath string) {
	return d.saveChannelImage(ctx, m.AvatarURL, m.ID, "avatar"),
		d.saveChannelImage(ctx, m.BannerURL, m.ID, "banner")
}
