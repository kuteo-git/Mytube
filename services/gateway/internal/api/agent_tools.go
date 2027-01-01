package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"connectrpc.com/connect"
	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	ingestv1 "github.com/lucnguyen/local-youtube/gen/go/ingest/v1"
	recsysv1 "github.com/lucnguyen/local-youtube/gen/go/recsys/v1"
	"github.com/lucnguyen/local-youtube/services/gateway/internal/plex"
)

// gatewayAgentTools is the agent's reach into this gateway, for one request:
// the member asking, the language they read, and the model and pipeline
// configured now, each read once for the question.
type gatewayAgentTools struct {
	g        *Gateway
	r        *http.Request
	userID   string
	cfg      translateConfig
	pipeline agentPipelineConfig
	chat     chatClient
	// thread is the conversation asked in (agentThread): the profile's, or
	// its own over one video.
	thread string
	// longAnswer: the question is over a video, whose answer may list its
	// moments.
	longAnswer bool
}

func (g *Gateway) agentTools(r *http.Request) *gatewayAgentTools {
	return &gatewayAgentTools{g: g, r: r, userID: g.userID(r), cfg: g.agentConfig(), pipeline: g.agentPipelineConfig(), chat: g.chatClient()}
}

func (t *gatewayAgentTools) plan(ctx context.Context, ask agentAsk) (agentPlan, error) {
	plan, err := planWith(ctx, t.chat, t.cfg, ask)
	if err == nil {
		// What was searched for, so a poor answer can be traced to the plan
		// or to the sources.
		t.g.logger.Info("agent plan", "intent", plan.Intent, "youtube", plan.YouTube, "library", plan.Library,
			"artist", plan.Artist, "minutes", fmt.Sprintf("%d-%d", plan.MinMinutes, plan.MaxMinutes), "chart", plan.Chart, "order", plan.Order,
			"earlier", plan.Earlier, "pick", fmt.Sprint(plan.Pick), "open", plan.Open)
	} else {
		// A failed plan is searched for as typed; without this line it
		// looked like a plan that chose to.
		t.g.logger.Warn("agent plan failed", "err", err)
	}
	return plan, err
}

func (t *gatewayAgentTools) songs(ctx context.Context, ask agentAsk, plan agentPlan) ([]string, error) {
	songs, err := songsWith(ctx, t.chat, t.cfg, ask, plan)
	if err == nil {
		t.g.logger.Info("agent songs", "songs", strings.Join(songs, "; "))
	}
	return songs, err
}

func (t *gatewayAgentTools) answer(ctx context.Context, ask agentAsk, results []webResult) (string, error) {
	return answerWith(ctx, t.chat, t.cfg, ask, results)
}

func (t *gatewayAgentTools) web(ctx context.Context, query string) ([]webResult, error) {
	return t.chat.search(ctx, t.cfg, query)
}

func videoCards(source string, videos []externalVideoDTO) []agentCard {
	out := make([]agentCard, 0, len(videos))
	for i := range videos {
		out = append(out, agentCard{Source: source, Video: &videos[i]})
	}
	return out
}

// libraryCards is the library's videos as cards of one source.
func libraryCards(source string, found []*catalogv1.Video) []agentCard {
	videos := make([]externalVideoDTO, 0, len(found))
	for _, v := range found {
		videos = append(videos, libraryDTO(v))
	}
	return videoCards(source, videos)
}

func (t *gatewayAgentTools) library(ctx context.Context, query string) ([]agentCard, error) {
	// Words and meaning fused; a catalog from before the hybrid search
	// answers Unimplemented, and words alone still answer.
	var found []*catalogv1.Video
	resp, err := t.g.catalog.HybridSearchVideos(ctx, connect.NewRequest(&catalogv1.HybridSearchVideosRequest{
		Query:  query,
		UserId: t.userID,
		Limit:  agentCardLimit * 2,
	}))
	if err == nil {
		found = resp.Msg.GetVideos()
	} else {
		t.g.logger.Warn("agent library: hybrid search failed, words alone", "err", err)
		words, werr := t.g.catalog.SearchVideos(ctx, connect.NewRequest(&catalogv1.SearchVideosRequest{
			Query:    query,
			UserId:   t.userID,
			PageSize: agentCardLimit,
		}))
		if werr != nil {
			return nil, werr
		}
		found = words.Msg.GetVideos()
	}
	return libraryCards(sourceLibrary, found), nil
}

// agentChannelLimit: channels suggested at most.
const agentChannelLimit = 8

func (t *gatewayAgentTools) topicChannels(ctx context.Context, topic string) ([]agentCard, error) {
	resp, err := t.g.catalog.HybridSearchVideos(ctx, connect.NewRequest(&catalogv1.HybridSearchVideosRequest{
		Query:  topic,
		UserId: t.userID,
		Limit:  80,
	}))
	if err != nil {
		return nil, err
	}
	return channelsOf(resp.Msg.GetVideos(), agentChannelLimit), nil
}

func (t *gatewayAgentTools) watchedChannels(ctx context.Context) ([]agentCard, error) {
	resp, err := t.g.catalog.ListMostWatchedChannels(ctx, connect.NewRequest(&catalogv1.ListMostWatchedChannelsRequest{
		UserId: t.userID,
		Limit:  agentChannelLimit,
	}))
	if err != nil {
		return nil, err
	}
	cards := make([]agentCard, 0, len(resp.Msg.GetChannels()))
	for _, w := range resp.Msg.GetChannels() {
		c := channelCard(w.GetChannel())
		c.note = fmt.Sprintf("they watched %d of its videos lately", w.GetVideosWatched())
		cards = append(cards, c)
	}
	return cards, nil
}

func channelCard(c *catalogv1.Channel) agentCard {
	return agentCard{Source: sourceChannels, Channel: &agentChannelDTO{
		ID: c.GetId(), Name: c.GetName(), Handle: c.GetHandle(), AvatarPath: c.GetAvatarPath(),
		SubscriberCount: c.GetSubscriberCount(), Subscribed: c.GetSubscribed(),
	}}
}

// channelsOf ranks the channels of a topic's videos: the most videos on it
// first, then the most subscribers.
func channelsOf(videos []*catalogv1.Video, limit int) []agentCard {
	byID := map[string]*agentChannelDTO{}
	var order []*agentChannelDTO
	for _, v := range videos {
		c := v.GetChannel()
		if c.GetId() == "" {
			continue
		}
		if got, ok := byID[c.GetId()]; ok {
			got.Videos++
			continue
		}
		dto := channelCard(c).Channel
		dto.Videos = 1
		byID[c.GetId()] = dto
		order = append(order, dto)
	}
	sort.SliceStable(order, func(i, j int) bool {
		if order[i].Videos != order[j].Videos {
			return order[i].Videos > order[j].Videos
		}
		return order[i].SubscriberCount > order[j].SubscriberCount
	})
	cards := make([]agentCard, 0, min(limit, len(order)))
	for _, c := range order[:min(limit, len(order))] {
		cards = append(cards, agentCard{Source: sourceChannels, Channel: c})
	}
	return cards
}

// agentTranscriptLimit: passages read per question, one per video.
const agentTranscriptLimit = 12

func (t *gatewayAgentTools) transcripts(ctx context.Context, query string) ([]agentCard, error) {
	resp, err := t.g.catalog.SearchTranscripts(ctx, connect.NewRequest(&catalogv1.SearchTranscriptsRequest{
		Query:  query,
		UserId: t.userID,
		Limit:  agentTranscriptLimit,
	}))
	if err != nil {
		return nil, err
	}
	cards := make([]agentCard, 0, len(resp.Msg.GetMatches()))
	for _, m := range resp.Msg.GetMatches() {
		v := libraryDTO(m.GetVideo())
		cards = append(cards, agentCard{
			Source:       sourceTranscript,
			Video:        &v,
			StartSeconds: int(m.GetStartSeconds()),
			passage:      m.GetText(),
		})
	}
	return cards, nil
}

func (t *gatewayAgentTools) youtube(ctx context.Context, query string, within ingestv1.UploadedWithin, limit int) ([]agentCard, error) {
	resp, err := t.g.ingest.Search(ctx, connect.NewRequest(&ingestv1.SearchRequest{Query: query, Limit: int32(limit), UploadedWithin: within}))
	if err != nil {
		return nil, err
	}
	videos := make([]externalVideoDTO, 0, len(resp.Msg.GetVideos()))
	for _, v := range resp.Msg.GetVideos() {
		videos = append(videos, externalDTO(v))
	}
	t.g.withChannelAvatars(ctx, t.userID, videos)
	return videoCards(sourceYouTube, videos), nil
}

func (t *gatewayAgentTools) address(ctx context.Context, videoID string) ([]agentCard, error) {
	videos, err := t.g.lookupAddress(ctx, t.userID, videoID)
	return videoCards(sourceLibrary, videos), err
}

// filmIndex is the Plex index in the asker's language, or nil when the
// household has no Plex: films are then simply not a source.
func (t *gatewayAgentTools) filmIndex(ctx context.Context) *filmIndex {
	ix, err := t.g.filmIndexNow(ctx)
	if err != nil || ix == nil {
		return nil
	}
	return t.g.inLanguageOf(t.r, ix)
}

// filmCards is the kept films, each with where the asker is in it.
func (t *gatewayAgentTools) filmCards(ctx context.Context, ix *filmIndex, keep func(plex.Item) bool) []agentCard {
	states, err := t.g.filmStates(ctx, t.userID, ix.playable())
	if err != nil {
		states = map[string]filmState{}
	}
	return t.filmNotes(ix, states, keep, time.Now())
}

func (t *gatewayAgentTools) films(ctx context.Context, query string) ([]agentCard, error) {
	ix := t.filmIndex(ctx)
	if ix == nil {
		return nil, nil
	}
	return t.filmCards(ctx, ix, func(it plex.Item) bool { return filmMatches(it, query) }), nil
}

func (t *gatewayAgentTools) takePending() ([]agentPending, bool) {
	if _, known := t.g.agentProfile(t.userID); !known || t.thread == "" {
		return nil, false
	}
	return t.g.conversations().takePending(t.thread, time.Now())
}

func (t *gatewayAgentTools) filmsOfGenre(ctx context.Context, genre string) ([]agentCard, error) {
	ix := t.filmIndex(ctx)
	if ix == nil {
		return nil, nil
	}
	return filmsWithGenre(t.filmCards(ctx, ix, func(plex.Item) bool { return true }), genre, agentPlaylistSize), nil
}

// filmsWithGenre keeps the films one of whose genres holds genre's words,
// accents or not ("hanh dong" is "Phim Hành Động").
func filmsWithGenre(cards []agentCard, genre string, n int) []agentCard {
	want := foldVietnamese(genre)
	var out []agentCard
	for _, c := range cards {
		if c.Film == nil {
			continue
		}
		for _, g := range c.Film.Genres {
			if strings.Contains(foldVietnamese(g), want) {
				out = append(out, c)
				break
			}
		}
		if len(out) == n {
			break
		}
	}
	return out
}

// agentFilmSuggestions is how many of the household's films a suggestion
// offers ahead of YouTube's.
const agentFilmSuggestions = 6

func (t *gatewayAgentTools) filmSuggestions(ctx context.Context) ([]agentCard, error) {
	ix := t.filmIndex(ctx)
	if ix == nil {
		return nil, nil
	}
	return suggestedFilms(t.filmCards(ctx, ix, func(plex.Item) bool { return true }), agentFilmSuggestions), nil
}

// suggestedFilms is the films not finished, the most recently added first.
func suggestedFilms(cards []agentCard, n int) []agentCard {
	var out []agentCard
	for _, c := range cards {
		if c.Film != nil && c.Film.Progress < filmFinishedFraction {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Film.AddedAt > out[j].Film.AddedAt })
	if len(out) > n {
		out = out[:n]
	}
	return out
}

func (t *gatewayAgentTools) exactFilm(ctx context.Context, question string) []agentCard {
	ix := t.filmIndex(ctx)
	if ix == nil {
		return nil
	}
	return t.filmCards(ctx, ix, func(it plex.Item) bool {
		return isExactTitle(question, it.Title) || (it.OriginalTitle != "" && isExactTitle(question, it.OriginalTitle))
	})
}

func (t *gatewayAgentTools) subscriptions(ctx context.Context) []*catalogv1.Channel {
	resp, err := t.g.catalog.ListSubscriptions(ctx, connect.NewRequest(&catalogv1.ListSubscriptionsRequest{UserId: t.userID}))
	if err != nil {
		return nil
	}
	return resp.Msg.GetChannels()
}

func (t *gatewayAgentTools) exactChannel(ctx context.Context, question string) (string, bool) {
	for _, c := range t.subscriptions(ctx) {
		if isExactTitle(question, c.GetName()) {
			return c.GetName(), true
		}
	}
	return "", false
}

// channelIDFor finds a channel by name: among the member's subscriptions
// first, which costs nothing upstream, then as the channel most of a YouTube
// search for the name comes from. It returns the name as the channel writes
// it too: a channel's uploads come without it, and a card with no channel
// under its title reads as nobody's.
func (t *gatewayAgentTools) channelIDFor(ctx context.Context, name string) (id, written string) {
	want := foldVietnamese(name)
	for _, c := range t.subscriptions(ctx) {
		if have := foldVietnamese(c.GetName()); have == want || strings.Contains(have, want) {
			return c.GetId(), c.GetName()
		}
	}
	resp, err := t.g.ingest.Search(ctx, connect.NewRequest(&ingestv1.SearchRequest{Query: name, Limit: 10}))
	if err != nil {
		return "", ""
	}
	counts := map[string]int{}
	bestCount := 0
	for _, v := range resp.Msg.GetVideos() {
		have := foldVietnamese(v.GetChannelName())
		if v.GetChannelId() == "" || !(strings.Contains(have, want) || strings.Contains(want, have)) {
			continue
		}
		counts[v.GetChannelId()]++
		if counts[v.GetChannelId()] > bestCount {
			id, written, bestCount = v.GetChannelId(), v.GetChannelName(), counts[v.GetChannelId()]
		}
	}
	return id, written
}

func (t *gatewayAgentTools) channel(ctx context.Context, name, order string) ([]agentCard, bool, error) {
	id, written := t.channelIDFor(ctx, name)
	if id == "" {
		return nil, false, nil
	}
	// The channel's default listing is its newest uploads; "popular" is read
	// as the most viewed of those, which keeps it one request.
	resp, err := t.g.ingest.ListChannelUploads(ctx, connect.NewRequest(&ingestv1.ListChannelUploadsRequest{Channel: id}))
	if err != nil {
		return nil, true, err
	}
	videos := externalVideosToDTOs(resp.Msg.GetVideos())
	for i := range videos {
		videos[i].ChannelID = id
		if videos[i].ChannelName == "" {
			videos[i].ChannelName = written
		}
	}
	if order == "popular" {
		sort.SliceStable(videos, func(i, j int) bool { return videos[i].ViewCount > videos[j].ViewCount })
	}
	return videoCards(sourceChannel, videos), true, nil
}

func (t *gatewayAgentTools) historyVideos(ctx context.Context, size int32) []*catalogv1.Video {
	resp, err := t.g.catalog.ListHistory(ctx, connect.NewRequest(&catalogv1.ListHistoryRequest{UserId: t.userID, PageSize: size}))
	if err != nil {
		return nil
	}
	return resp.Msg.GetVideos()
}

func (t *gatewayAgentTools) history(ctx context.Context, since, until time.Time) ([]agentCard, error) {
	if since.IsZero() && until.IsZero() {
		now := time.Now()
		videos := t.historyVideos(ctx, agentCardLimit)
		cards := libraryCards(sourceHistory, videos)
		for i, v := range videos {
			if at := v.GetUserState().GetLastWatchedAt(); at != nil && i < len(cards) {
				cards[i].note = "last watched " + at.AsTime().In(vietnamTime).Format("Monday 2006-01-02 15:04") + " (" + agoText(now, at.AsTime()) + ")"
			}
		}
		return cards, nil
	}
	// Room for every episode of a week, and what else was watched in it.
	cards, reports, err := t.watchedBetween(ctx, since, until, agentCandidates)
	if err != nil {
		return nil, err
	}
	return withTimeWatched(cards, reports), nil
}

// watchReportSeconds is how often a player reports a video being watched.
const watchReportSeconds = 10

// withTimeWatched notes how long each was watched, and leaves out what was
// only opened, under half a minute, unless that is all there is.
func withTimeWatched(cards []agentCard, reports map[string]float64) []agentCard {
	var out, glimpsed []agentCard
	for _, c := range cards {
		spent := time.Duration(reports[c.id()]) * watchReportSeconds * time.Second
		c.spent = spent
		c.note = fmt.Sprintf("watched for about %d min", max(1, int(spent.Minutes())))
		if spent < 30*time.Second {
			c.note = "only opened"
			glimpsed = append(glimpsed, c)
			continue
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return glimpsed
	}
	return out
}

func (t *gatewayAgentTools) mostWatched(ctx context.Context, since, until time.Time) ([]agentCard, error) {
	cards, reports, err := t.watchedBetween(ctx, since, until, agentMostWatched)
	return withTimeWatched(cards, reports), err
}

// missed reads what the Missed page does. Like that page it records no
// impression, so asking teaches the ranker nothing.
func (t *gatewayAgentTools) missed(ctx context.Context) ([]agentCard, int32, error) {
	hours := t.g.missedWindowHours()
	ranked, err := t.g.recsys.GetMissed(ctx, connect.NewRequest(&recsysv1.GetMissedRequest{
		UserId: t.userID, WithinHours: hours, PageSize: maxMissedPageSize,
	}))
	if err != nil || len(ranked.Msg.GetVideos()) == 0 {
		return nil, hours, err
	}
	ids := make([]string, 0, len(ranked.Msg.GetVideos()))
	for _, v := range ranked.Msg.GetVideos() {
		ids = append(ids, v.GetVideoId())
	}
	resp, err := t.g.catalog.BatchGetVideos(ctx, connect.NewRequest(&catalogv1.BatchGetVideosRequest{VideoIds: ids, UserId: t.userID}))
	if err != nil {
		return nil, hours, err
	}
	// The page's order is the ranking's, whatever order the catalog answers in.
	at := make(map[string]int, len(ids))
	for i, id := range ids {
		at[id] = i
	}
	videos := resp.Msg.GetVideos()
	slices.SortFunc(videos, func(a, b *catalogv1.Video) int { return at[a.GetId()] - at[b.GetId()] })
	return libraryCards(sourceLibrary, videos), hours, nil
}

// watchedBetween is what was watched between since and until (a zero time
// leaves that side open), at most limit, the longest first, with how many times the player
// reported each.
func (t *gatewayAgentTools) watchedBetween(ctx context.Context, since, until time.Time, limit int32) ([]agentCard, map[string]float64, error) {
	req := &recsysv1.GetMostWatchedRequest{UserId: t.userID, Limit: limit}
	if !since.IsZero() {
		req.Since = since.Unix()
	}
	if !until.IsZero() {
		req.Until = until.Unix()
	}
	ranked, err := t.g.recsys.GetMostWatched(ctx, connect.NewRequest(req))
	if err != nil {
		return nil, nil, err
	}
	ids := make([]string, 0, len(ranked.Msg.GetVideos()))
	reports := map[string]float64{}
	for _, v := range ranked.Msg.GetVideos() {
		ids = append(ids, v.GetVideoId())
		reports[v.GetVideoId()] = float64(v.GetScore())
	}
	if len(ids) == 0 {
		return nil, nil, nil
	}
	resp, err := t.g.catalog.BatchGetVideos(ctx, connect.NewRequest(&catalogv1.BatchGetVideosRequest{VideoIds: ids, UserId: t.userID}))
	if err != nil {
		return nil, nil, err
	}
	return libraryCards(sourceHistory, resp.Msg.GetVideos()), reports, nil
}

func (t *gatewayAgentTools) plugins(ctx context.Context) []pluginTool {
	return t.g.pluginHub().list(ctx)
}

func (t *gatewayAgentTools) runPlugin(ctx context.Context, wire string, args json.RawMessage) (string, error) {
	for _, p := range t.g.pluginHub().list(ctx) {
		if p.wire == wire {
			started := time.Now()
			text, err := t.g.pluginHub().call(ctx, p, args)
			t.g.logger.Info("agent plugin", "tool", wire, "ms", time.Since(started).Milliseconds(), "err", err)
			return text, err
		}
	}
	return "", fmt.Errorf("no plugin tool %q", wire)
}

func (t *gatewayAgentTools) services() []agentService { return t.g.services().enabled() }

func (t *gatewayAgentTools) runService(ctx context.Context, id string, args json.RawMessage) (string, error) {
	s, ok := t.g.services().named(id)
	if !ok || s.Disabled {
		return "", fmt.Errorf("no service %q", id)
	}
	started := time.Now()
	got, err := t.g.serviceClient().ask(ctx, s, serviceArgs(args))
	var needs errServiceNeeds
	if !errors.As(err, &needs) && !errors.Is(ctx.Err(), context.Canceled) {
		t.g.services().answered(id, err, time.Now())
	}
	t.g.logger.Info("agent service", "id", id, "ms", time.Since(started).Milliseconds(), "err", err)
	return got.Text, err
}

func (t *gatewayAgentTools) chart(ctx context.Context, region chartRegion) ([]agentCard, error) {
	record, err := t.g.charts.read(ctx, chartKey{chart: chartTopSongs, region: region}, t.g.fetchChart)
	if err != nil && len(record.Current.Videos) == 0 {
		return nil, err
	}
	return chartCards(record.Current.Videos), nil
}

// chartCards is a chart's songs without their dates: a chart is a playlist
// written again every week, and a row's date is the day it was added, not
// the day the song came out.
func chartCards(videos []externalVideoDTO) []agentCard {
	undated := append([]externalVideoDTO(nil), videos...)
	for i := range undated {
		undated[i].PublishedAt = ""
	}
	return videoCards(sourceChart, undated)
}

// taste names the channels this member watched most lately, so "something
// good tonight" leans their way. Asked under a short budget: the plan waits
// on it, and an unknown taste is only a plainer answer.
func (t *gatewayAgentTools) taste(ctx context.Context) string {
	channels, _ := t.habits(ctx)
	return channels
}

// habits is taste, and the series they watched lately (followingOf).
func (t *gatewayAgentTools) habits(ctx context.Context) (channels string, series []string) {
	ctx, cancel := context.WithTimeout(ctx, 700*time.Millisecond)
	defer cancel()
	watched := t.historyVideos(ctx, 40)
	return tasteOf(watched), followingOf(watched)
}

// tasteOf is the five channels most watched in a history, most first. A
// film is not a channel: its "channel" is the Plex library or the show.
func tasteOf(vids []*catalogv1.Video) string {
	counts := map[string]int{}
	var order []string
	for _, v := range vids {
		name := v.GetChannel().GetName()
		if name == "" || strings.HasPrefix(v.GetId(), filmIDPrefix) {
			continue
		}
		if counts[name] == 0 {
			order = append(order, name)
		}
		counts[name]++
	}
	sort.SliceStable(order, func(i, j int) bool { return counts[order[i]] > counts[order[j]] })
	if len(order) > 5 {
		order = order[:5]
	}
	return strings.Join(order, ", ")
}

// agentFollowing is how many series the model is told they follow.
const agentFollowing = 8

// followingOf is the series in a history they watched two parts of or more, the
// latest first: what a title heard wrong most often is. A lone "part" is often
// no series, and every name listed here pulls the other questions towards it.
func followingOf(vids []*catalogv1.Video) []string {
	var out []string
	parts := map[string]int{}
	for _, v := range vids {
		name := seriesName(v.GetTitle())
		if strings.HasPrefix(v.GetId(), filmIDPrefix) {
			name = v.GetChannel().GetName()
			if strings.HasPrefix(v.GetChannel().GetId(), filmLibraryChannelID("")) {
				continue // a movie: its "channel" is the library it is in
			}
		}
		key := plainWords(name)
		if key == "" || isMusicVideo(v) {
			continue
		}
		if parts[key]++; parts[key] == 2 {
			out = append(out, strings.TrimSpace(name))
		}
	}
	return out[:min(len(out), agentFollowing)]
}

// Tokens for each call's answer, past any thinking.
const (
	agentChooseTokens = 700
	agentAnswerTokens = 700
	// agentVideoAnswerTokens is an answer over a video's captions.
	agentVideoAnswerTokens = 1400
)

func (t *gatewayAgentTools) choose(ctx context.Context, messages []chatMessage, tools []toolSchema) (toolReply, error) {
	start := time.Now()
	reply, err := t.chat.choose(ctx, t.cfg, messages, tools, t.pipeline.ThinkChoose, agentChooseTokens)
	calls := make([]string, 0, len(reply.Calls))
	for _, c := range reply.Calls {
		calls = append(calls, c.Name+" "+compactArgs(c.Args))
	}
	t.g.logger.Info("agent choose", "ms", time.Since(start).Milliseconds(), "model", reply.Model, "line", reply.Content,
		"calls", strings.Join(calls, "; "), "err", err)
	return reply, err
}

func (t *gatewayAgentTools) respond(ctx context.Context, messages []chatMessage, onDelta func(string)) error {
	start := time.Now()
	first := time.Duration(0)
	tokens := agentAnswerTokens
	if t.longAnswer {
		tokens = agentVideoAnswerTokens
	}
	model, err := t.chat.stream(ctx, t.cfg, messages, t.pipeline.ThinkAnswer, tokens, func(d string) {
		if first == 0 {
			first = time.Since(start)
		}
		onDelta(d)
	})
	t.g.logger.Info("agent respond", "first_ms", first.Milliseconds(), "ms", time.Since(start).Milliseconds(), "model", model,
		"prompt_chars", len(messages[len(messages)-1].Content), "err", err)
	return err
}
