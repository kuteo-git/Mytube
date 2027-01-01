package api

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	ingestv1 "github.com/lucnguyen/local-youtube/gen/go/ingest/v1"
)

// The agent's tools: every place it can look, declared once with the schema
// the model reads and the code that runs it. The first call's tool list and
// the second call's candidates are both built from this registry, so a new
// source is one entry here.

// agentTool is one tool.
type agentTool struct {
	name        string
	description string
	// JSON schema properties and the required ones.
	properties map[string]any
	required   []string
	// A plugin's tool that reads, or changes, something at home: a turn
	// that only looked gets a second round to change what it found.
	looksAtHome, changesHome bool
	// budget is how long the tool may take; 0 is agentToolBudget.
	budget time.Duration
	run    func(ctx context.Context, env agentEnv, args json.RawMessage) toolResult
}

// toolResult is what a tool found: cards to choose from, and words the
// answer may use (a web answer, "no channel is called that").
type toolResult struct {
	Cards []agentCard
	Text  string
	// refused is a service that would not take what it was asked (refusedArgs).
	refused bool
	// Pending: a plugin action kept for the person's yes, not run.
	Pending *agentPending
	// Episodes: a whole series, told as it is with no second model call.
	Episodes *episodeList
	// Opening: which of Episodes is opened, when they asked to open it.
	Opening *episodeOpening
	// took is how long the tool ran, for the log.
	took time.Duration
}

// agentEnv is what a tool reaches while it runs.
type agentEnv struct {
	// tools is this question's tool set: the registry, the plugins, and
	// confirm_action when the last turn left an action waiting.
	tools   []agentTool
	src     agentTools
	records []agentRecord
	q       agentQuestion
}

func (t agentTool) schema() toolSchema {
	params := map[string]any{"type": "object", "properties": t.properties}
	if len(t.required) > 0 {
		params["required"] = t.required
	}
	return toolSchema{Type: "function", Function: toolFunction{Name: t.name, Description: t.description, Parameters: params}}
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

func enum(desc string, values ...string) map[string]any {
	return map[string]any{"type": "string", "enum": values, "description": desc}
}

func integer(desc string) map[string]any {
	return map[string]any{"type": "integer", "description": desc}
}

// Results asked of YouTube per search: enough to sort by views or date, or
// to leave out what is too long, and still have ten.
const agentYouTubeFetch = 30

var agentRegistry = []agentTool{
	{
		name: "search_youtube",
		description: "Search YouTube. Write the query in the language the videos are likely in (Vietnamese for Vietnamese content), short and specific, " +
			"never with a length or a date in it. order: popular for best/hottest/most viewed, recent for newest, else relevant. " +
			"within: how recently uploaded, whenever the question is about a time (\"hôm nay\", \"tuần này\", \"tháng này\", \"năm nay\") " +
			"or wants news or what is new: today for today's news or \"mới nhất\", week for \"tuần này\" or hot right now.",
		properties: map[string]any{
			"query":       str("the search words"),
			"order":       enum("how to sort", "relevant", "popular", "recent"),
			"within":      enum("uploaded within", "any", "today", "week", "month", "year"),
			"min_minutes": integer("shortest length wanted in minutes, 0 for none"),
			"max_minutes": integer("longest length wanted in minutes, 0 for none; 10 when they want songs rather than compilations"),
		},
		required: []string{"query"},
		run: func(ctx context.Context, env agentEnv, raw json.RawMessage) toolResult {
			var a struct {
				Query      string `json:"query"`
				Order      string `json:"order"`
				MinMinutes int    `json:"min_minutes"`
				MaxMinutes int    `json:"max_minutes"`
				Within     string `json:"within"`
			}
			if json.Unmarshal(raw, &a) != nil || strings.TrimSpace(a.Query) == "" {
				return toolResult{Text: "search_youtube: no query"}
			}
			found := func(w uploadWindow) ([]agentCard, error) {
				cards, err := env.src.youtube(ctx, withoutLength(a.Query), w.wire, agentYouTubeFetch)
				return ofLength(sortedBy(cards, a.Order), a.MinMinutes*60, a.MaxMinutes*60), err
			}
			window := uploadWindowNamed(a.Within)
			// A quiet day is answered by the week, said as such. Both are
			// asked at once: one after the other, the pair outran the
			// tool's budget and lost the first listing too.
			wider, widens := window.wider()
			type listing struct {
				cards []agentCard
				err   error
			}
			week := make(chan listing, 1)
			if widens {
				go func() {
					cards, err := found(wider)
					week <- listing{cards, err}
				}()
			}
			cards, err := found(window)
			if widens && len(cards) < agentFewFresh {
				if more := <-week; more.err == nil && len(more.cards) > len(cards) {
					return toolResult{Cards: more.cards, Text: fmt.Sprintf("Few videos were uploaded %s; these are from %s.", window.said, wider.said)}
				}
			}
			if err != nil {
				return toolResult{Text: "search_youtube failed"}
			}
			return toolResult{Cards: cards}
		},
	},
	{
		name:        "search_library",
		description: "Search the household's own library (videos already saved) by title, channel and meaning: finds a video described in other words too.",
		properties:  map[string]any{"query": str("the search words")},
		required:    []string{"query"},
		run: func(ctx context.Context, env agentEnv, raw json.RawMessage) toolResult {
			var a struct {
				Query string `json:"query"`
			}
			if json.Unmarshal(raw, &a) != nil || strings.TrimSpace(a.Query) == "" {
				return toolResult{Text: "search_library: no query"}
			}
			cards, err := env.src.library(ctx, a.Query)
			if err != nil {
				return toolResult{Text: "search_library failed"}
			}
			return toolResult{Cards: cards}
		},
	},
	{
		name: "search_transcripts",
		description: "Search what is SAID inside the library's videos (their captions), for a question about content: a fact, a topic, a claim, " +
			"\"the video where someone explains X\". Each result opens at the second it is said. Give what is said as a short statement, " +
			"in Vietnamese and in English: the captions are in either.",
		properties: map[string]any{"query": str("what is said, in Vietnamese"), "english": str("the same in English")},
		required:   []string{"query", "english"},
		run: func(ctx context.Context, env agentEnv, raw json.RawMessage) toolResult {
			var a struct {
				Query   string `json:"query"`
				English string `json:"english"`
			}
			if json.Unmarshal(raw, &a) != nil || strings.TrimSpace(a.Query+a.English) == "" {
				return toolResult{Text: "search_transcripts: no query"}
			}
			var found [][]agentCard
			failed := 0
			for _, q := range uniqueQueries(a.English, a.Query) {
				cards, err := env.src.transcripts(ctx, q)
				if err != nil {
					failed++
					continue
				}
				found = append(found, cards)
			}
			if len(found) == 0 && failed > 0 {
				return toolResult{Text: "search_transcripts is not available now"}
			}
			cards := interleave(found...)
			if len(cards) == 0 {
				return toolResult{Text: "No passage in the library's captions says that."}
			}
			return toolResult{Cards: cards}
		},
	},
	{
		name: "search_songs",
		description: "Find particular songs on YouTube, each searched on its own: for a playlist of an artist, a genre or an era, name up to 12 real songs " +
			"you are sure exist, as \"title - singer\" with the singer of the best-known recording. Not for a mood or an activity alone: search_youtube finds those better.",
		properties: map[string]any{"songs": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "\"title - singer\", at most 12"}},
		required:   []string{"songs"},
		run: func(ctx context.Context, env agentEnv, raw json.RawMessage) toolResult {
			var a struct {
				Songs []string `json:"songs"`
			}
			if json.Unmarshal(raw, &a) != nil {
				return toolResult{Text: "search_songs: no songs"}
			}
			return toolResult{Cards: songCandidates(ctx, env.src, cleanSongs(a.Songs))}
		},
	},
	{
		name: "music_chart",
		description: "This week's top songs chart. market: us for American, US-UK or English-language music, global for foreign or international music, vn for Vietnamese. " +
			"Only for the hottest music in general now, never when an artist, a song, a genre or a past year is named.",
		properties: map[string]any{"market": enum("whose chart", "vn", "us", "global")},
		required:   []string{"market"},
		run: func(ctx context.Context, env agentEnv, raw json.RawMessage) toolResult {
			var a struct {
				Market string `json:"market"`
			}
			_ = json.Unmarshal(raw, &a)
			region := marketOf(a.Market, env.q.Question)
			cards, err := env.src.chart(ctx, region)
			if err != nil {
				return toolResult{Text: "music_chart failed"}
			}
			return toolResult{Cards: cards, Text: fmt.Sprintf("music_chart is the %s chart", chartName(region))}
		},
	},
	{
		name: "search_films",
		description: "The household's Plex movies and TV shows. query: a title as people know it. genre: a genre in Vietnamese as Plex names it " +
			"(\"Hành Động\", \"Hài\", \"Kinh Dị\", \"Hoạt Hình\", \"Tình Cảm\", \"Khoa Học Viễn Tưởng\", \"Gia Đình\"). " +
			"like: a title, for films like it (\"phim giống X\"). new: only what arrived this week. vietnamese: only films heard in Vietnamese " +
			"(\"có thuyết minh\", \"lồng tiếng\", for grandparents). max_minutes: only what fits the time they have (a show by its episodes). " +
			"All empty: films not watched yet. A film they are in the middle of or finished says so.",
		properties: map[string]any{
			"query":       str("a film or show title, or empty"),
			"genre":       str("a genre, or empty"),
			"like":        str("a film or show title, for films like it, or empty"),
			"new":         map[string]any{"type": "boolean", "description": "only films that arrived this week"},
			"vietnamese":  map[string]any{"type": "boolean", "description": "only films heard in Vietnamese"},
			"max_minutes": integer("longest a film or an episode may be, 0 for any"),
		},
		run: func(ctx context.Context, env agentEnv, raw json.RawMessage) toolResult {
			var a filmAsk
			_ = json.Unmarshal(raw, &a)
			if a.narrows() {
				cards, text, err := env.src.filmsAsked(ctx, a)
				if err != nil {
					return toolResult{Text: "search_films failed"}
				}
				return toolResult{Cards: cards, Text: text}
			}
			if g := strings.TrimSpace(a.Genre); g != "" && strings.TrimSpace(a.Query) == "" {
				cards, err := env.src.filmsOfGenre(ctx, g)
				if err != nil {
					return toolResult{Text: "search_films failed"}
				}
				if len(cards) == 0 {
					return toolResult{Text: fmt.Sprintf("Plex has no film in a genre called %q", g)}
				}
				return toolResult{Cards: cards}
			}
			if strings.TrimSpace(a.Query) == "" {
				cards, err := env.src.filmSuggestions(ctx)
				if err != nil {
					return toolResult{Text: "search_films failed"}
				}
				return toolResult{Cards: cards}
			}
			cards, err := env.src.films(ctx, a.Query)
			if err != nil {
				return toolResult{Text: "search_films failed"}
			}
			if len(cards) == 0 {
				return toolResult{Text: fmt.Sprintf("Plex has no film or show called %q", a.Query)}
			}
			return toolResult{Cards: cards}
		},
	},
	{
		name: "continue_watching",
		description: "What someone is in the middle of from the last 15 days: Plex movies and episodes (the next one too, and a new episode of a show they had caught up with), " +
			"long YouTube videos left half way, and the next part of a YouTube series they finished. Each says where it was left. " +
			"who: empty for the person asking, a member's name (\"Lượm đang xem gì\"), or everyone (\"cả nhà xem gì\": also films nobody has started).",
		properties: map[string]any{
			"who":         str("empty, a member's name, or everyone"),
			"max_minutes": integer("the time they have in minutes (\"còn 40 phút\"), 0 for any: keeps only what fits by its time left"),
		},
		run: func(ctx context.Context, env agentEnv, raw json.RawMessage) toolResult {
			var a struct {
				Who        string `json:"who"`
				MaxMinutes int    `json:"max_minutes"`
			}
			_ = json.Unmarshal(raw, &a)
			cards, text, err := env.src.continuing(ctx, whoAsked(a.Who, env.q.Question), a.MaxMinutes)
			if err != nil {
				return toolResult{Text: "continue_watching failed"}
			}
			return toolResult{Cards: cards, Text: text}
		},
	},
	{
		name: episodesTool,
		description: "The whole list of a series' episodes, numbered from the first, to pick one from: \"toàn bộ danh sách của phim X\", \"danh sách tập phim X\", " +
			"\"cho xem tất cả các tập X\", \"phim X có mấy tập\". YouTube series and Plex shows alike. It is shown and told by itself: call no other tool with it. " +
			"With open true it opens the series instead, at the episode they are in, the next ones playing after it: \"mở phim X\", \"coi X\", \"mở tập 5 phim X\".",
		properties: map[string]any{
			"title":   str("the series' name alone, spelled right, with no \"phim\", \"tập\" or number; empty for the one they are watching (\"phim này\", \"bộ đang xem\")"),
			"season":  integer("the season (\"phần 2\"), 0 for all"),
			"open":    map[string]any{"type": "boolean", "description": "true when they asked to open, play or watch it; false for its list"},
			"episode": integer("with open, the episode they named (\"tập 5\"), 0 when they named none"),
		},
		required: []string{"title"},
		budget:   agentEpisodesBudget,
		run: func(ctx context.Context, env agentEnv, raw json.RawMessage) toolResult {
			var a struct {
				Title   string `json:"title"`
				Season  int    `json:"season"`
				Open    bool   `json:"open"`
				Episode int    `json:"episode"`
			}
			if json.Unmarshal(raw, &a) != nil {
				return toolResult{Text: episodesTool + ": no title"}
			}
			if strings.TrimSpace(a.Title) == "" && env.q.Video != nil {
				a.Title = seriesName(env.q.Video.Title)
			}
			heard, unheard := heardEpisode(env.q.Question)
			if a.Open || strings.HasSuffix(plainWords(env.q.Question), "tap chinh") {
				a.Open, a.Episode = true, cmp.Or(a.Episode, heard)
			}
			if a.Open {
				if films := moviesCalled(ctx, env.src, a.Title); len(films) > 0 {
					return toolResult{Cards: films, Text: fmt.Sprintf("%s: %q is one film, in the household's Plex: open it", episodesTool, a.Title)}
				}
			}
			list, err := env.src.episodes(ctx, a.Title, a.Season)
			switch {
			case err != nil:
				return toolResult{Text: episodesTool + " failed"}
			case len(list.episodes) == 0 && a.Open:
				return toolResult{Text: fmt.Sprintf("%s: %q is not a series with episodes; answer from the other results", episodesTool, a.Title)}
			case len(list.episodes) == 0:
				return toolResult{Text: fmt.Sprintf("%s: found no series called %q; say so, and ask for its name again", episodesTool, a.Title)}
			}
			if !a.Open || unheard {
				return toolResult{Episodes: &list}
			}
			opening := list.opening()
			if a.Episode > 0 {
				var found bool
				if opening, found = list.openingAt(a.Season, a.Episode); !found {
					last := list.episodes[len(list.episodes)-1]
					return toolResult{Text: fmt.Sprintf("%s: found %s only up to episode %d, and no episode %d; say so", episodesTool, list.name, last.number, a.Episode)}
				}
			}
			return toolResult{Episodes: &list, Opening: &opening}
		},
	},
	{
		name: "stop_reminding",
		description: "Stop offering something they are in the middle of (\"đừng nhắc X nữa\", \"bỏ X khỏi đang xem\"): marks that movie, every episode of that show, " +
			"or that video as watched, straight away.",
		properties: map[string]any{"title": str("the film, show or video, as they named it")},
		required:   []string{"title"},
		run: func(ctx context.Context, env agentEnv, raw json.RawMessage) toolResult {
			var a struct {
				Title string `json:"title"`
			}
			if json.Unmarshal(raw, &a) != nil || strings.TrimSpace(a.Title) == "" {
				return toolResult{Text: "stop_reminding: no title"}
			}
			text, err := env.src.stopReminding(ctx, a.Title)
			if err != nil {
				return toolResult{Text: "stop_reminding failed"}
			}
			return toolResult{Text: text}
		},
	},
	{
		name: "find_channels",
		description: "Suggest channels for a topic or a kind of content (\"kênh nào hay về công nghệ\", \"kênh nấu ăn\", \"có kênh nào review xe\"), " +
			"from the household's library; or, with topic empty, the channels they watch most (\"các kênh hay coi\", \"mình hay xem kênh nào\"). Not for one named channel: channel_videos opens that.",
		properties: map[string]any{"topic": str("the topic, as search words; empty for the channels they watch most")},
		required:   []string{"topic"},
		run: func(ctx context.Context, env agentEnv, raw json.RawMessage) toolResult {
			var a struct {
				Topic string `json:"topic"`
			}
			if json.Unmarshal(raw, &a) != nil {
				return toolResult{Text: "find_channels: no topic"}
			}
			look := func() ([]agentCard, error) { return env.src.topicChannels(ctx, a.Topic) }
			if strings.TrimSpace(a.Topic) == "" {
				look = func() ([]agentCard, error) { return env.src.watchedChannels(ctx) }
			}
			cards, err := look()
			if err != nil {
				return toolResult{Text: "find_channels failed"}
			}
			return toolResult{Cards: cards}
		},
	},
	{
		name:        "channel_videos",
		description: "One channel's videos, when they ask for a channel (\"kênh X\") or what X uploaded lately. Not for a singer's songs: search for those.",
		properties: map[string]any{
			"channel": str("the channel's name"),
			"order":   enum("how to sort", "recent", "popular"),
		},
		required: []string{"channel"},
		run: func(ctx context.Context, env agentEnv, raw json.RawMessage) toolResult {
			var a struct {
				Channel string `json:"channel"`
				Order   string `json:"order"`
			}
			if json.Unmarshal(raw, &a) != nil || strings.TrimSpace(a.Channel) == "" {
				return toolResult{Text: "channel_videos: no channel"}
			}
			cards, found, err := env.src.channel(ctx, a.Channel, a.Order)
			switch {
			case err != nil:
				return toolResult{Text: "channel_videos failed"}
			case !found:
				return toolResult{Text: fmt.Sprintf("no channel is called %q", a.Channel)}
			}
			return toolResult{Cards: cards}
		},
	},
	{
		name: "watch_history",
		description: "What this person already watched (the history starts in July 2026): on one day (\"hôm qua xem gì\", \"hôm kia coi phim gì\", \"thứ hai xem gì\", \"ngày 20 xem gì\"), " +
			"over a few days (\"cuối tuần rồi xem gì\"), or lately, newest first, with both dates empty. Whenever they name a day, give it.",
		properties: map[string]any{
			"day":      str("the day, or the first of several, YYYY-MM-DD, or empty for lately"),
			"last_day": str("the last of several days, YYYY-MM-DD, or empty for the one day"),
		},
		run: func(ctx context.Context, env agentEnv, raw json.RawMessage) toolResult {
			var a struct {
				Day     string `json:"day"`
				LastDay string `json:"last_day"`
			}
			_ = json.Unmarshal(raw, &a)
			now := env.q.Now.In(vietnamTime)
			since, last := dayOf(a.Day, now), dayOf(a.LastDay, now)
			if since.IsZero() && strings.TrimSpace(a.Day+a.LastDay) != "" {
				return toolResult{Text: "watch_history could not read that day: say you could not tell which day they mean"}
			}
			var until time.Time
			when := "lately, the latest first"
			if !since.IsZero() {
				if last.Before(since) {
					last = since
				}
				until = last.AddDate(0, 0, 1)
				when = "on " + since.Format("Monday 2006-01-02")
				if last.After(since) {
					when += " to " + last.Format("Monday 2006-01-02")
				}
			}
			cards, err := env.src.history(ctx, since, until)
			switch {
			case err != nil:
				return toolResult{Text: "watch_history failed"}
			case len(cards) == 0:
				return toolResult{Text: "watch_history: they watched nothing " + when}
			case !since.IsZero():
				var runs string
				cards, runs = bySeries(cards)
				when += ", each with how long it was watched"
				if runs != "" {
					when += "\nEvery episode of a series watched then, to say in the person's language as they are, each series with one citation, its first card's:\n" + runs
				}
			}
			if v := env.q.Video; v != nil {
				for i := range cards {
					if cards[i].id() == v.ID {
						cards[i].note = strings.TrimPrefix(cards[i].note+", playing now", ", ")
					}
				}
			}
			return toolResult{Cards: cards, Text: "watch_history is what they watched " + when}
		},
	},
	{
		name: "most_watched",
		description: "What this person watched the most, ranked by time spent, in a period: \"xem nhiều nhất tuần này\", \"top video tháng 11\", \"năm nay hay nghe bài gì\". " +
			"Dates as YYYY-MM-DD; until is the day after the period ends. Leave both empty for all time. History is kept since July 2026.",
		properties: map[string]any{"since": str("first day, YYYY-MM-DD, or empty"), "until": str("the day after the last, YYYY-MM-DD, or empty")},
		run: func(ctx context.Context, env agentEnv, raw json.RawMessage) toolResult {
			var a struct {
				Since string `json:"since"`
				Until string `json:"until"`
			}
			_ = json.Unmarshal(raw, &a)
			since, until := dayOf(a.Since, env.q.Now), dayOf(a.Until, env.q.Now)
			cards, err := env.src.mostWatched(ctx, since, until)
			if err != nil {
				return toolResult{Text: "most_watched failed"}
			}
			period := "of all time, not just today"
			if !since.IsZero() || !until.IsZero() {
				period = fmt.Sprintf("from %s to %s", dayText(since, "the start"), dayText(until, "now"))
			}
			if len(cards) == 0 {
				return toolResult{Text: "most_watched found nothing watched " + period}
			}
			return toolResult{Cards: cards, Text: "most_watched is ranked by how long this person watched each, never by its views, " + period + ". Pick the first ten, in this order, and name the first three; asked for songs, only the songs and music videos among all of them. It is a list to look at: open nothing unless they asked to play it."}
		},
	},
	{
		name: "missed_videos",
		description: "The app's Missed page (\"Bỏ lỡ\"): videos the channels this person follows posted lately that they have not watched. " +
			"order: popular for most viewed, recent for newest, else the page's own order.",
		properties: map[string]any{"order": enum("how to sort", "missed", "popular", "recent")},
		run: func(ctx context.Context, env agentEnv, raw json.RawMessage) toolResult {
			var a struct {
				Order string `json:"order"`
			}
			_ = json.Unmarshal(raw, &a)
			cards, hours, err := env.src.missed(ctx)
			if err != nil {
				return toolResult{Text: "missed_videos failed"}
			}
			if len(cards) == 0 {
				return toolResult{Text: fmt.Sprintf("missed_videos: nothing missed in the last %d hours", hours)}
			}
			found := fmt.Sprint(len(cards))
			if len(cards) >= maxMissedPageSize {
				found = "at least " + found
			}
			cards = sortedBy(cards, a.Order)
			order := "in the page's own order"
			switch a.Order {
			case "popular":
				order = "most viewed first"
			case "recent":
				order = "newest first"
			}
			cards = cards[:min(len(cards), agentCardLimit)]
			return toolResult{Cards: cards, Text: fmt.Sprintf("missed_videos: %s missed in the last %d hours, these are the first %d, %s: keep that order", found, hours, len(cards), order)}
		},
	},
	{
		name: "shown_videos",
		description: "The videos you showed earlier in this conversation, for a question about them (\"bài nào nhiều view nhất\", \"cái thứ 2\", \"mở cái mới nhất\"). " +
			"The server sorts them exactly; never sort or count them yourself.",
		properties: map[string]any{
			"turns_back": integer("0 for the last answer that showed something, 1 for the one before"),
			"order":      enum("how to sort", "shown", "popular", "recent", "shortest", "longest"),
		},
		run: func(_ context.Context, env agentEnv, raw json.RawMessage) toolResult {
			var a struct {
				TurnsBack int    `json:"turns_back"`
				Order     string `json:"order"`
			}
			_ = json.Unmarshal(raw, &a)
			shown := shownBefore(env.records, a.TurnsBack)
			if len(shown) == 0 {
				return toolResult{Text: "nothing was shown before"}
			}
			return toolResult{Cards: sortedShown(shown, a.Order)}
		},
	},
	{
		name:        "web_search",
		description: "Search the web, for real-world facts and news outside the app: weather, prices, results, release dates, \"has X come out yet\".",
		properties:  map[string]any{"query": str("the search words")},
		required:    []string{"query"},
		run: func(ctx context.Context, env agentEnv, raw json.RawMessage) toolResult {
			var a struct {
				Query string `json:"query"`
			}
			if json.Unmarshal(raw, &a) != nil || strings.TrimSpace(a.Query) == "" {
				return toolResult{Text: "web_search: no query"}
			}
			found, err := env.src.web(ctx, a.Query)
			if err != nil || len(found) == 0 {
				return toolResult{Text: "web_search found nothing"}
			}
			var b strings.Builder
			b.WriteString("web_search results:\n")
			for i, r := range found {
				fmt.Fprintf(&b, "%d. %s: %s\n", i+1, r.Title, r.Snippet)
			}
			return toolResult{Text: b.String()}
		},
	},
}

func agentToolSchemas(tools []agentTool) []toolSchema {
	out := make([]toolSchema, 0, len(tools))
	for _, t := range tools {
		out = append(out, t.schema())
	}
	return out
}

// toolsFor is one question's tools.
func toolsFor(ctx context.Context, q agentQuestion, src agentTools) []agentTool {
	tools := append(append([]agentTool(nil), agentRegistry...), pluginAgentTools(src.plugins(ctx))...)
	tools = append(tools, serviceAgentTools(src.services())...)
	if q.Video != nil {
		tools = append(tools, videoTools...)
	}
	if actions, ok := pendingOf(q.Records, q.Now); ok {
		tools = append(tools, confirmTool(actions))
	}
	return tools
}

func agentToolNamed(tools []agentTool, name string) (agentTool, bool) {
	for _, t := range tools {
		if t.name == name {
			return t, true
		}
	}
	return agentTool{}, false
}

func chartName(r chartRegion) string {
	switch r {
	case regionUS:
		return "United States"
	case regionGlobal:
		return "global"
	}
	return "Vietnam"
}

// sortedBy re-sorts one search's results: YouTube's own order is relevance.
func sortedBy(cards []agentCard, order string) []agentCard {
	out := slices.Clone(cards)
	switch order {
	case "popular":
		sort.SliceStable(out, func(i, j int) bool { return viewsOf(out[i]) > viewsOf(out[j]) })
	case "recent":
		sort.SliceStable(out, func(i, j int) bool { return publishedOf(out[i]).After(publishedOf(out[j])) })
	}
	return out
}

// shownBefore is what an earlier answer showed: turnsBack answers that showed
// something before the last one.
func shownBefore(records []agentRecord, turnsBack int) []agentCard {
	for i := len(records) - 1; i >= 0; i-- {
		if len(records[i].Shown) == 0 {
			continue
		}
		if turnsBack <= 0 {
			return records[i].Shown
		}
		turnsBack--
	}
	return nil
}

func sortedShown(cards []agentCard, order string) []agentCard {
	if order == "popular" || order == "recent" {
		return sortedBy(cards, order)
	}
	out := slices.Clone(cards)
	length := func(c agentCard) int32 {
		if c.Video == nil {
			return 0
		}
		return c.Video.DurationSeconds
	}
	switch order {
	case "shortest":
		sort.SliceStable(out, func(i, j int) bool { return length(out[i]) < length(out[j]) })
	case "longest":
		sort.SliceStable(out, func(i, j int) bool { return length(out[i]) > length(out[j]) })
	}
	return out
}

// agentSongPicks is how many uploads of one named song are offered.
const agentSongPicks = 2

// songCandidates searches each named song on its own and offers its most
// viewed uploads whose titles hold the song's title. Which one stands for
// the song, and whether a cover by another singer will do, is the second
// call's choice: it sees singer and views.
func songCandidates(ctx context.Context, src agentTools, songs []string) []agentCard {
	found := make([][]agentCard, len(songs))
	var wg sync.WaitGroup
	for i, song := range songs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cards, err := src.youtube(ctx, song, ingestv1.UploadedWithin_UPLOADED_WITHIN_UNSPECIFIED, agentSongAsk)
			if err != nil {
				return
			}
			title, _ := songParts(song)
			var fits []agentCard
			for _, c := range cards {
				if c.Video != nil && hasWords(c.Video.Title, title) {
					fits = append(fits, c)
				}
			}
			found[i] = sortedBy(fits, "popular")[:min(agentSongPicks, len(fits))]
		}()
	}
	wg.Wait()
	var out []agentCard
	for _, cards := range found {
		out = append(out, cards...)
	}
	return out
}

// dayOf reads YYYY-MM-DD as midnight in the household's zone; the zero time
// for anything else, which leaves that side of a range open.
func dayOf(text string, now time.Time) time.Time {
	day, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(text), now.Location())
	if err != nil {
		return time.Time{}
	}
	return day
}

func dayText(t time.Time, open string) string {
	if t.IsZero() {
		return open
	}
	return t.Format("2006-01-02")
}

// uniqueQueries is the non-empty queries, each once.
func uniqueQueries(queries ...string) []string {
	var out []string
	for _, q := range queries {
		q = strings.TrimSpace(q)
		if q != "" && !slices.Contains(out, q) {
			out = append(out, q)
		}
	}
	return out
}

// interleave takes the lists' first cards, then their second, each card once.
func interleave(lists ...[]agentCard) []agentCard {
	var out []agentCard
	seen := map[string]bool{}
	for i := 0; ; i++ {
		more := false
		for _, l := range lists {
			if i < len(l) {
				more = true
				if !seen[l[i].id()] {
					seen[l[i].id()] = true
					out = append(out, l[i])
				}
			}
		}
		if !more {
			return out
		}
	}
}

// uploadWindow is how recently a searched video was uploaded: what the
// model names, what ingest is sent, and how it is said to the model.
type uploadWindow struct {
	name, said string
	wire       ingestv1.UploadedWithin
}

var uploadWindows = []uploadWindow{
	{"today", "today", ingestv1.UploadedWithin_UPLOADED_WITHIN_TODAY},
	{"week", "this week", ingestv1.UploadedWithin_UPLOADED_WITHIN_WEEK},
	{"month", "this month", ingestv1.UploadedWithin_UPLOADED_WITHIN_MONTH},
	{"year", "this year", ingestv1.UploadedWithin_UPLOADED_WITHIN_YEAR},
}

// agentFewFresh is how many recent videos are too few to answer with, so
// the next wider window is asked too.
const agentFewFresh = 3

func uploadWindowNamed(name string) uploadWindow {
	for _, w := range uploadWindows {
		if w.name == name {
			return w
		}
	}
	return uploadWindow{name: "any", said: "at any time"}
}

// wider is the next window out; today widens to the week only, the rest
// are wide enough to answer with what they hold.
func (w uploadWindow) wider() (uploadWindow, bool) {
	if w.name == "today" {
		return uploadWindows[1], true
	}
	return uploadWindow{}, false
}
