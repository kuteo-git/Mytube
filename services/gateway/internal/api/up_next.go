package api

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"connectrpc.com/connect"
	"golang.org/x/sync/errgroup"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	ingestv1 "github.com/lucnguyen/local-youtube/gen/go/ingest/v1"
)

// Up next is what YouTube shows beside the video, not a ranking of this disk.
//
// The library ranker answered a drama's first episode with whatever the
// household had half watched: a CEO documentary, a PS5 jailbreak, MixiGaming.
// YouTube's own panel answered the same video with its second episode first,
// three times out of three, and the rest in the same genre. So the panel is
// the answer, read through ingest; the ranker stays for a channel's own list
// ("from this channel") and for when YouTube says nothing.
//
// A page token from this path carries relatedTokenPrefix, so a later page is
// asked of YouTube again and never of the ranker, whose tokens are offsets.

const (
	relatedTokenPrefix = "yt."
	// How long a page of the panel is kept. The panel moves slowly, and the
	// same video is asked about by the rail, autoplay's next and a speaker's
	// queue within minutes of each other.
	relatedCacheTTL = 6 * time.Hour
	// Pages kept at once, and suggestion rows kept for a speaker's queue.
	relatedCachePages = 512
	relatedCacheRows  = 4096
	// Watched this far, a suggestion goes to the end of the page.
	watchedThrough = 0.9
)

// relatedCache keeps pages of the panel, and every row it has served by id: a
// speaker's queue names suggestions by id alone, and the row is what lets them
// be written into the catalogue without fetching each again.
type relatedCache struct {
	mu        sync.Mutex
	now       func() time.Time
	pages     map[string]relatedEntry
	pageOrder []string
	rows      map[string]*ingestv1.ExternalVideo
	rowOrder  []string
}

type relatedEntry struct {
	videos []*ingestv1.ExternalVideo
	next   string
	at     time.Time
}

func newRelatedCache(now func() time.Time) *relatedCache {
	return &relatedCache{
		now:   now,
		pages: map[string]relatedEntry{},
		rows:  map[string]*ingestv1.ExternalVideo{},
	}
}

func (c *relatedCache) page(key string) (relatedEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.pages[key]
	if !ok || c.now().Sub(entry.at) > relatedCacheTTL {
		return relatedEntry{}, false
	}
	return entry, true
}

func (c *relatedCache) keep(key string, videos []*ingestv1.ExternalVideo, next string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, held := c.pages[key]; !held {
		c.pageOrder = append(c.pageOrder, key)
	}
	c.pages[key] = relatedEntry{videos: videos, next: next, at: c.now()}
	for len(c.pageOrder) > relatedCachePages {
		delete(c.pages, c.pageOrder[0])
		c.pageOrder = c.pageOrder[1:]
	}
	for _, v := range videos {
		if _, held := c.rows[v.GetId()]; !held {
			c.rowOrder = append(c.rowOrder, v.GetId())
		}
		c.rows[v.GetId()] = v
	}
	for len(c.rowOrder) > relatedCacheRows {
		delete(c.rows, c.rowOrder[0])
		c.rowOrder = c.rowOrder[1:]
	}
}

func (c *relatedCache) row(id string) (*ingestv1.ExternalVideo, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.rows[id]
	return v, ok
}

func (g *Gateway) handleUpNext(w http.ResponseWriter, r *http.Request) {
	if key, ok := plexKeyOf(r.PathValue("id")); ok && g.films() != nil {
		g.upNextFilm(w, r, key)
		return
	}
	token := r.URL.Query().Get("pageToken")
	fromYouTube := r.URL.Query().Get("channel") == "" &&
		(token == "" || strings.HasPrefix(token, relatedTokenPrefix))
	if fromYouTube {
		if g.upNextFromYouTube(w, r, strings.TrimPrefix(token, relatedTokenPrefix)) {
			return
		}
		if token != "" {
			// A later page YouTube would not give: the list ends here. The
			// ranker's first page now would repeat rows already shown.
			writeJSON(w, http.StatusOK, feedResponse{Videos: []videoDTO{}})
			return
		}
	}
	g.upNextFromLibrary(w, r)
}

// upNextFromYouTube writes one page of the panel and says whether it did. It
// does not when YouTube fails or has nothing for the first page, so the caller
// can answer from the library instead of with an empty rail.
func (g *Gateway) upNextFromYouTube(w http.ResponseWriter, r *http.Request, token string) bool {
	ctx := r.Context()
	userID := g.userID(r)
	current := r.PathValue("id")

	page, err := g.relatedPage(ctx, current, token)
	if err != nil {
		g.logger.Warn("related videos", "video", current, "error", err)
		return false
	}
	if len(page.videos) == 0 && token == "" {
		return false
	}

	upstream := make([]*ingestv1.ExternalVideo, 0, len(page.videos))
	seen := map[string]bool{current: true}
	for _, v := range page.videos {
		if seen[v.GetId()] {
			continue
		}
		seen[v.GetId()] = true
		upstream = append(upstream, v)
	}

	held := g.catalogued(ctx, userID, upstream)
	rows := make([]upNextRow, 0, len(upstream))
	for _, v := range upstream {
		row := upNextRow{id: v.GetId(), title: v.GetTitle(), channelID: v.GetChannelId(), channelName: v.GetChannelName()}
		if c, ok := held[v.GetId()]; ok {
			state := c.GetUserState()
			if state.GetReaction() == catalogv1.Reaction_REACTION_DISLIKE {
				continue
			}
			row.watched = state.GetWatchProgress() >= watchedThrough
		}
		rows = append(rows, row)
	}

	rows = watchedLast(rows)
	if token == "" {
		if c, err := g.catalog.GetVideo(ctx, connect.NewRequest(&catalogv1.GetVideoRequest{
			VideoId: current, UserId: userID,
		})); err == nil {
			video := c.Msg.GetVideo()
			rows = nextEpisodeFirst(upNextRow{
				title: video.GetTitle(), channelID: video.GetChannel().GetId(), channelName: video.GetChannel().GetName(),
			}, rows)
		}
	}

	byID := make(map[string]*ingestv1.ExternalVideo, len(upstream))
	for _, v := range upstream {
		byID[v.GetId()] = v
	}
	out := make([]videoDTO, 0, len(rows))
	for _, row := range rows {
		if c, ok := held[row.id]; ok {
			out = append(out, toVideoDTO(c))
		} else {
			out = append(out, upstreamVideoDTO(byID[row.id]))
		}
	}

	next := ""
	if page.next != "" {
		next = relatedTokenPrefix + page.next
	}
	writeJSON(w, http.StatusOK, feedResponse{Videos: out, NextPageToken: next})
	return true
}

func (g *Gateway) relatedPage(ctx context.Context, videoID, token string) (relatedEntry, error) {
	key := videoID + "\x00" + token
	if entry, ok := g.related.page(key); ok {
		return entry, nil
	}
	resp, err := g.ingest.RelatedVideos(ctx, connect.NewRequest(&ingestv1.RelatedVideosRequest{
		VideoId: videoID, PageToken: token,
	}))
	if err != nil {
		return relatedEntry{}, err
	}
	videos, next := resp.Msg.GetVideos(), resp.Msg.GetNextPageToken()
	// An empty first page is not kept: it is the answer most likely to be a
	// passing refusal, and keeping it would hold the rail on the ranker's
	// answer for six hours.
	if len(videos) > 0 {
		g.related.keep(key, videos, next)
	}
	return relatedEntry{videos: videos, next: next}, nil
}

// catalogued returns the rows the catalogue holds, with this profile's state.
// A failure answers with none: every row is then drawn as a suggestion, which
// still plays, rather than the rail failing over a question about progress.
func (g *Gateway) catalogued(ctx context.Context, userID string, videos []*ingestv1.ExternalVideo) map[string]*catalogv1.Video {
	held := map[string]*catalogv1.Video{}
	if len(videos) == 0 {
		return held
	}
	ids := make([]string, 0, len(videos))
	for _, v := range videos {
		ids = append(ids, v.GetId())
	}
	resp, err := g.catalog.BatchGetVideos(ctx, connect.NewRequest(&catalogv1.BatchGetVideosRequest{
		VideoIds: ids, UserId: userID,
	}))
	if err != nil {
		g.logger.Warn("up next catalogue lookup", "error", err)
		return held
	}
	for _, v := range resp.Msg.GetVideos() {
		held[v.GetId()] = v
	}
	return held
}

// upstreamVideoDTO is a suggestion the catalogue does not hold, in the shape
// every video has. inLibrary false and the address are what make it openable:
// a client writes it into the catalogue (POST /api/videos/external) first.
func upstreamVideoDTO(v *ingestv1.ExternalVideo) videoDTO {
	return videoDTO{
		ID:              v.GetId(),
		Title:           v.GetTitle(),
		Channel:         channelDTO{ID: v.GetChannelId(), Name: v.GetChannelName()},
		DurationSeconds: v.GetDurationSeconds(),
		ViewCount:       v.GetViewCount(),
		PublishedAt:     publishedAtString(v.GetPublishedAt()),
		ThumbnailPath:   v.GetThumbnailUrl(),
		Hashtags:        []string{},
		Topics:          []string{},
		Subtitles:       []subtitleDTO{},
		MediaState:      "ABSENT",
		SourceURL:       v.GetSourceUrl(),
		InLibrary:       false,
	}
}

// How long a cast waits for its songs of several channels, read off YouTube
// one by one: past it the speaker starts without them.
const unheldOpenTimeout = 8 * time.Second

// writeUnheld writes the songs of a speaker's queue the catalogue does not
// hold before the speaker is handed them: the cast service plays what the
// catalogue holds and leaves the rest out, so a playlist of ten was seven on
// the speaker. Written from what YouTube's panel said when it served the row,
// else from what the client said of it; an id nobody describes is left for the
// cast service to drop.
func (g *Gateway) writeUnheld(ctx context.Context, userID string, items castItemsBody) {
	described := items.described()
	var rows []*ingestv1.ExternalVideo
	for _, id := range items.ids() {
		if v, ok := g.related.row(id); ok {
			rows = append(rows, v)
		} else if v, ok := described[id]; ok {
			rows = append(rows, v)
		}
	}
	if len(rows) == 0 {
		return
	}
	held := g.catalogued(ctx, userID, rows)
	missing := rows[:0:0]
	var opening errgroup.Group
	opening.SetLimit(4)
	opened, cancel := context.WithTimeout(ctx, unheldOpenTimeout)
	defer cancel()
	for _, v := range rows {
		if _, ok := held[v.GetId()]; ok {
			continue
		}
		if v.GetChannelId() != "" {
			missing = append(missing, v)
			continue
		}
		// Several channels made it, and YouTube's row names none: written as
		// opening it writes it.
		opening.Go(func() error {
			if _, err := g.ingest.EnsureVideo(opened, connect.NewRequest(&ingestv1.EnsureVideoRequest{Url: v.GetSourceUrl()})); err != nil {
				g.logger.Warn("write a song of several channels for a speaker", "video", v.GetId(), "error", err)
			}
			return nil
		})
	}
	defer func() { _ = opening.Wait() }()
	if len(missing) == 0 {
		return
	}
	if _, err := g.ingest.AddRelatedVideos(ctx, connect.NewRequest(&ingestv1.AddRelatedVideosRequest{
		Videos: missing,
	})); err != nil {
		g.logger.Warn("write songs for a speaker", "count", len(missing), "error", err)
	}
}

// upNextRow is what ordering a page needs to know about one suggestion.
type upNextRow struct {
	id, title, channelID, channelName string
	watched                           bool
}

// watchedLast moves what this profile has watched through to the end, keeping
// YouTube's order otherwise. Still on the page, so it can be chosen; never
// what autoplay plays next.
func watchedLast(rows []upNextRow) []upNextRow {
	out := make([]upNextRow, 0, len(rows))
	for _, r := range rows {
		if !r.watched {
			out = append(out, r)
		}
	}
	for _, r := range rows {
		if r.watched {
			out = append(out, r)
		}
	}
	return out
}

// nextEpisodeFirst puts the episode after current at the front, when the page
// holds it.
//
// YouTube already does this most of the time; this makes it certain. The next
// episode is the same series (the title before "Tập"/"Episode"/"Part" read
// alike) from the same channel, numbered one more. Same channel, because a
// series is re-uploaded by other channels under the same name with its own
// numbering. Watched episodes are stepped over, so the second watched means the
// third is next; an episode the page lacks stops the search rather than skip
// past it, so nobody is moved on to the fourth with the third unseen.
func nextEpisodeFirst(current upNextRow, rows []upNextRow) []upNextRow {
	series, n, ok := episodeOf(current.title)
	if !ok {
		return rows
	}
	for want := n + 1; ; want++ {
		at := -1
		for i, r := range rows {
			if !sameChannel(current, r) {
				continue
			}
			if s, k, ok := episodeOf(r.title); ok && s == series && k == want {
				at = i
				break
			}
		}
		if at < 0 {
			return rows
		}
		if rows[at].watched {
			continue
		}
		out := make([]upNextRow, 0, len(rows))
		out = append(out, rows[at])
		out = append(out, rows[:at]...)
		return append(out, rows[at+1:]...)
	}
}

func sameChannel(a, b upNextRow) bool {
	if a.channelID != "" && b.channelID != "" {
		return a.channelID == b.channelID
	}
	return a.channelName != "" && a.channelName == b.channelName
}

var episodeMarker = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(tập|tap|episode|ep|part|phần|phan)\.?\s*0*(\d{1,4})(?:[^\d]|$)`)

// bracketed is a tag a title wears before or after its name: "[THUYẾT MINH]",
// "【Lồng Tiếng】", "(Vietsub)". Not part of what the series is called.
var bracketed = regexp.MustCompile(`\[[^\]]*\]|【[^】]*】|\([^)]*\)`)

// episodeOf reads "Cốc Vũ - Tập 02" as the series "cốc vũ" and episode 2. The
// series is what the title says before the marker, or after the number when
// the marker comes first ("Tập 1 | Người Vợ Toàn Năng").
func episodeOf(title string) (series string, episode int, ok bool) {
	loc := episodeMarker.FindStringSubmatchIndex(title)
	if loc == nil {
		return "", 0, false
	}
	n := 0
	for _, d := range title[loc[4]:loc[5]] {
		n = n*10 + int(d-'0')
	}
	series = seriesKey(title[:loc[2]])
	if series == "" {
		series = seriesKey(strings.SplitN(title[loc[5]:], "|", 2)[0])
	}
	if series == "" {
		return "", 0, false
	}
	return series, n, true
}

// seriesKey is a name reduced to its words: lower case, tags dropped, and
// every run of anything else one space.
func seriesKey(text string) string {
	text = bracketed.ReplaceAllString(strings.ToLower(text), " ")
	var b strings.Builder
	space := false
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteRune(r)
			space = false
		} else {
			space = true
		}
	}
	return b.String()
}
