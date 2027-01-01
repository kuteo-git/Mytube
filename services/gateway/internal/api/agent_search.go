package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	ingestv1 "github.com/lucnguyen/local-youtube/gen/go/ingest/v1"
	recsysv1 "github.com/lucnguyen/local-youtube/gen/go/recsys/v1"
	"golang.org/x/text/unicode/norm"
)

// The agent's search: one question in, a stream of events out.
//
// One model call plans the answer (what to say, where to look); the sources
// then run side by side and every one that finishes sends the merged cards
// again, so the library is on screen while YouTube is still being asked. A
// question that names a film, a channel or a link exactly needs no model at
// all, and a model that does not answer in time leaves the question searched
// as typed, which is what search did before there was an agent.

// Sources, in the order their cards are shown: the household's own first.
const (
	sourceFilms   = "films"
	sourceLibrary = "library"
	// sourceTranscript: found in what a video says, not its title.
	sourceTranscript = "transcript"
	// sourceChannels: a channel suggested for a topic.
	sourceChannels = "channels"
	sourceChannel  = "channel"
	sourceHistory  = "history"
	sourceChart    = "chart"
	// What the last answer showed, asked about again.
	sourceEarlier = "earlier"
	sourceYouTube = "youtube"
	// A playlist's named songs, each the first fitting answer to its own
	// search. Its cards are YouTube's or the library's like any other.
	sourceSongs = "songs"
)

var sourceOrder = []string{sourceEarlier, sourceSongs, sourceFilms, sourceLibrary, sourceChannel, sourceHistory, sourceChart, sourceYouTube}

// sourceOrderFor puts the source a question is about ahead of the rest: a
// channel's videos when a channel was named, the chart when the hottest music
// was asked for, the history when something watched before was. Otherwise a
// library search for the same words crowds them out of the ten places.
func sourceOrderFor(plan agentPlan) []string {
	var first []string
	if plan.Intent == intentPlaylist {
		first = append(first, sourceSongs)
	}
	if plan.Channel != "" {
		first = append(first, sourceChannel)
	}
	if plan.Chart {
		first = append(first, sourceChart)
	}
	if plan.History {
		first = append(first, sourceHistory)
	}
	order := append([]string{}, first...)
	for _, s := range sourceOrder {
		if !slices.Contains(first, s) {
			order = append(order, s)
		}
	}
	return order
}

// agentCard is one result: a video (library or upstream, in the search page's
// shape) or a Plex movie or show.
type agentCard struct {
	Source string            `json:"source"`
	Video  *externalVideoDTO `json:"video,omitempty"`
	Film   *filmCardDTO      `json:"film,omitempty"`
	// Channel: a channel the answer suggests, opened as its page.
	Channel *agentChannelDTO `json:"channel,omitempty"`
	// StartSeconds: a passage found in the captions opens where it is said.
	StartSeconds int `json:"startSeconds,omitempty"`
	// NextPart: the episode after one they finished. Kept with the turn, so
	// a yes to "xem tiếp tập 26 không?" opens it though it has no progress.
	NextPart bool `json:"nextPart,omitempty"`
	// Number is the episode this card is in a whole series' list, worn in
	// place of its position: with an episode missing the two differ.
	Number int `json:"number,omitempty"`
	// passage is what is said there, for the model to read.
	passage string
	// note is where this member, or another, is in it (watchNote.line),
	// and watchedAt when that was, to put the latest first.
	note      string
	watchedAt time.Time
	// leftSeconds is what is left of something stopped part way; 0 when
	// all of it is to watch.
	leftSeconds int
	// spent is how long it was watched in the days asked about.
	spent time.Duration
	// mix is a video past a song's length the question never named: kept
	// only when the whole answer has too few songs.
	mix bool
}

// agentChannelDTO is a channel card: who it is and why it was suggested.
type agentChannelDTO struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Handle          string `json:"handle,omitempty"`
	AvatarPath      string `json:"avatarPath,omitempty"`
	SubscriberCount int64  `json:"subscriberCount,omitempty"`
	Subscribed      bool   `json:"subscribed,omitempty"`
	// Videos is how many of the library's videos on the topic are theirs.
	Videos int `json:"videos"`
}

func (c agentCard) id() string {
	if c.Channel != nil {
		return "channel:" + c.Channel.ID
	}
	if c.Film != nil {
		return c.Film.ID
	}
	if c.Video != nil {
		return c.Video.ID
	}
	return ""
}

func (c agentCard) title() string {
	if c.Channel != nil {
		return c.Channel.Name
	}
	if c.Film != nil {
		return c.Film.Title
	}
	if c.Video != nil {
		return c.Video.Title
	}
	return ""
}

// Facts are codes, worded by the client: the server does not know the language
// a member reads, and the server charter keeps prose out of the server.
const (
	factFilmFound      = "film_found"
	factFilmMissing    = "film_missing"
	factChannelMissing = "channel_missing"
	factNothing        = "nothing"
)

// agentEvent is one line of the stream. Its type says which fields it carries.
type agentEvent struct {
	// reply | cards | answer | fact | done
	Type string `json:"type"`
	// reply (may be empty), answer (v1: the whole answer).
	Text string `json:"text,omitempty"`
	// answer (v2): the next piece of the streamed answer, shown cards cited
	// as ⟦n⟧ (from 1).
	Delta string `json:"delta,omitempty"`
	// reply (v2): what the agent is doing, worded by the app when Text is
	// empty.
	Code string `json:"code,omitempty"`
	// cards: every card so far, merged; replaces the last cards event. In
	// v2 it is sent once, in display order.
	Cards []agentCard `json:"cards,omitempty"`
	// fact.
	Fact string `json:"fact,omitempty"`
	Name string `json:"name,omitempty"`
	// reply and done.
	Intent string `json:"intent,omitempty"`
	OpenID string `json:"openId,omitempty"`
	// done, over a video: the second to go to.
	Seek *int `json:"seekSeconds,omitempty"`
	// reply and done.
	PlaylistTitle string `json:"playlistTitle,omitempty"`
	MoreQuery     string `json:"moreQuery,omitempty"`
	Fallback      bool   `json:"fallback,omitempty"`
}

// agentTools is everything the agent reaches: an interface, so the agent's
// decisions are tested without a catalog, YouTube or a model.
type agentTools interface {
	plan(ctx context.Context, ask agentAsk) (agentPlan, error)
	answer(ctx context.Context, ask agentAsk, results []webResult) (string, error)
	// A playlist's songs, "title - artist", named by the model.
	songs(ctx context.Context, ask agentAsk, plan agentPlan) ([]string, error)
	web(ctx context.Context, query string) ([]webResult, error)
	library(ctx context.Context, query string) ([]agentCard, error)
	// transcripts is the videos whose captions say what the query asks, each
	// at the second it is said.
	transcripts(ctx context.Context, query string) ([]agentCard, error)
	// topicChannels is the library's channels with the most videos on a topic.
	topicChannels(ctx context.Context, topic string) ([]agentCard, error)
	// watchedChannels is the channels this member has watched most lately.
	watchedChannels(ctx context.Context) ([]agentCard, error)
	youtube(ctx context.Context, query string, within ingestv1.UploadedWithin, limit int) ([]agentCard, error)
	address(ctx context.Context, videoID string) ([]agentCard, error)
	films(ctx context.Context, query string) ([]agentCard, error)
	// takePending takes, once, the plugin actions the asker's last turn
	// asked about; false when none are waiting.
	takePending() ([]agentPending, bool)
	// filmsOfGenre is the household's films whose genres name genre, accents
	// or not, the most recently added first.
	filmsOfGenre(ctx context.Context, genre string) ([]agentCard, error)
	// filmSuggestions is the household's films not yet watched, newest first.
	filmSuggestions(ctx context.Context) ([]agentCard, error)
	// filmsAsked is the films an ask past a title or a genre allows (like
	// another, new, short enough, heard in Vietnamese), best first, with
	// words for the answer when the ask could not be read.
	filmsAsked(ctx context.Context, ask filmAsk) ([]agentCard, string, error)
	// continuing is what someone is in the middle of: who is "" for the
	// asker, "everyone", or a member's name.
	// maxMinutes, when above 0, keeps only what fits the time they have.
	continuing(ctx context.Context, who string, maxMinutes int) ([]agentCard, string, error)
	// stopReminding marks what the asker is in the middle of and named as
	// watched, and says what was done.
	stopReminding(ctx context.Context, title string) (string, error)
	// episodes is every episode of a series in order, of the one they are
	// watching when title is empty; season 0 is all of them.
	episodes(ctx context.Context, title string, season int) (episodeList, error)
	// exactFilm is every film whose title is the question, accents or not.
	exactFilm(ctx context.Context, question string) []agentCard
	// exactChannel is the name of a subscribed channel the question is.
	exactChannel(ctx context.Context, question string) (string, bool)
	// channel is a channel's videos; false when no channel goes by that name.
	channel(ctx context.Context, name, order string) ([]agentCard, bool, error)
	// history is what they watched: between since and until, the longest
	// first, each with the time spent on it; or lately, the latest first,
	// when both are zero.
	history(ctx context.Context, since, until time.Time) ([]agentCard, error)
	// plugins is the MCP plugins' tools; runPlugin runs one by its wire name.
	plugins(ctx context.Context) []pluginTool
	runPlugin(ctx context.Context, wire string, args json.RawMessage) (string, error)
	// services is the addresses the household lets the agent read; runService
	// asks one by its id.
	services() []agentService
	runService(ctx context.Context, id string, args json.RawMessage) (string, error)
	// mostWatched is what this profile watched longest between since and
	// until (a zero time leaves that side open), most first.
	mostWatched(ctx context.Context, since, until time.Time) ([]agentCard, error)
	// missed is everything on the Missed page, in its order, and how many
	// hours back it looks.
	missed(ctx context.Context) ([]agentCard, int32, error)
	chart(ctx context.Context, region chartRegion) ([]agentCard, error)
}

// Budgets. The plan's is the wait before falling back to a plain search; the
// answer's is the extra wait a news question costs.
const (
	agentPlanBudget   = 5 * time.Second
	agentAnswerBudget = 7 * time.Second
	agentSourceBudget = 12 * time.Second
	agentCardLimit    = 10
	agentPlaylistSize = 20
	// Songs are few among what is watched longest: 6 of the first 20.
	agentMostWatched = 40
	agentYouTubeAsk  = 12
	// How far outside the length asked a video may be, in seconds, when
	// none is inside it.
	lengthSlack = 120
	// Results asked for each named song of a playlist.
	agentSongAsk = 5
	// Asked for when the answer is filtered by artist or length.
	agentYouTubeAskFiltered = 30
)

type sourceResult struct {
	source string
	cards  []agentCard
	// For channel: false when no channel goes by the name asked.
	found bool
	err   error
}

// runAgent answers one question through emit, which is only ever called from
// this goroutine.
func runAgent(ctx context.Context, ask agentAsk, tools agentTools, emit func(agentEvent)) {
	question := ask.Question

	// The fast paths: an exact answer needs no model.
	if id, isAddress := videoIDFromSearch(question); isAddress {
		cards, _ := tools.address(ctx, id)
		finish(emit, agentPlan{Intent: intentFind}, map[string][]agentCard{sourceLibrary: cards}, false, question)
		return
	}
	if films := tools.exactFilm(ctx, question); len(films) > 0 {
		groups := map[string][]agentCard{sourceFilms: films}
		emit(agentEvent{Type: "fact", Fact: factFilmFound, Name: films[0].title()})
		finish(emit, agentPlan{Intent: intentFilm, Films: question}, groups, false, question)
		return
	}
	if name, ok := tools.exactChannel(ctx, question); ok {
		cards, _, _ := tools.channel(ctx, name, "recent")
		finish(emit, agentPlan{Intent: intentChannel, Channel: name}, map[string][]agentCard{sourceChannel: cards}, false, question)
		return
	}

	planCtx, cancel := context.WithTimeout(ctx, agentPlanBudget)
	plan, err := tools.plan(planCtx, ask)
	cancel()
	fallback := err != nil
	if fallback {
		if ctx.Err() != nil {
			return
		}
		plan = fallbackPlan(question)
	} else {
		// The intent comes with the line, before any card, so a playlist is
		// drawn as one from its first song, not as a pager that turns into
		// a list when it is done.
		emit(agentEvent{Type: "reply", Text: plan.Reply, Intent: plan.Intent, PlaylistTitle: plan.PlaylistTitle})
	}
	// Before small talk: "cái thứ 2 là bài gì" was taken for chat.
	if plan.Earlier {
		if shown := earlierCards(ask.History, plan); len(shown) > 0 {
			finish(emit, plan, map[string][]agentCard{sourceEarlier: shown}, false, question)
			return
		}
	}
	if plan.Intent == intentChat {
		emit(agentEvent{Type: "done", Intent: intentChat})
		return
	}
	// The chart is this week's: the model asked for it for "nhạc bình chọn
	// 2024", and the answer was 2026's songs.
	plan.year = namedYear(question + " " + plan.YouTube)
	if plan.year != 0 && plan.year < ask.Now.In(vietnamTime).Year() {
		plan.Chart = false
	}
	// The model asks for the chart for "the hottest" but seldom for "the
	// newest"; the chart is both, and YouTube answers "nhạc mới nhất 2026"
	// with hour-long compilations a song's length leaves out.
	if !fallback && plan.Artist == "" && plan.Channel == "" && isMusic(plan, question) && newerThanTheModel(plan, ask) {
		plan.Chart = true
	}

	results := make(chan sourceResult)
	pending := 0
	sourceCtx, cancelSources := context.WithTimeout(ctx, agentSourceBudget)
	defer cancelSources()
	launch := func(source string, run func(context.Context) ([]agentCard, bool, error)) {
		pending++
		go func() {
			cards, found, err := run(sourceCtx)
			cards = fitPlan(plan, source, cards)
			select {
			case results <- sourceResult{source: source, cards: cards, found: found, err: err}:
			case <-sourceCtx.Done():
			}
		}()
	}
	if plan.Films != "" && plan.Intent != intentPlaylist {
		launch(sourceFilms, func(c context.Context) ([]agentCard, bool, error) {
			cards, err := tools.films(c, plan.Films)
			return cards, true, err
		})
	} else if plan.Intent == intentFilm {
		// "Something to watch tonight": the household's own films first,
		// since the model cannot see them to name one.
		launch(sourceFilms, func(c context.Context) ([]agentCard, bool, error) {
			cards, err := tools.filmSuggestions(c)
			return cards, true, err
		})
	}
	// Not for a channel: its own listing is the answer, and a library search
	// for its name finds every title sharing a word with it.
	if plan.Library != "" && plan.Channel == "" {
		launch(sourceLibrary, func(c context.Context) ([]agentCard, bool, error) {
			cards, err := tools.library(c, plan.Library)
			if plan.Intent == intentFilm {
				cards = aboutQuery(cards, plan.Library)
			}
			return cards, true, err
		})
	}
	// A channel asked for by name is that channel's videos; YouTube's search
	// for the name is only asked when no channel goes by it, or its first
	// answer (a search for the name's words) flashes up before the channel's.
	if plan.Channel != "" {
		launch(sourceChannel, func(c context.Context) ([]agentCard, bool, error) {
			cards, found, err := tools.channel(c, plan.Channel, plan.Order)
			if (found && len(cards) > 0) || plan.YouTube == "" {
				return cards, found, err
			}
			instead, ytErr := tools.youtube(c, plan.YouTube, ingestv1.UploadedWithin_UPLOADED_WITHIN_UNSPECIFIED, agentYouTubeAsk)
			return instead, found, ytErr
		})
	}
	if plan.History {
		launch(sourceHistory, func(c context.Context) ([]agentCard, bool, error) {
			cards, err := tools.history(c, time.Time{}, time.Time{})
			return cards, true, err
		})
	}
	if plan.Chart {
		launch(sourceChart, func(c context.Context) ([]agentCard, bool, error) {
			cards, err := tools.chart(c, plan.market())
			return cards, true, err
		})
	}
	if plan.Intent == intentPlaylist && !fallback && !newerThanTheModel(plan, ask) {
		launch(sourceSongs, func(c context.Context) ([]agentCard, bool, error) {
			songs, err := tools.songs(c, ask, plan)
			if err != nil {
				return nil, true, err
			}
			named := plan
			named.Songs = songs
			return namedSongs(c, tools, named), true, nil
		})
	}
	if plan.YouTube != "" && plan.Channel == "" {
		launch(sourceYouTube, func(c context.Context) ([]agentCard, bool, error) {
			cards, err := tools.youtube(c, plan.YouTube, ingestv1.UploadedWithin_UPLOADED_WITHIN_UNSPECIFIED, youTubeAsk(plan))
			// A singer's name alone also: "Quang Lê nhạc hay nhất" is
			// answered with two-hour compilations, the name with songs.
			if plan.Artist != "" && foldVietnamese(plan.YouTube) != foldVietnamese(plan.Artist) {
				if more, moreErr := tools.youtube(c, plan.Artist, ingestv1.UploadedWithin_UPLOADED_WITHIN_UNSPECIFIED, youTubeAsk(plan)); moreErr == nil {
					cards, err = append(cards, more...), nil
				}
			}
			return cards, true, err
		})
	}

	// A news question is answered in words too, from the web, alongside the
	// videos rather than after them.
	answers := make(chan string, 1)
	if plan.Web != "" && !fallback {
		go func() {
			answerCtx, cancel := context.WithTimeout(ctx, agentAnswerBudget)
			defer cancel()
			found, err := tools.web(answerCtx, plan.Web)
			if err != nil || len(found) == 0 {
				answers <- ""
				return
			}
			text, err := tools.answer(answerCtx, ask, found)
			if err != nil {
				text = ""
			}
			answers <- text
		}()
	} else {
		answers <- ""
	}

	groups := map[string][]agentCard{}
	channelMissing := false
	for pending > 0 {
		select {
		case r := <-results:
			pending--
			if r.source == sourceChannel && r.err == nil && !r.found {
				channelMissing = true
			}
			if r.err != nil || len(r.cards) == 0 {
				continue
			}
			groups[r.source] = r.cards
			if shown := answerCards(withoutMixes(groups), plan); len(shown) > 0 {
				emit(agentEvent{Type: "cards", Cards: shown})
			}
		case <-sourceCtx.Done():
			pending = 0
		}
	}
	if ctx.Err() != nil {
		return
	}
	// Mixes only once every source is in, and only when the songs are too
	// few: shown early and taken away, they read as the list jumping.
	songs := withoutMixes(groups)
	if shown := answerCards(songs, plan); len(shown) >= agentFewSongs {
		groups = songs
	} else if all := answerCards(groups, plan); len(all) > len(shown) {
		for _, c := range all {
			if len(shown) < cardLimit(plan.Intent) && c.mix {
				shown = append(shown, c)
			}
		}
		emit(agentEvent{Type: "cards", Cards: shown})
	}
	answered := false
	if text := <-answers; text != "" {
		emit(agentEvent{Type: "answer", Text: text})
		answered = true
	}
	for _, f := range factsOf(plan, groups, channelMissing) {
		// Words that answered the question are something found.
		if answered && f.Fact == factNothing {
			continue
		}
		emit(f)
	}
	finishPlanned(emit, plan, groups, fallback, question)
}

// earlierCards answers a question about the last answer's videos from them:
// the ones the model pointed at, or all of them in the order asked. Each card
// keeps the source it first came from.
func earlierCards(history []agentTurn, plan agentPlan) []agentCard {
	var shown []agentCard
	for i := len(history) - 1; i >= 0 && shown == nil; i-- {
		if history[i].Role == "agent" && len(history[i].Cards) > 0 {
			shown = history[i].Cards
		}
	}
	if len(plan.Pick) > 0 {
		var picked []agentCard
		for _, n := range plan.Pick {
			if n >= 1 && n <= len(shown) {
				picked = append(picked, shown[n-1])
			}
		}
		return picked
	}
	all := append([]agentCard(nil), shown...)
	if plan.Order == "popular" {
		sort.SliceStable(all, func(i, j int) bool { return viewsOf(all[i]) > viewsOf(all[j]) })
	}
	return all
}

func viewsOf(c agentCard) int64 {
	if c.Video == nil {
		return 0
	}
	return c.Video.ViewCount
}

// finish sends a fast path's cards and its end.
func finish(emit func(agentEvent), plan agentPlan, groups map[string][]agentCard, fallback bool, question string) {
	if merged := answerCards(groups, plan); len(merged) > 0 {
		emit(agentEvent{Type: "cards", Cards: merged})
	} else {
		emit(agentEvent{Type: "fact", Fact: factNothing})
	}
	finishPlanned(emit, plan, groups, fallback, question)
}

func finishPlanned(emit func(agentEvent), plan agentPlan, groups map[string][]agentCard, fallback bool, question string) {
	done := agentEvent{
		Type:      "done",
		Intent:    plan.Intent,
		OpenID:    autoOpenID(plan, groups),
		MoreQuery: firstNonEmpty(plan.YouTube, plan.Library, plan.Films, plan.Channel, question),
		Fallback:  fallback,
	}
	if plan.Intent == intentPlaylist {
		done.PlaylistTitle = firstNonEmpty(plan.PlaylistTitle, question)
	}
	emit(done)
}

// cardLimit is how many cards an answer of an intent shows.
func cardLimit(intent string) int {
	if intent == intentPlaylist {
		return agentPlaylistSize
	}
	return agentCardLimit
}

// newerThanTheModel reports whether a playlist asks for music the model
// cannot know: the newest, or this year's or a later one. Asked to name
// "nhạc đề cử của năm 2026", it named American hits of 2023. Search and the
// charts know what is new; the model's songs would only push them out.
func newerThanTheModel(plan agentPlan, ask agentAsk) bool {
	if plan.Order == "recent" {
		return true
	}
	thisYear := ask.Now.In(vietnamTime).Year()
	for _, w := range titleWords(ask.Question + " " + plan.YouTube) {
		if year, err := strconv.Atoi(w); err == nil && year >= thisYear && year < thisYear+5 {
			return true
		}
	}
	return false
}

// namedYear is the first year a text names, 0 for none.
func namedYear(text string) int {
	for _, w := range titleWords(text) {
		if year := yearOf(w); year != 0 {
			return year
		}
	}
	return 0
}

// namesAnotherYear reports whether a title names a year, but not this one.
func namesAnotherYear(title string, year int) bool {
	other := false
	for _, w := range titleWords(title) {
		switch yearOf(w) {
		case 0:
		case year:
			return false
		default:
			other = true
		}
	}
	return other
}

func yearOf(word string) int {
	if len(word) != 4 {
		return 0
	}
	if year, err := strconv.Atoi(word); err == nil && year >= 1950 && year < 2100 {
		return year
	}
	return 0
}

// isMusic reports whether the question or its searches are about music.
func isMusic(plan agentPlan, question string) bool {
	words := " " + strings.Join(titleWords(question+" "+plan.YouTube+" "+plan.Library), " ") + " "
	for _, w := range []string{"nhac", "bai hat", "ca khuc", "music", "song", "songs"} {
		if strings.Contains(words, " "+w+" ") {
			return true
		}
	}
	return false
}

// namedSongs searches each of a playlist's songs at once and keeps, in the
// order named, the most viewed answer to each that fits the plan and whose title
// holds the song's ("Chuyện tình yêu" is not answered by "Mơ"); a song with
// no such answer is left out.
func namedSongs(ctx context.Context, tools agentTools, plan agentPlan) []agentCard {
	found := make([]agentCard, len(plan.Songs))
	own := make([]agentCard, len(plan.Songs))
	oneSong := plan
	oneSong.lengthOfASong = false // a song is never answered by a mix
	var wg sync.WaitGroup
	for i, song := range plan.Songs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cards, err := tools.youtube(ctx, song, ingestv1.UploadedWithin_UPLOADED_WITHIN_UNSPECIFIED, agentSongAsk)
			if err != nil {
				return
			}
			title, singer := songParts(song)
			for _, c := range fitPlan(oneSong, sourceSongs, cards) {
				// The singer too: the model names songs with the wrong
				// singer, and a title's words alone took someone else's
				// beat or a reaction video for the song.
				if !hasWords(c.title(), title) {
					continue
				}
				// An old song has a hundred uploads, the first of them often
				// someone's 122-view copy; a song the model made up is
				// answered only by one of those.
				if v := c.Video.ViewCount; v > 0 && v < agentSongLeastViews {
					continue
				}
				if len(singer) == 0 || hasPhrase(c.title()+" "+c.Video.ChannelName, singer) {
					if own[i].id() == "" || c.Video.ViewCount > own[i].Video.ViewCount {
						own[i] = c
					}
					continue
				}
				// The model pairs most songs with a singer who never sang
				// them: someone else's, watched widely, is still the song.
				if c.Video.ViewCount >= agentSongAnySingerViews && (found[i].id() == "" || c.Video.ViewCount > found[i].Video.ViewCount) {
					found[i] = c
				}
			}
			if own[i].id() != "" {
				found[i] = own[i]
			}
		}()
	}
	wg.Wait()
	out := make([]agentCard, 0, len(found))
	for _, c := range found {
		if c.id() != "" {
			out = append(out, c)
		}
	}
	return out
}

// songParts is a named song's title and singer, as words: "Mưa Hồng -
// Trịnh Công Sơn" is "mua hong" by "trinh cong son".
func songParts(song string) (title, singer []string) {
	t, s, _ := strings.Cut(song, " - ")
	return titleWords(t), titleWords(s)
}

// fitPlan keeps the cards of one source that answer what was asked: the
// artist's own when one was named (the name whole, in the title or as the
// channel: "Quang Lê" is not "Lê Quang Hào"), no karaoke unless asked for, and
// within the length asked for, a video of unknown length left out then. The
// most viewed first when the best or hottest was asked for. A film is held
// to neither, and a channel asked for by name is all its own.
func fitPlan(plan agentPlan, source string, cards []agentCard) []agentCard {
	if source == sourceFilms || len(cards) == 0 {
		return cards
	}
	artist := titleWords(plan.Artist)
	unasked := unaskedIn(plan.YouTube + " " + plan.Library)
	accented := accentedWords(plan.Library)
	libraryWords := contentWords(plan.Library)
	out := make([]agentCard, 0, len(cards))
	for _, c := range cards {
		v := c.Video
		if v != nil && len(artist) > 0 && source != sourceChannel && !hasPhrase(v.Title+" "+v.ChannelName, artist) {
			continue
		}
		if v != nil && unasked(v.Title) {
			continue
		}
		if v != nil && plan.year != 0 && namesAnotherYear(v.Title, plan.year) {
			continue
		}
		// The library's search matches any one word and is blind to accents:
		// "nhạc mới 2026" found every video with "nhạc" in it, and "hài"
		// (comedy) found "Hai vụ tai nạn" (two accidents).
		if v != nil && source == sourceLibrary && (!hasWords(v.Title+" "+v.ChannelName, libraryWords) || misreadsAccents(v.Title+" "+v.ChannelName, accented)) {
			continue
		}
		out = append(out, c)
	}
	if plan.Order == "popular" && source == sourceYouTube {
		sort.SliceStable(out, func(i, j int) bool { return out[i].Video.ViewCount > out[j].Video.ViewCount })
	}
	fitted := ofLength(out, plan.MinMinutes*60, plan.MaxMinutes*60)
	// YouTube answers a feeling ("nhạc buồn để ngủ") with hour-long mixes
	// only; an answer of them is better than none.
	if plan.lengthOfASong {
		for _, c := range out {
			if !slices.ContainsFunc(fitted, func(f agentCard) bool { return f.id() == c.id() }) {
				c.mix = true
				fitted = append(fitted, c)
			}
		}
	}
	return fitted
}

// unaskedIn reports, for a title, whether it is what asked never asked for:
// karaoke, or a backing track to sing over, which is not the song.
func unaskedIn(asked string) func(title string) bool {
	karaoke := hasWords(asked, []string{"karaoke"})
	beat := hasWords(asked, []string{"beat"})
	return func(title string) bool {
		return (!karaoke && hasWords(title, []string{"karaoke"})) || (!beat && hasWords(title, []string{"beat"}))
	}
}

// withoutMixes is each source's songs alone.
func withoutMixes(groups map[string][]agentCard) map[string][]agentCard {
	out := make(map[string][]agentCard, len(groups))
	for source, cards := range groups {
		songs := slices.DeleteFunc(slices.Clone(cards), func(c agentCard) bool { return c.mix })
		if len(songs) > 0 {
			out[source] = songs
		}
	}
	return out
}

// agentFewSongs is fewer songs than a playlist is worth.
const agentFewSongs = 5

// agentSongLeastViews is the fewest views of an upload that may stand for a
// named song.
const agentSongLeastViews = 10_000

// agentSongAnySingerViews is the fewest views of another singer's upload
// that may stand for a song named with the wrong singer.
const agentSongAnySingerViews = 100_000

// ofLength keeps the videos between shortest and longest seconds (0 is no
// bound). When none is, the nearest within lengthSlack of the bounds are
// kept instead, nearest first: "2-3 phút" of a singer whose songs run four
// is answered with the four-minute ones, not with nothing.
func ofLength(cards []agentCard, shortest, longest int) []agentCard {
	if shortest <= 0 && longest <= 0 {
		return cards
	}
	off := func(c agentCard) int {
		d := int(c.Video.DurationSeconds)
		switch {
		case shortest > 0 && d < shortest:
			return shortest - d
		case longest > 0 && d > longest:
			return d - longest
		}
		return 0
	}
	var within, near []agentCard
	for _, c := range cards {
		if c.Video == nil {
			within = append(within, c)
			continue
		}
		if c.Video.DurationSeconds <= 0 {
			continue
		}
		switch o := off(c); {
		case o == 0:
			within = append(within, c)
		case o <= lengthSlack:
			near = append(near, c)
		}
	}
	if len(within) > 0 {
		return within
	}
	sort.SliceStable(near, func(i, j int) bool { return off(near[i]) < off(near[j]) })
	return near
}

// hasWords reports whether every one of words is a word of text, accents
// and case aside.
func hasWords(text string, words []string) bool {
	have := " " + strings.Join(titleWords(text), " ") + " "
	for _, w := range words {
		if !strings.Contains(have, " "+w+" ") {
			return false
		}
	}
	return true
}

// fillerWords say how good or how new, or that it is music or a video, and
// are seldom in a title that is all of those: "hài hay" is answered by
// "HÀI TẾT 2027 - HOÀI LINH". Folded, as titleWords gives them.
var fillerWords = map[string]bool{
	"hay": true, "nhat": true, "moi": true, "hot": true, "top": true, "nhung": true, "cac": true, "cua": true,
	"nhac": true, "bai": true, "hat": true, "video": true, "clip": true, "va": true, "cho": true, "nghe": true, "xem": true,
	"best": true, "new": true, "latest": true, "music": true, "song": true, "songs": true, "videos": true, "the": true, "of": true,
}

// contentWords is q's words that say what it is about, the filler left out.
func contentWords(q string) []string {
	var out []string
	for _, w := range titleWords(q) {
		if !fillerWords[w] {
			out = append(out, w)
		}
	}
	return out
}

// accentedWords is the words of q written with accents, as written:
// "video hài hay" is ["hài"].
func accentedWords(q string) []string {
	var out []string
	for _, w := range accentWords(q) {
		if foldVietnamese(w) != w {
			out = append(out, w)
		}
	}
	return out
}

// misreadsAccents reports whether text holds one of words only with other
// accents: "hai" where "hài" was asked. A word it lacks altogether is no
// misreading (the library matches any word of the query), and a text
// written with no accents at all cannot tell "hài" from "hai".
func misreadsAccents(text string, words []string) bool {
	have := accentWords(text)
	joined := strings.Join(have, " ")
	if len(words) == 0 || foldVietnamese(joined) == joined {
		return false
	}
	exact := " " + joined + " "
	folded := " " + foldVietnamese(joined) + " "
	for _, w := range words {
		if strings.Contains(folded, " "+foldVietnamese(w)+" ") && !strings.Contains(exact, " "+w+" ") {
			return true
		}
	}
	return false
}

// accentWords is s's words in lower case, accents kept and composed.
func accentWords(s string) []string {
	return strings.FieldsFunc(norm.NFC.String(strings.ToLower(s)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// hasPhrase reports whether words appear together and in order in text,
// accents and case aside.
func hasPhrase(text string, words []string) bool {
	have := " " + strings.Join(titleWords(text), " ") + " "
	return strings.Contains(have, " "+strings.Join(words, " ")+" ")
}

// youTubeAsk is how many results YouTube is asked for: more when some
// will be filtered away or a playlist wants twenty.
func youTubeAsk(plan agentPlan) int {
	if plan.Artist != "" || plan.MinMinutes > 0 || plan.MaxMinutes > 0 || plan.Intent == intentPlaylist {
		return agentYouTubeAskFiltered
	}
	return agentYouTubeAsk
}

// answerCards is the answer as it stands: every source's cards merged in
// the plan's order of sources, or, when the newest were asked for, newest
// first whatever found them (a video of no known date last): the library is
// searched first and its old videos filled the answer before the year's.
func answerCards(groups map[string][]agentCard, plan agentPlan) []agentCard {
	limit := cardLimit(plan.Intent)
	if plan.Order != "recent" {
		return mergeCards(groups, limit, sourceOrderFor(plan))
	}
	all := mergeCards(groups, 0, sourceOrderFor(plan))
	sort.SliceStable(all, func(i, j int) bool { return publishedOf(all[i]).After(publishedOf(all[j])) })
	return all[:min(limit, len(all))]
}

// publishedOf is a card's upload time; zero for a film or a video of no
// known date.
func publishedOf(c agentCard) time.Time {
	if c.Video == nil {
		return time.Time{}
	}
	at, err := time.Parse(time.RFC3339, c.Video.PublishedAt)
	if err != nil {
		return time.Time{}
	}
	return at
}

// mergeCards is the one list shown: the sources in order, each card once,
// cut to limit (0 is no limit).
func mergeCards(groups map[string][]agentCard, limit int, order []string) []agentCard {
	seen := map[string]bool{}
	out := []agentCard{}
	for _, source := range order {
		for _, c := range groups[source] {
			id := c.id()
			// One title of one channel once: a compilation uploaded four
			// times under one name filled four of the first five cards.
			title := id
			if c.Video != nil {
				title = "title:" + foldVietnamese(c.Video.Title+"\x00"+c.Video.ChannelName)
			}
			if id == "" || seen[id] || seen[title] {
				continue
			}
			seen[id] = true
			seen[title] = true
			out = append(out, c)
			if len(out) == limit {
				return out
			}
		}
	}
	return out
}

// factsOf is what the cards cannot say on their own: whether the film asked
// about is here, whether the channel asked about exists, or that nothing was
// found anywhere.
func factsOf(plan agentPlan, groups map[string][]agentCard, channelMissing bool) []agentEvent {
	var facts []agentEvent
	if plan.Films != "" && plan.Intent != intentPlaylist {
		if films := groups[sourceFilms]; len(films) > 0 {
			facts = append(facts, agentEvent{Type: "fact", Fact: factFilmFound, Name: films[0].title()})
		} else {
			facts = append(facts, agentEvent{Type: "fact", Fact: factFilmMissing, Name: plan.Films})
		}
	}
	if channelMissing {
		facts = append(facts, agentEvent{Type: "fact", Fact: factChannelMissing, Name: plan.Channel})
	}
	if len(mergeCards(groups, 1, sourceOrder)) == 0 {
		facts = append(facts, agentEvent{Type: "fact", Fact: factNothing})
	}
	return facts
}

// autoOpenID is the card to open without being chosen: only when the person
// asked to watch it now and exactly one thing answers — the one film by that
// title, or else the one library video whose title holds every word asked for.
// Anything less sure is shown, not opened.
func autoOpenID(plan agentPlan, groups map[string][]agentCard) string {
	if !plan.Open {
		return ""
	}
	// Already in the order asked: the most viewed, or the one pointed at.
	if shown := groups[sourceEarlier]; len(shown) > 0 {
		return shown[0].id()
	}
	if films := groups[sourceFilms]; len(films) == 1 {
		return films[0].id()
	}
	if len(groups[sourceFilms]) > 1 {
		return ""
	}
	words := strings.Fields(foldVietnamese(firstNonEmpty(plan.Library, plan.YouTube)))
	if len(words) == 0 {
		return ""
	}
	var match string
	for _, c := range groups[sourceLibrary] {
		title := foldVietnamese(c.title())
		all := true
		for _, w := range words {
			if !strings.Contains(title, w) {
				all = false
				break
			}
		}
		if all {
			if match != "" {
				return ""
			}
			match = c.id()
		}
	}
	return match
}

// aboutQuery keeps the library videos whose titles hold most of the words
// asked for. The catalog's search matches any word, so a film's name brings
// every title that shares one ("Mật Danh: Kế Toán 2" found "Thách thức danh
// hài 5 | Tập 2"). Only for a lookup of one thing: a mood ("nhạc êm dịu nhẹ
// nhàng") is meant to match loosely.
func aboutQuery(cards []agentCard, query string) []agentCard {
	words := titleWords(query)
	if len(words) == 0 {
		return cards
	}
	var out []agentCard
	for _, c := range cards {
		have := " " + strings.Join(titleWords(c.title()), " ") + " "
		hits := 0
		for _, w := range words {
			if strings.Contains(have, " "+w+" ") {
				hits++
			}
		}
		if hits*2 > len(words) {
			out = append(out, c)
		}
	}
	return out
}

// titleWords is a title folded to its words: no accents, no case, no
// punctuation, so "Mật Danh: Kế Toán 2" is "mat danh ke toan 2".
func titleWords(s string) []string {
	return strings.FieldsFunc(foldVietnamese(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// isExactTitle reports whether a question is a title and nothing more,
// accents, case, punctuation and a leading "phim" aside.
func isExactTitle(question, title string) bool {
	q := strings.Join(titleWords(question), " ")
	q = strings.TrimPrefix(q, "phim ")
	t := strings.Join(titleWords(title), " ")
	return q != "" && q == t
}

// agentRequest is a question. App builds from before the gateway kept the
// conversation also send "history", which is ignored.
type agentRequest struct {
	Question string `json:"question"`
	// VideoID is the video the question is asked over, and PositionSeconds
	// where it was then; empty for a question of its own.
	VideoID         string  `json:"videoId"`
	PositionSeconds float64 `json:"positionSeconds"`
}

func (g *Gateway) handleAgentSearch(w http.ResponseWriter, r *http.Request) {
	var body agentRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	question := strings.TrimSpace(body.Question)
	if question == "" {
		http.Error(w, "no question", http.StatusBadRequest)
		return
	}
	userID := g.userID(r)
	profile, known := g.agentProfile(userID)
	tools := g.agentTools(r)
	thread := agentThread(profile, body.VideoID)
	tools.thread = thread
	stream := newAgentStream(w, agentHeartbeat)
	defer stream.close()
	var video *watchedVideo
	if body.VideoID != "" {
		v, err := g.watchedVideo(r.Context(), body.VideoID, body.PositionSeconds, wantsEnglish(r))
		if err != nil {
			g.logger.Warn("agent search: the video asked over", "video", body.VideoID, "error", err)
		}
		video = v
		tools.longAnswer = v != nil
	}

	var records []agentRecord
	if known {
		records = g.conversations().recent(thread, agentRecordsRead)
	}
	start := time.Now()
	var rec agentRecord
	if tools.pipeline.Pipeline == agentPipelineV1 && video == nil {
		rec = g.runAgentV1(r, question, records, tools, stream.emit)
	} else {
		q := agentQuestion{Question: question, Records: records, English: wantsEnglish(r), Now: start, Video: video}
		q.Taste, q.Following = tools.habits(r.Context())
		if known {
			q.Earlier = earlierAsks(g.conversations().recent(profile, agentRecordsRead+agentEarlierAsks*2), agentRecordsRead)
		}
		rec = runAgentV2(r.Context(), q, tools, tools, stream.emit)
	}
	if err := r.Context().Err(); err != nil {
		if !errors.Is(err, context.Canceled) {
			g.logger.Warn("agent search", "error", err)
		}
		return
	}
	if known {
		if err := g.conversations().add(thread, rec); err != nil {
			g.logger.Warn("agent search: keep turn", "error", err)
		}
	}
	// What was asked, looked up and shown, so a poor answer reported later
	// can be read from the log rather than guessed at.
	g.logger.Info("agent search", "ms", time.Since(start).Milliseconds(), "question", question, "video", body.VideoID,
		"history", len(records), "calls", callsLine(rec.Calls), "tools_ms", rec.toolTimes, "status", rec.Status, "answer", rec.Answer,
		"kind", rec.Kind, "cards", len(rec.Shown), "first", cardsLine(rec.Shown, 8))
	// A question is a taste signal like a typed search.
	go g.recordSignal(userID, recsysv1.SignalType_SIGNAL_TYPE_SEARCH, "", question, 0)
}

// runAgentV1 answers with the first agent, fed the kept conversation, and
// returns the turn to keep.
func (g *Gateway) runAgentV1(r *http.Request, question string, records []agentRecord, tools *gatewayAgentTools, emit func(agentEvent)) agentRecord {
	ask := agentAsk{
		Question: question,
		History:  turnsOf(records),
		English:  wantsEnglish(r),
		Now:      time.Now(),
		Taste:    tools.taste(r.Context()),
	}
	rec := agentRecord{At: ask.Now, Question: question, Kind: "videos"}
	runAgent(r.Context(), ask, tools, func(e agentEvent) {
		switch e.Type {
		case "reply":
			rec.Status = e.Text
		case "cards":
			rec.Shown = e.Cards
		case "answer":
			rec.Answer = e.Text
		case "done":
			for kind, intent := range kindIntent {
				if intent == e.Intent {
					rec.Kind = kind
				}
			}
			rec.Title = e.PlaylistTitle
		}
		emit(e)
	})
	return rec
}

// turnsOf is the kept conversation in the first agent's shape.
func turnsOf(records []agentRecord) []agentTurn {
	var turns []agentTurn
	for _, r := range records {
		turns = append(turns, agentTurn{Role: "user", Text: r.Question})
		turns = append(turns, agentTurn{Role: "agent", Text: firstNonEmpty(r.Answer, r.Status), Cards: r.Shown})
	}
	return turns
}

// agentTurnDTO is one kept turn as the overlay draws it.
type agentTurnDTO struct {
	Question string      `json:"question"`
	Answer   string      `json:"answer"`
	Kind     string      `json:"kind"`
	Intent   string      `json:"intent"`
	Title    string      `json:"title,omitempty"`
	Cards    []agentCard `json:"cards"`
	At       time.Time   `json:"at"`
}

// handleAgentConversation is the asker's last turns, oldest first, for the
// overlay to draw when it opens: over one video with ?video=.
func (g *Gateway) handleAgentConversation(w http.ResponseWriter, r *http.Request) {
	turns := []agentTurnDTO{}
	if profile, ok := g.agentProfile(g.userID(r)); ok {
		thread := agentThread(profile, r.URL.Query().Get("video"))
		for _, rec := range g.conversations().recent(thread, agentRecordsShown) {
			cards := rec.Shown
			if cards == nil {
				cards = []agentCard{}
			}
			turns = append(turns, agentTurnDTO{
				Question: rec.Question,
				Answer:   firstNonEmpty(rec.Answer, rec.Status),
				Kind:     rec.Kind,
				Intent:   kindIntent[rec.Kind],
				Title:    rec.Title,
				Cards:    cards,
				At:       rec.At,
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"turns": turns})
}

// cardsLine is the first n cards in a line of the log: source, views,
// minutes and title.
func cardsLine(cards []agentCard, n int) string {
	parts := make([]string, 0, n)
	for _, c := range cards[:min(n, len(cards))] {
		if c.Video == nil {
			parts = append(parts, c.Source+" "+c.title())
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %d %dm %s", c.Source, c.Video.ViewCount, c.Video.DurationSeconds/60, c.title()))
	}
	return strings.Join(parts, " | ")
}
