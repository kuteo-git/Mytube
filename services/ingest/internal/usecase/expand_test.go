package usecase

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/lucnguyen/local-youtube/services/ingest/internal/domain"
)

type recordingLibrary struct {
	added  []string
	known  map[string]bool
	topics map[string][]string // videoID -> topics written
	// channels records the whole video as written, so a test can assert which
	// channel it was attributed to.
	channels map[string]domain.ExternalVideo
	// missingTopics is what ListVideosNeedingBackfill hands back, so a backfill
	// test can control exactly which videos a pass sees.
	missingTopics []domain.VideoRef
	// subscribed is what ListSubscribedChannels hands back.
	subscribed      []domain.SubscribedChannel
	uncheckedShorts []string
	staleLive       []string
	shortAnswers    map[string]bool
	// What the account pass wrote on each member's behalf.
	subscribedBy []struct{ userID, channelID string }
	liked        []struct{ userID, videoID string }
	watchLater   []struct {
		userID   string
		videoIDs []string
		complete bool
	}
	playlists            map[string]string
	stalePlaylists       []domain.StalePlaylist
	staleLimit           int32
	unreadPlaylists      []domain.StalePlaylist
	unreadLimit          int32
	unavailablePlaylists []string
	pruned               []struct {
		userID string
		keep   []string
	}
	playlistItems []struct {
		playlistID, userID string
		videoIDs           []string
		complete           bool
	}
}

func (r *recordingLibrary) FindBySourceURL(_ context.Context, url string) (string, bool, error) {
	if !r.known[url] {
		return "", false, nil
	}
	return url[strings.LastIndex(url, "=")+1:], true, nil
}
func (r *recordingLibrary) UpsertChannel(context.Context, domain.ExternalVideo) error { return nil }
func (r *recordingLibrary) UpsertVideo(_ context.Context, v domain.ExternalVideo, _ string) error {
	r.added = append(r.added, v.ID)
	if r.topics != nil {
		r.topics[v.ID] = v.Topics
	}
	if r.channels != nil {
		r.channels[v.ID] = v
	}
	return nil
}
func (r *recordingLibrary) SetMediaState(context.Context, string, string, string, int64, []domain.SubtitleTrack) error {
	return nil
}
func (r *recordingLibrary) SourceURLFor(context.Context, string) (string, error) { return "", nil }
func (r *recordingLibrary) UpsertChannelArtwork(context.Context, domain.ChannelMetadata, string, string) error {
	return nil
}
func (r *recordingLibrary) ListSubscribedChannels(context.Context) ([]domain.SubscribedChannel, error) {
	return r.subscribed, nil
}
func (r *recordingLibrary) ListVideosNeedingBackfill(context.Context, int32) ([]domain.VideoRef, error) {
	return r.missingTopics, nil
}

type stubCursors struct{ offsets map[string]int32 }

func (s *stubCursors) NextOffset(_ context.Context, url string) (int32, error) {
	return s.offsets[url], nil
}
func (s *stubCursors) AdvanceOffset(_ context.Context, url string, by int32) error {
	s.offsets[url] += by
	return nil
}

type stubTopics struct{}

func (stubTopics) Load(context.Context) (domain.TopicConfig, error) {
	return domain.TopicConfig{
		Topics: []domain.Topic{{
			Name:    "Tech",
			Sources: []string{"https://youtube.test/@a/videos"},
		}},
		PerSourceLimit: 2,
	}, nil
}

type deepenDownloader struct {
	offsetsAsked []int32
	previewByURL map[string]domain.ExternalVideo
	previewCalls []string
	// Set if anything asks this downloader to search upstream. Expansion no
	// longer may; the field is here so a test can say so rather than assume it.
	searched bool
}

// Search still exists on the port — the viewer's own search box uses it — but
// expansion must never reach it.
func (d *deepenDownloader) SearchChannel(context.Context, string, string, int32) ([]domain.ExternalVideo, error) {
	return nil, nil
}

func (d *deepenDownloader) Search(context.Context, string, int32, domain.UploadWindow) ([]domain.ExternalVideo, error) {
	d.searched = true
	return nil, nil
}
func (d *deepenDownloader) Preview(_ context.Context, url string) (domain.ExternalVideo, error) {
	d.previewCalls = append(d.previewCalls, url)
	return d.previewByURL[url], nil
}
func (d *deepenDownloader) ListPlaylist(_ context.Context, _ string, offset, _ int32) (string, []domain.ExternalVideo, error) {
	d.offsetsAsked = append(d.offsetsAsked, offset)
	return "A", []domain.ExternalVideo{
		{ID: "deep1", SourceURL: "https://youtube.test/watch?v=deep1"},
		{ID: "deep2", SourceURL: "https://youtube.test/watch?v=deep2"},
	}, nil
}
func (d *deepenDownloader) ResolveStream(context.Context, string) (domain.StreamLocation, error) {
	return domain.StreamLocation{}, nil
}
func (d *deepenDownloader) FetchSubtitles(context.Context, string, string, int32) ([]domain.SubtitleTrack, bool) {
	return nil, false
}
func (d *deepenDownloader) Download(context.Context, string, string, int32, func(domain.Progress)) (domain.DownloadResult, error) {
	return domain.DownloadResult{}, nil
}

// Live is refused as a download and resolved by its own path; nothing in
// these tests goes near it, and "not broadcasting" is the honest stub.
func (d *deepenDownloader) ResolveLive(context.Context, string, int32) (domain.LiveStream, error) {
	return domain.LiveStream{}, nil
}

func (d *deepenDownloader) ChannelInfo(context.Context, string) (domain.ChannelMetadata, error) {
	return domain.ChannelMetadata{}, nil
}
func (d *deepenDownloader) FetchChannelArtwork(context.Context, domain.ChannelMetadata) (string, string) {
	return "", ""
}

func (d *deepenDownloader) SaveThumbnail(ctx context.Context, url, videoID string) string { return "" }

func (d *deepenDownloader) FetchComments(_ context.Context, _ string, _ int) ([]domain.YouTubeComment, error) {
	return nil, nil
}

func (d *deepenDownloader) FetchChannelFeed(context.Context, string) ([]domain.RSSEntry, error) {
	return nil, nil
}

type failingRelated struct{}

func (failingRelated) Related(context.Context, string, string) (domain.RelatedPage, error) {
	return domain.RelatedPage{}, errors.New("innertube is down")
}

func newExpander(d domain.Downloader, related domain.RelatedSource, lib domain.Library, cursors domain.CursorStore) *Expander {
	return NewExpander(d, related, lib, stubTopics{}, cursors,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
}

// Deepening comes first because it draws only on sources the user curated.
func TestExpandDeepensCuratedSourcesBeforeAnythingElse(t *testing.T) {
	downloader := &deepenDownloader{}
	library := &recordingLibrary{known: map[string]bool{}}
	cursors := &stubCursors{offsets: map[string]int32{"https://youtube.test/@a/videos": 40}}

	expander := newExpander(downloader, failingRelated{}, library, cursors)

	added, err := expander.Expand(context.Background(), "Tech", nil)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if added != 2 {
		t.Fatalf("added = %d, want 2", added)
	}
	if len(downloader.offsetsAsked) != 1 || downloader.offsetsAsked[0] != 40 {
		t.Fatalf("offsets asked = %v, want [40] — the cursor must advance past what was already scanned", downloader.offsetsAsked)
	}
	if cursors.offsets["https://youtube.test/@a/videos"] != 42 {
		t.Errorf("cursor = %d, want 42", cursors.offsets["https://youtube.test/@a/videos"])
	}
}

// The whole point of layering: InnerTube can vanish without taking the feed
// with it.
func TestExpandSurvivesRelatedSourceFailure(t *testing.T) {
	library := &recordingLibrary{known: map[string]bool{}}
	expander := newExpander(&deepenDownloader{}, failingRelated{}, library,
		&stubCursors{offsets: map[string]int32{}})

	if _, err := expander.Expand(context.Background(), "Tech", []string{"seed1"}); err != nil {
		t.Fatalf("a failing related source must not fail the expansion: %v", err)
	}
}

// Videos already in the library must not be written again.
func TestExpandSkipsVideosAlreadyPresent(t *testing.T) {
	library := &recordingLibrary{known: map[string]bool{
		"https://youtube.test/watch?v=deep1": true,
	}}
	expander := newExpander(&deepenDownloader{}, failingRelated{}, library,
		&stubCursors{offsets: map[string]int32{}})

	added, err := expander.Expand(context.Background(), "Tech", nil)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if added != 1 {
		t.Fatalf("added = %d, want 1", added)
	}
	if len(library.added) != 1 || library.added[0] != "deep2" {
		t.Fatalf("added %v, want [deep2]", library.added)
	}
}

// Expansion must stay cheap: it walks flat listings only and never pays for a
// full per-video metadata fetch. The category that fills in a video's topic
// arrives later, free, from the Preview that EnsureVideo or the download worker
// already performs — see CLAUDE.md §7.
func TestExpandNeverFetchesFullMetadata(t *testing.T) {
	downloader := &deepenDownloader{}
	library := &recordingLibrary{known: map[string]bool{}, topics: map[string][]string{}}
	expander := newExpander(downloader, failingRelated{}, library, &stubCursors{offsets: map[string]int32{}})

	if _, err := expander.Expand(context.Background(), "Tech", nil); err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(downloader.previewCalls) != 0 {
		t.Fatalf("Preview called %d times during expansion, want 0: %v",
			len(downloader.previewCalls), downloader.previewCalls)
	}
}

// deepen files videos under the curated source's topic; that is the one place
// a topic is known without asking YouTube anything.
func TestExpandFilesDeepenedVideosUnderTheCuratedTopic(t *testing.T) {
	library := &recordingLibrary{known: map[string]bool{}, topics: map[string][]string{}}
	expander := newExpander(&deepenDownloader{}, failingRelated{}, library,
		&stubCursors{offsets: map[string]int32{}})

	if _, err := expander.Expand(context.Background(), "Tech", nil); err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if got := library.topics["deep1"]; len(got) != 1 || got[0] != "Tech" {
		t.Fatalf("topics = %v, want [Tech]", got)
	}
}

// The Short probe reads and writes through the library like everything else;
// these two keep the double satisfying the port. Recorded rather than ignored so
// a test can assert what was written.
func (l *recordingLibrary) ListUncheckedShorts(context.Context, int32) ([]string, error) {
	return l.uncheckedShorts, nil
}

func (l *recordingLibrary) ListStaleLive(context.Context, int32) ([]string, error) {
	return l.staleLive, nil
}

func (l *recordingLibrary) SetShort(_ context.Context, videoID string, isShort bool) error {
	if l.shortAnswers == nil {
		l.shortAnswers = map[string]bool{}
	}
	l.shortAnswers[videoID] = isShort
	return nil
}

// floodingRelated returns a great many videos from one channel.
type floodingRelated struct{ n int }

func (f floodingRelated) Related(context.Context, string, string) (domain.RelatedPage, error) {
	var out []domain.ExternalVideo
	for i := 0; i < f.n; i++ {
		id := fmt.Sprintf("flood%d", i)
		out = append(out, domain.ExternalVideo{
			ID:        id,
			ChannelID: "ch_flood",
			SourceURL: "https://youtube.test/watch?v=" + id,
		})
	}
	return domain.RelatedPage{Videos: out}, nil
}

// Expansion may widen the library; it may not adopt a channel.
//
// Measured before the cap: one uninvited channel holding 60 videos here,
// another 31, another 25 — none subscribed, none in a language this household
// watches. A pass that finds a rich seam took forty from one place and the next
// pass took the next forty.
func TestExpandWillNotImportAWholeChannel(t *testing.T) {
	library := &recordingLibrary{known: map[string]bool{}}
	expander := newExpander(&deepenDownloader{}, floodingRelated{n: 40}, library,
		&stubCursors{offsets: map[string]int32{}})

	if _, err := expander.Expand(context.Background(), "", []string{"seed1"}); err != nil {
		t.Fatalf("Expand: %v", err)
	}

	fromFlood := 0
	for _, id := range library.added {
		if strings.HasPrefix(id, "flood") {
			fromFlood++
		}
	}
	if fromFlood > maxExpandPerChannel {
		t.Errorf("took %d videos from one channel in a single pass, want at most %d",
			fromFlood, maxExpandPerChannel)
	}
	if fromFlood == 0 {
		t.Error("the cap swallowed the channel entirely; expansion is meant to widen the library")
	}
}

// The search layer is gone, and nothing may quietly bring it back.
//
// topics.yaml opens by calling itself the only content source in the system,
// and by the time this was measured the library held 708 channels against 87
// subscribed and 6 curated sources. Expansion fires with the topic chip the
// viewer is looking at, so a thinly-stocked topic sent its own name to YouTube
// search and stored whatever came back.
func TestExpandNeverSearchesUpstream(t *testing.T) {
	downloader := &deepenDownloader{}
	library := &recordingLibrary{known: map[string]bool{}}
	expander := newExpander(downloader, failingRelated{}, library,
		&stubCursors{offsets: map[string]int32{}})

	if _, err := expander.Expand(context.Background(), "Music", nil); err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if downloader.searched {
		t.Error("expansion searched YouTube for a topic name")
	}
}

func (r *recordingLibrary) SetSubscription(_ context.Context, userID, channelID string, _ bool) error {
	r.subscribedBy = append(r.subscribedBy, struct{ userID, channelID string }{userID, channelID})
	return nil
}

func (r *recordingLibrary) SetLiked(_ context.Context, userID, videoID string) error {
	r.liked = append(r.liked, struct{ userID, videoID string }{userID, videoID})
	return nil
}

func (r *recordingLibrary) UpsertPlaylist(_ context.Context, userID, sourceURL, title string) (string, error) {
	if r.playlists == nil {
		r.playlists = map[string]string{}
	}
	id := "pl_" + userID + "_" + sourceURL
	r.playlists[id] = title
	return id, nil
}

func (r *recordingLibrary) ImportWatchLater(_ context.Context, userID string, videoIDs []string, complete bool) error {
	r.watchLater = append(r.watchLater, struct {
		userID   string
		videoIDs []string
		complete bool
	}{userID, videoIDs, complete})
	return nil
}

func (r *recordingLibrary) ImportPlaylistItems(_ context.Context, playlistID, userID string, videoIDs []string, complete bool) error {
	r.playlistItems = append(r.playlistItems, struct {
		playlistID, userID string
		videoIDs           []string
		complete           bool
	}{playlistID, userID, videoIDs, complete})
	return nil
}

// The never-read ones. The fake keeps one list and splits it by whether the
// test put anything in stalePlaylists, which is enough for the callers here.
func (r *recordingLibrary) MarkPlaylistUnavailable(_ context.Context, playlistID, userID string) error {
	r.unavailablePlaylists = append(r.unavailablePlaylists, playlistID)
	return nil
}

func (r *recordingLibrary) ListUnreadPlaylists(_ context.Context, limit int32) ([]domain.StalePlaylist, error) {
	r.unreadLimit = limit
	if limit > 0 && int(limit) < len(r.unreadPlaylists) {
		return r.unreadPlaylists[:limit], nil
	}
	return r.unreadPlaylists, nil
}

// Honours the limit, as the real server does: catalog clamps it and returns at
// most that many. A fake that ignored it would let a test pass while the caller
// asked for everything.
func (r *recordingLibrary) PruneImportedPlaylists(_ context.Context, userID string, keep []string) error {
	r.pruned = append(r.pruned, struct {
		userID string
		keep   []string
	}{userID, keep})
	return nil
}

func (r *recordingLibrary) ListStalePlaylists(_ context.Context, limit int32) ([]domain.StalePlaylist, error) {
	r.staleLimit = limit
	if limit > 0 && int(limit) < len(r.stalePlaylists) {
		return r.stalePlaylists[:limit], nil
	}
	return r.stalePlaylists, nil
}

// A speaker's queue of suggestions: each row written once from what the panel
// said, the ones already here answered with their id, and none skipped for
// sharing a channel, because every one of them is about to be played.
func TestAddRelatedWritesEachSuggestionOnce(t *testing.T) {
	library := &recordingLibrary{
		known:    map[string]bool{"https://youtube.test/watch?v=held": true},
		channels: map[string]domain.ExternalVideo{},
	}
	expander := newExpander(&deepenDownloader{}, failingRelated{}, library, &stubCursors{})

	ids := expander.AddRelated(t.Context(), []domain.ExternalVideo{
		{ID: "ep2", ChannelID: "ch", Title: "Tập 2", SourceURL: "https://youtube.test/watch?v=ep2"},
		{ID: "held", ChannelID: "ch", SourceURL: "https://youtube.test/watch?v=held"},
		{ID: "ep3", ChannelID: "ch", SourceURL: "https://youtube.test/watch?v=ep3"},
		{ID: "ep4", ChannelID: "ch", SourceURL: "https://youtube.test/watch?v=ep4"},
		{ID: "ep5", ChannelID: "ch", SourceURL: "https://youtube.test/watch?v=ep5"},
		{ID: "nowhere", ChannelID: "ch"},
	})

	if got := strings.Join(ids, ","); got != "ep2,held,ep3,ep4,ep5" {
		t.Errorf("ids = %s, want every row with an address, in order", got)
	}
	if got := strings.Join(library.added, ","); got != "ep2,ep3,ep4,ep5" {
		t.Errorf("written = %s, want the four the catalogue lacked", got)
	}
	if v := library.channels["ep2"]; v.Title != "Tập 2" || v.DiscoveredVia != viaRelated {
		t.Errorf("ep2 written as %+v, want its title and RELATED", v)
	}
}
