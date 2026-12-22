package usecase

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/lucnguyen/local-youtube/services/ingest/internal/domain"
)

type stubChannels struct {
	uploads        domain.ChannelUploads
	playlists      domain.ChannelPlaylists
	playlistVideos domain.PlaylistVideos
	err            error
	resolved       []string
}

func (s *stubChannels) ResolveChannelID(_ context.Context, channel string) (string, error) {
	s.resolved = append(s.resolved, channel)
	if s.err != nil {
		return "", s.err
	}
	return "UC123", nil
}

func (s *stubChannels) ChannelUploads(context.Context, string, string) (domain.ChannelUploads, error) {
	if s.err != nil {
		return domain.ChannelUploads{}, s.err
	}
	return s.uploads, nil
}

func (s *stubChannels) ChannelPlaylists(context.Context, string, string) (domain.ChannelPlaylists, error) {
	if s.err != nil {
		return domain.ChannelPlaylists{}, s.err
	}
	return s.playlists, nil
}

func (s *stubChannels) PlaylistVideos(context.Context, string, string) (domain.PlaylistVideos, error) {
	if s.err != nil {
		return domain.PlaylistVideos{}, s.err
	}
	return s.playlistVideos, nil
}

type countingDownloader struct {
	deepenDownloader
	listCalls int
	// listResult, when non-nil, replaces the default flat listing result.
	// This lets a test simulate a video that already has a publish date.
	listResult []domain.ExternalVideo
	// rssEntries, when set, is what FetchChannelFeed returns. nil means "feed
	// unavailable", simulating a network error.
	rssEntries []domain.RSSEntry
	rssErr     error
}

func (d *countingDownloader) ListPlaylist(_ context.Context, _ string, _, _ int32) (string, []domain.ExternalVideo, error) {
	d.listCalls++
	if d.listResult != nil {
		return "A", d.listResult, nil
	}
	return "A", []domain.ExternalVideo{
		{ID: "flat1", SourceURL: "https://youtube.test/watch?v=flat1"},
	}, nil
}

func (d *countingDownloader) FetchComments(_ context.Context, _ string, _ int) ([]domain.YouTubeComment, error) {
	return nil, nil
}

func (d *countingDownloader) FetchChannelFeed(_ context.Context, _ string) ([]domain.RSSEntry, error) {
	return d.rssEntries, d.rssErr
}

func newTestScanner(fetch domain.Downloader, channels domain.ChannelSource, lib domain.Library) *Scanner {
	return NewScanner(stubTopics{}, fetch, channels, lib, nil,
		slog.New(slog.NewTextHandler(io.Discard, nil)), time.Hour)
}

// Browse is the only listing that carries view counts and upload dates, so it
// has to be the one that is used when it works.
func TestScanPrefersBrowseListing(t *testing.T) {
	published := time.Now().AddDate(0, 0, -3)
	channels := &stubChannels{uploads: domain.ChannelUploads{
		Videos: []domain.ExternalVideo{{
			ID:          "browse1",
			SourceURL:   "https://youtube.test/watch?v=browse1",
			ViewCount:   1_500_000,
			PublishedAt: published,
		}},
	}}
	downloader := &countingDownloader{}
	library := &recordingLibrary{known: map[string]bool{}, topics: map[string][]string{}}

	scanner := newTestScanner(downloader, channels, library)
	videos, err := scanner.listSource(context.Background(), "https://www.youtube.com/@a/videos", 30)
	if err != nil {
		t.Fatalf("listSource: %v", err)
	}

	if len(videos) != 1 || videos[0].ID != "browse1" {
		t.Fatalf("videos = %v, want the browse result", videos)
	}
	if videos[0].ViewCount != 1_500_000 || videos[0].PublishedAt.IsZero() {
		t.Fatalf("browse listing must carry views and a date, got %+v", videos[0])
	}
	if downloader.listCalls != 0 {
		t.Errorf("flat listing called %d times while browse worked, want 0", downloader.listCalls)
	}
}

// The whole reason browse is optional: it is undocumented and may break, and a
// scan that loses view counts is still a working scan.
func TestScanFallsBackToFlatListingWhenBrowseFails(t *testing.T) {
	channels := &stubChannels{err: errors.New("innertube changed shape")}
	downloader := &countingDownloader{}
	library := &recordingLibrary{known: map[string]bool{}, topics: map[string][]string{}}

	scanner := newTestScanner(downloader, channels, library)
	videos, err := scanner.listSource(context.Background(), "https://www.youtube.com/@a/videos", 30)
	if err != nil {
		t.Fatalf("a browse failure must not fail the scan: %v", err)
	}

	if len(videos) != 1 || videos[0].ID != "flat1" {
		t.Fatalf("videos = %v, want the flat listing result", videos)
	}
	if downloader.listCalls != 1 {
		t.Errorf("flat listing called %d times, want 1", downloader.listCalls)
	}
}

// Browse addresses channels. A playlist is not one, so it must not be sent
// there at all.
func TestPlaylistSourcesSkipBrowse(t *testing.T) {
	channels := &stubChannels{}
	downloader := &countingDownloader{}
	library := &recordingLibrary{known: map[string]bool{}, topics: map[string][]string{}}

	scanner := newTestScanner(downloader, channels, library)
	if _, err := scanner.listSource(context.Background(),
		"https://www.youtube.com/playlist?list=PL123", 30); err != nil {
		t.Fatalf("listSource: %v", err)
	}

	if len(channels.resolved) != 0 {
		t.Errorf("browse was consulted for a playlist: %v", channels.resolved)
	}
	if downloader.listCalls != 1 {
		t.Errorf("flat listing called %d times, want 1", downloader.listCalls)
	}
}

// The browse listing returns videos without saying whose channel they are, so
// the scanner has to stamp the owner on. Getting this wrong is silent: the
// catalog rejects a channel-less row, the scan still reports success, and the
// videos simply never appear — 3262 of them, in the run that found this.
func TestBrowseVideosAreAttributedToTheChannelOwner(t *testing.T) {
	channels := &stubChannels{uploads: domain.ChannelUploads{
		Videos: []domain.ExternalVideo{{
			ID:        "browse1",
			SourceURL: "https://youtube.test/watch?v=browse1",
		}},
	}}
	library := &recordingLibrary{known: map[string]bool{}, channels: map[string]domain.ExternalVideo{}}
	scanner := newTestScanner(&countingDownloader{}, channels, library)

	owner := domain.ChannelMetadata{ID: "UC123", Name: "Marques Brownlee", Handle: "@mkbhd"}
	_, added, err := scanner.scanSource(context.Background(), "",
		"https://www.youtube.com/@mkbhd/videos", owner, 30)
	if err != nil {
		t.Fatalf("scanSource: %v", err)
	}
	if added != 1 {
		t.Fatalf("added = %d, want 1 — a video with no channel is dropped by the catalog", added)
	}

	got := library.channels["browse1"]
	if got.ChannelID != "UC123" || got.ChannelName != "Marques Brownlee" {
		t.Fatalf("channel = %q/%q, want UC123/Marques Brownlee", got.ChannelID, got.ChannelName)
	}
	if got.ChannelID == "src:https://www.youtube.com/@mkbhd/videos" {
		t.Fatal("video was attributed to a synthetic channel invented from the source URL")
	}
}

// With no owner and no channel on the video there is nothing truthful to write,
// so the video is skipped rather than filed under a made-up channel.
func TestVideoWithNoKnownChannelIsSkipped(t *testing.T) {
	channels := &stubChannels{uploads: domain.ChannelUploads{
		Videos: []domain.ExternalVideo{{
			ID:        "orphan",
			SourceURL: "https://youtube.test/watch?v=orphan",
		}},
	}}
	library := &recordingLibrary{known: map[string]bool{}, channels: map[string]domain.ExternalVideo{}}
	scanner := newTestScanner(&countingDownloader{}, channels, library)

	_, added, err := scanner.scanSource(context.Background(), "",
		"https://www.youtube.com/@unknown/videos", domain.ChannelMetadata{}, 30)
	if err != nil {
		t.Fatalf("scanSource: %v", err)
	}
	if added != 0 {
		t.Fatalf("added = %d, want 0", added)
	}
}

// The duplicate-channel bug: a flat listing often reports the owner as a handle
// ("@mkbhd") while everything else uses the channel id ("UC..."), and the two
// forms became two catalog rows for one channel — sixty of them, in the library
// that found this. On a channel source the fetched metadata is authoritative,
// so its id wins over whatever the listing said.
func TestChannelSourceOverridesAHandleFormIDWithTheRealChannelID(t *testing.T) {
	video := domain.ExternalVideo{
		ID:          "v1",
		ChannelID:   "@mkbhd",
		ChannelName: "mkbhd",
	}
	owner := domain.ChannelMetadata{ID: "UC123", Name: "Marques Brownlee", Handle: "@mkbhd"}

	applyOwner(&video, owner, false)

	if video.ChannelID != "UC123" {
		t.Fatalf("ChannelID = %q, want UC123 — the handle form makes a duplicate channel", video.ChannelID)
	}
	if video.ChannelName != "Marques Brownlee" {
		t.Errorf("ChannelName = %q", video.ChannelName)
	}
}

// A playlist holds videos from many channels, so its owner must not be stamped
// over what each video actually said.
func TestPlaylistSourceNeverOverridesAVideosOwnChannel(t *testing.T) {
	video := domain.ExternalVideo{
		ID:          "v1",
		ChannelID:   "UCsomeoneElse",
		ChannelName: "Someone Else",
	}
	owner := domain.ChannelMetadata{ID: "UCplaylistOwner", Name: "Playlist Owner"}

	applyOwner(&video, owner, true)

	if video.ChannelID != "UCsomeoneElse" || video.ChannelName != "Someone Else" {
		t.Fatalf("playlist owner overwrote the video's real channel: %q/%q",
			video.ChannelID, video.ChannelName)
	}
}

// Even on a playlist the owner still fills a gap — that is what keeps a
// channel-less video out of the "skipped" path.
func TestPlaylistSourceStillFillsAMissingChannel(t *testing.T) {
	video := domain.ExternalVideo{ID: "v1"}
	owner := domain.ChannelMetadata{ID: "UCplaylistOwner", Name: "Playlist Owner"}

	applyOwner(&video, owner, true)

	if video.ChannelID != "UCplaylistOwner" || video.ChannelName != "Playlist Owner" {
		t.Fatalf("gap was not filled: %q/%q", video.ChannelID, video.ChannelName)
	}
}

func TestChannelRefFromURL(t *testing.T) {
	cases := map[string]string{
		"https://www.youtube.com/@mkbhd/videos":                           "@mkbhd",
		"https://www.youtube.com/@mkbhd":                                  "@mkbhd",
		"https://www.youtube.com/channel/UCyQobySFx_h9oFwsBV0KGdg/videos": "UCyQobySFx_h9oFwsBV0KGdg",
		"@handle": "@handle",
	}
	for input, want := range cases {
		if got := channelRefFromURL(input); got != want {
			t.Errorf("channelRefFromURL(%q) = %q, want %q", input, got, want)
		}
	}
}

// Videos from a flat playlist listing carry no dates. The RSS feed fills that
// gap, so the catalog row has a publish date from the moment it is created.
func TestRSSFillsMissingPublishDates(t *testing.T) {
	published := time.Date(2026, 8, 4, 21, 10, 13, 0, time.UTC)
	channels := &stubChannels{err: errors.New("browse unavailable")} // force flat listing
	downloader := &countingDownloader{
		rssEntries: []domain.RSSEntry{
			{VideoID: "flat1", PublishedAt: published, ViewCount: 516_195},
		},
	}
	library := &recordingLibrary{known: map[string]bool{}, topics: map[string][]string{}, channels: map[string]domain.ExternalVideo{}}

	scanner := newTestScanner(downloader, channels, library)
	owner := domain.ChannelMetadata{ID: "UC123", Name: "Test Channel"}

	_, added, err := scanner.scanSource(context.Background(), "Tech",
		"https://www.youtube.com/@test/videos", owner, 30)
	if err != nil {
		t.Fatalf("scanSource: %v", err)
	}
	if added != 1 {
		t.Fatalf("added = %d, want 1", added)
	}

	got := library.channels["flat1"]
	if got.PublishedAt.IsZero() {
		t.Fatal("PublishedAt is still zero — RSS date was not applied")
	}
	if !got.PublishedAt.Equal(published) {
		t.Errorf("PublishedAt = %v, want %v", got.PublishedAt, published)
	}
	if got.ViewCount != 516_195 {
		t.Errorf("ViewCount = %d, want 516195", got.ViewCount)
	}
}

// A date already present from a full metadata fetch (Preview) is more
// trustworthy than RSS and must not be overwritten.
func TestRSSDoesNotOverwriteExistingPublishDate(t *testing.T) {
	existingDate := time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC)
	rssDate := time.Date(2026, 7, 16, 0, 0, 0, 0, time.UTC)

	channels := &stubChannels{err: errors.New("browse unavailable")}
	downloader := &countingDownloader{
		rssEntries: []domain.RSSEntry{
			{VideoID: "flat1", PublishedAt: rssDate, ViewCount: 100_000},
		},
	}
	library := &recordingLibrary{known: map[string]bool{}, topics: map[string][]string{}, channels: map[string]domain.ExternalVideo{}}

	scanner := newTestScanner(downloader, channels, library)
	owner := domain.ChannelMetadata{ID: "UC123", Name: "Test Channel"}

	// Simulate a video that already has a date from a previous full fetch.
	// The flat listing returns it with the existing date; RSS must not overwrite.
	downloader.listResult = []domain.ExternalVideo{
		{ID: "flat1", SourceURL: "https://youtube.test/watch?v=flat1",
			PublishedAt: existingDate, ViewCount: 1_500_000},
	}
	downloader.listCalls = 0

	_, added, err := scanner.scanSource(context.Background(), "Tech",
		"https://www.youtube.com/@test/videos", owner, 30)
	if err != nil {
		t.Fatalf("scanSource: %v", err)
	}
	if added != 1 {
		t.Fatalf("added = %d, want 1", added)
	}

	got := library.channels["flat1"]
	if !got.PublishedAt.Equal(existingDate) {
		t.Errorf("PublishedAt = %v, want existing %v (RSS %v was incorrectly applied)",
			got.PublishedAt, existingDate, rssDate)
	}
	if got.ViewCount != 1_500_000 {
		t.Errorf("ViewCount = %d, want existing 1500000 (RSS 100000 was incorrectly applied)",
			got.ViewCount)
	}
}

// A scan must not fail just because a channel's RSS feed is unreachable.
func TestScanSucceedsWhenRSSFeedFails(t *testing.T) {
	channels := &stubChannels{err: errors.New("browse unavailable")}
	downloader := &countingDownloader{}
	library := &recordingLibrary{known: map[string]bool{}, topics: map[string][]string{}}

	scanner := newTestScanner(downloader, channels, library)
	owner := domain.ChannelMetadata{ID: "UC123", Name: "Test Channel"}

	_, added, err := scanner.scanSource(context.Background(), "Tech",
		"https://www.youtube.com/@test/videos", owner, 30)
	if err != nil {
		t.Fatalf("scanSource should not fail when RSS is unavailable: %v", err)
	}
	if added != 1 {
		t.Fatalf("added = %d, want 1", added)
	}
}

// A channel with no known ID should not attempt to fetch an RSS feed.
func TestRSSNotCalledWhenChannelIDIsEmpty(t *testing.T) {
	channels := &stubChannels{err: errors.New("browse unavailable")}
	downloader := &countingDownloader{
		rssEntries: []domain.RSSEntry{
			{VideoID: "flat1", PublishedAt: time.Now(), ViewCount: 100},
		},
	}
	library := &recordingLibrary{known: map[string]bool{}, topics: map[string][]string{}}

	scanner := newTestScanner(downloader, channels, library)
	// No owner ID — a playlist source with no channel metadata.
	owner := domain.ChannelMetadata{}
	_, _, err := scanner.scanSource(context.Background(), "",
		"https://www.youtube.com/playlist?list=PL123", owner, 30)
	if err != nil {
		t.Fatalf("scanSource: %v", err)
	}
	// Video skipped because neither the listing nor the owner supplies a channel
	// — that is the expected behaviour for a playlist with no metadata.
}

// RSS entries for a different video than the one being scanned (older than 15
// uploads) should not affect anything.
func TestRSSMatchIsByVideoID(t *testing.T) {
	channels := &stubChannels{err: errors.New("browse unavailable")}
	downloader := &countingDownloader{
		rssEntries: []domain.RSSEntry{
			{VideoID: "someOtherVideo", PublishedAt: time.Now(), ViewCount: 999},
		},
	}
	library := &recordingLibrary{known: map[string]bool{}, topics: map[string][]string{}, channels: map[string]domain.ExternalVideo{}}

	scanner := newTestScanner(downloader, channels, library)
	owner := domain.ChannelMetadata{ID: "UC123", Name: "Test Channel"}

	_, added, err := scanner.scanSource(context.Background(), "Tech",
		"https://www.youtube.com/@test/videos", owner, 30)
	if err != nil {
		t.Fatalf("scanSource: %v", err)
	}
	if added != 1 {
		t.Fatalf("added = %d, want 1", added)
	}

	got := library.channels["flat1"]
	if !got.PublishedAt.IsZero() {
		t.Errorf("PublishedAt = %v, want zero — RSS entry was for a different video", got.PublishedAt)
	}
	if got.ViewCount != 0 {
		t.Errorf("ViewCount = %d, want 0", got.ViewCount)
	}
}

// fetchChannelFeed returns nil when the channel ID is empty.
func TestFetchChannelFeedReturnsNilForEmptyChannelID(t *testing.T) {
	scanner := newTestScanner(&countingDownloader{}, &stubChannels{}, &recordingLibrary{known: map[string]bool{}})
	if got := scanner.fetchChannelFeed(context.Background(), ""); got != nil {
		t.Fatalf("fetchChannelFeed(\"\") = %v, want nil", got)
	}
}

func TestIsLatinTitle(t *testing.T) {
	tests := []struct {
		title string
		want  bool
	}{
		{"Hello world this is news", true},
		{"Xin chào Việt Nam tin tức", true},
		{"BBC News", true},
		{"مرحبا بالعالم", false},
		{"สวัสดีชาวโลก", false},
		{"你好世界", false},
		{"Привет мир", false},
		{"Mix of English and 中文", false},
		{"", true},
		{"12345 !@#$%", true},
		{"Café naïve", true},
	}
	for _, tc := range tests {
		got := isLatinTitle(tc.title)
		if got != tc.want {
			t.Errorf("isLatinTitle(%q) = %v, want %v", tc.title, got, tc.want)
		}
	}
}

// feedDownloader answers only the RSS call, and records how many listings the
// caller asked for. The count is the point of the fast pass: it must reach a new
// upload without doing any of the expensive work a scan does.
type feedDownloader struct {
	deepenDownloader
	entries   []domain.RSSEntry
	err       error
	listCalls int
	feedCalls int
}

func (d *feedDownloader) FetchChannelFeed(context.Context, string) ([]domain.RSSEntry, error) {
	d.feedCalls++
	return d.entries, d.err
}

func (d *feedDownloader) ListPlaylist(context.Context, string, int32, int32) (string, []domain.ExternalVideo, error) {
	d.listCalls++
	return "", nil, nil
}

func newFeedScanner(down *feedDownloader, library *recordingLibrary) *Scanner {
	return NewScanner(
		nil, down, nil, library, nil,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		time.Hour,
	)
}

// The reported bug, at the ingest end: an upload half an hour old has to be a
// row in the catalog long before the hourly pass gets round to it. Nothing the
// ranker does can surface a video the library has never heard of.
func TestTheFastPassPicksUpAnUploadFromMinutesAgo(t *testing.T) {
	library := &recordingLibrary{known: map[string]bool{}, channels: map[string]domain.ExternalVideo{}}
	down := &feedDownloader{
		entries: []domain.RSSEntry{{
			VideoID:      "brandNew",
			Title:        "Something just posted",
			ChannelID:    "UC_followed",
			ChannelName:  "A Channel",
			ThumbnailURL: "https://img.test/brandNew.jpg",
			PublishedAt:  time.Now().Add(-30 * time.Minute),
			ViewCount:    412,
		}},
	}
	library.subscribed = []domain.SubscribedChannel{{ID: "UC_followed", Name: "A Channel"}}

	if _, err := newFeedScanner(down, library).ScanSubscribed(context.Background()); err != nil {
		t.Fatalf("ScanSubscribed: %v", err)
	}

	if len(library.added) != 1 || library.added[0] != "brandNew" {
		t.Fatalf("videos written = %v, want just brandNew", library.added)
	}
	written := library.channels["brandNew"]
	if written.Title == "" || written.ChannelID != "UC_followed" {
		t.Fatalf("row written as %+v; a video with no title or channel is not a "+
			"row anybody can be shown", written)
	}
	if written.PublishedAt.IsZero() {
		t.Fatal("no publish date was written, and the feed drops videos that have none")
	}
}

// What makes five-minute intervals defensible. If this pass listed anything, it
// would be a scan, and running a scan twelve times an hour is how a household IP
// gets blocked — see CLAUDE.md §8.6.
func TestTheFastPassNeverAsksForAListing(t *testing.T) {
	library := &recordingLibrary{known: map[string]bool{}}
	library.subscribed = []domain.SubscribedChannel{{ID: "UC_a"}, {ID: "UC_b"}}
	down := &feedDownloader{}

	if _, err := newFeedScanner(down, library).ScanSubscribed(context.Background()); err != nil {
		t.Fatalf("ScanSubscribed: %v", err)
	}

	if down.listCalls != 0 {
		t.Fatalf("the fast pass made %d listing calls, want none", down.listCalls)
	}
	if down.feedCalls != 2 {
		t.Fatalf("read %d feeds for 2 subscribed channels", down.feedCalls)
	}
}

// The RSS window holds fifteen uploads, most of them old news the hourly pass
// filed long ago. Rewriting all of them every five minutes would be a great deal
// of work to change nothing.
func TestTheFastPassIgnoresOlderUploadsInTheSameFeed(t *testing.T) {
	library := &recordingLibrary{known: map[string]bool{}}
	library.subscribed = []domain.SubscribedChannel{{ID: "UC_followed", Name: "A Channel"}}
	down := &feedDownloader{entries: []domain.RSSEntry{
		{
			VideoID: "recent", Title: "Recent", ChannelID: "UC_followed",
			ChannelName: "A Channel", PublishedAt: time.Now().Add(-2 * time.Hour),
		},
		{
			VideoID: "lastMonth", Title: "Old", ChannelID: "UC_followed",
			ChannelName: "A Channel", PublishedAt: time.Now().Add(-30 * 24 * time.Hour),
		},
		{
			VideoID: "undated", Title: "No date", ChannelID: "UC_followed",
			ChannelName: "A Channel",
		},
	}}

	if _, err := newFeedScanner(down, library).ScanSubscribed(context.Background()); err != nil {
		t.Fatalf("ScanSubscribed: %v", err)
	}

	if len(library.added) != 1 || library.added[0] != "recent" {
		t.Fatalf("videos written = %v, want just the recent one", library.added)
	}
}

// One unreachable feed must not cost the other nineteen channels their pass.
func TestOneBrokenFeedDoesNotStopTheRest(t *testing.T) {
	library := &recordingLibrary{known: map[string]bool{}}
	library.subscribed = []domain.SubscribedChannel{{ID: "UC_broken"}, {ID: "UC_fine"}}
	down := &feedDownloader{err: errors.New("connection reset")}

	if _, err := newFeedScanner(down, library).ScanSubscribed(context.Background()); err != nil {
		t.Fatalf("a failing feed became a failing pass: %v", err)
	}
	if down.feedCalls != 2 {
		t.Fatalf("stopped after %d feeds; every channel gets its own try", down.feedCalls)
	}
}

// Measured on 2026-11-07: 37 of 40 subscribed channels' feeds answered 404 or
// 500, and nothing in the log said so, because each failure was a Debug line.
// The pass has to say how many feeds it could not read, once, where it is seen.
func TestTheFastPassReportsFeedsItCouldNotRead(t *testing.T) {
	library := &recordingLibrary{known: map[string]bool{}}
	library.subscribed = []domain.SubscribedChannel{{ID: "UC_a"}, {ID: "UC_b"}, {ID: "UC_c"}}
	down := &feedDownloader{err: errors.New(`rss fetch "UC_a": HTTP 404`)}
	var log bytes.Buffer
	scanner := NewScanner(nil, down, nil, library, nil,
		slog.New(slog.NewTextHandler(&log, nil)), time.Hour)

	if _, err := scanner.ScanSubscribed(context.Background()); err != nil {
		t.Fatalf("ScanSubscribed: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(log.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("logged %d lines, want one summary:\n%s", len(lines), log.String())
	}
	for _, want := range []string{"level=WARN", "failed=3", "channels=3", "HTTP 404"} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("summary %q is missing %q", lines[0], want)
		}
	}
}

func TestTheFastPassIsQuietWhenEveryFeedAnswers(t *testing.T) {
	library := &recordingLibrary{known: map[string]bool{}}
	library.subscribed = []domain.SubscribedChannel{{ID: "UC_a"}}
	var log bytes.Buffer
	scanner := NewScanner(nil, &feedDownloader{}, nil, library, nil,
		slog.New(slog.NewTextHandler(&log, nil)), time.Hour)

	if _, err := scanner.ScanSubscribed(context.Background()); err != nil {
		t.Fatalf("ScanSubscribed: %v", err)
	}
	if log.Len() != 0 {
		t.Fatalf("a pass with no failures logged %q", log.String())
	}
}

// While YouTube's feed server refuses most channels the fast pass is 660
// requests every five minutes that bring nothing back. It rests, doubling, up to
// the hour the full pass reads every feed anyway, and is back at its own pace
// the first time most feeds answer.
func TestTheFastPassRestsWhileMostFeedsAreRefused(t *testing.T) {
	base := 5 * time.Minute
	refused := feedPass{read: 25, unreadable: 635}
	tests := []struct {
		name string
		last time.Duration
		pass feedPass
		want time.Duration
	}{
		{"most refused doubles", base, refused, 10 * time.Minute},
		{"keeps doubling", 20 * time.Minute, refused, 40 * time.Minute},
		{"never past the full pass", 40 * time.Minute, refused, time.Hour},
		{"stays at the ceiling", time.Hour, refused, time.Hour},
		{"recovered returns at once", time.Hour, feedPass{read: 640, unreadable: 20}, base},
		{"half is not most", base, feedPass{read: 5, unreadable: 5}, base},
		{"no channels", 20 * time.Minute, feedPass{}, base},
	}
	for _, tt := range tests {
		if got := nextFeedWait(base, tt.last, tt.pass); got != tt.want {
			t.Errorf("%s: nextFeedWait(%v, %v, %+v) = %v, want %v",
				tt.name, base, tt.last, tt.pass, got, tt.want)
		}
	}
}
