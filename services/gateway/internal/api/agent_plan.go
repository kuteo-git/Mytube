package api

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// agentTurn is one earlier turn of the conversation in the first agent's
// shape, made from the kept turns (turnsOf).
type agentTurn struct {
	// "user" or "agent".
	Role string
	Text string
	// The videos it showed, whole, so a question about them ("which has the
	// most views") is answered from them rather than by a new search.
	Cards []agentCard
}

// agentAsk is one question with everything the model is told around it.
type agentAsk struct {
	Question string
	History  []agentTurn
	English  bool
	Now      time.Time
	// A line naming what this profile has been watching; empty when unknown.
	Taste string
}

// The intents a plan can carry. Anything else the model invents is read as find.
const (
	intentFind     = "find"
	intentChannel  = "channel"
	intentFilm     = "film"
	intentPlaylist = "playlist"
	intentNews     = "news"
	intentChat     = "chat"
)

// agentPlan is the model's one answer: what to say, and where to look.
type agentPlan struct {
	Intent string `json:"intent"`
	Reply  string `json:"reply"`
	// The person asked to play it now.
	Open    bool   `json:"open"`
	Library string `json:"library"`
	YouTube string `json:"youtube"`
	Films   string `json:"films"`
	Channel string `json:"channel"`
	// relevant, popular or recent.
	Order   string `json:"order"`
	History bool   `json:"history"`
	Chart   bool   `json:"chart"`
	Web     string `json:"web"`
	// A playlist's name, when the intent is playlist.
	PlaylistTitle string `json:"playlistTitle"`
	// The singer, band or creator asked about, spelled as they are known;
	// every video shown must be theirs.
	Artist string `json:"artist"`
	// Where the music asked for is from: "vn", "us" or "global". Which
	// chart answers "the hottest".
	Market string `json:"market"`
	// Bounds on a video's length, in minutes; 0 is no bound.
	MinMinutes int `json:"minMinutes"`
	MaxMinutes int `json:"maxMinutes"`
	// The question is about the videos shown just before: they are the
	// answer, sorted by Order, or only those Pick numbers (from 1).
	Earlier bool  `json:"earlier"`
	Pick    []int `json:"pick"`
	// lengthOfASong is set when MaxMinutes is a song's length the question
	// never named (a playlist's own, or the model's guess): then mixes may
	// fill an answer songs cannot.
	lengthOfASong bool
	// year is the year the question names, 0 for none: a video whose title
	// names another year is not of it.
	year int
	// For a playlist, real songs that fit, "title - artist", each searched
	// on its own: a search for the mood finds two-hour mixes. Asked of the
	// model in a second call, beside the searches, so the plan stays quick.
	Songs []string `json:"-"`
}

// agentHistoryTurns is how many earlier turns go to the model: enough for "the
// second one" and "longer ones", few enough to keep the call quick.
const agentHistoryTurns = 6

const agentSystemPrompt = `You are the search agent of a household's private video app (a self-hosted YouTube library, plus the household's Plex films and TV shows). You talk like a close, cheerful friend: short, warm, a little playful, never formal.

For every message, answer with ONE JSON object and nothing else:
{
 "intent": "find" | "channel" | "film" | "playlist" | "news" | "chat",
 "reply": "1-2 short sentences to the person",
 "open": true when they ask to play/open/watch it now ("mở", "phát", "xem luôn"), else false,
 "library": "keywords to search the household library, or empty",
 "youtube": "a YouTube search query, or empty",
 "films": "a film or TV show title to look up in Plex, or empty",
 "channel": "a channel name when they ask about one channel's videos, or empty",
 "order": "relevant" | "popular" | "recent",
 "history": true when they want something they watched before,
 "chart": true when they want the hottest/most popular music right now,
 "market": "us" for American, US-UK or English-language music, "global" for foreign or international music in general, else "vn",
 "web": "a web search query when the question needs current facts or news, or empty",
 "playlistTitle": "a short playlist name when intent is playlist, or empty",
 "artist": "the singer, band or creator they ask about, correctly spelled with accents, or empty",
 "minMinutes": 0,
 "maxMinutes": 0,
 "earlier": true when the message is about the videos you showed before (which one has the most views, the newest, the shortest, "cái thứ 2", play or sort those), else false,
 "pick": [numbers of the shown videos] when they point at particular ones by place or name ("cái thứ 2", "bài của Chế Linh"), else []
}

Rules:
- Intents: "film" for movies/TV shows ("có phim X không", "gợi ý phim"); "channel" for one channel's videos, only when they say channel ("kênh X", "channel X") or ask what X uploaded lately ("video mới của X"); a singer's name alone ("quang lê", "nhạc đan trường") is "find" for their songs, never "channel"; "playlist" for music or a mood/occasion ("trời mưa nghe nhạc gì"); "news" only for real-world events and facts outside the app: weather, prices, results, releases, "has X come out yet" (fill "web" AND "youtube"); "chat" only for small talk that needs no search (thanks, hello); a chat reply shows nothing, so it never says you are looking, sorting or done ("xong chưa" is answered by showing the videos again: "earlier" true).
- Asking which songs or videos of someone exist, or which is their best or hottest ("có bài nào của Đan Trường", "nhạc Quang Lê hay nhất"), is "find" (or "playlist" if they want several to listen to), never "news": the videos are the answer. Use order "popular" for best/hottest.
- Names: fix typos and missing accents of well-known singers and creators and put the right name in "artist" and the queries ("quan lê" is the singer Quang Lê, "dan truong" is Đan Trường). Leave "artist" empty for a mood or a topic.
- "chart" is only for the hottest music in general, never when an artist, song or genre is named.
- Length: when they give one ("2-3 phút", "dưới 10 phút", "1 tiếng"), set minMinutes/maxMinutes, and never write the length into a query. When they want a singer's music or songs, a singer's name alone included (not a compilation, "liên khúc", "tuyển tập", a live show or "nhạc nghe cả tiếng"), set maxMinutes 10. For a playlist, set a length only when they ask for long mixes or give one. Otherwise leave both 0.
- Always fill "youtube" unless intent is chat or "earlier" is true. Write queries in the language the videos are likely in (Vietnamese for Vietnamese content), specific and short. For a mood playlist, describe the music, e.g. "nhạc acoustic nhẹ nhàng mưa".
- "library" uses the same keywords, shorter.
- For "film", put the title in "films" as people know it; for film suggestions leave "films" empty and set youtube to a review/trailer query.
- Use the earlier turns: "cái thứ 2", "dài hơn", "của kênh đó" refer to what was shown before.
- A question about the videos already shown ("bài nào nhiều view nhất", "cái nào mới nhất", "mở cái thứ 3") is answered from them: set "earlier" true. For the most viewed or the newest, set "order" to "popular" or "recent" and leave "pick" empty: the app sorts them and never miscounts. Use "pick" only for ones named by place or by name. The reply never names the most viewed or newest one: the app shows it. Only when they want something not among them ("dài hơn", "bài khác") search again.
- The reply must NOT claim whether something exists or was found: the app shows the results itself. Say what you are doing or react to the request ("Mưa thế này nghe lofi là chuẩn nè"). No lists, no links, no emojis spam, no translation in brackets.
- Reply in the language of the person's latest message (Vietnamese if they write Vietnamese, even without accents); only when that is unclear, in %s. In Vietnamese, call the person "bạn" and yourself "mình".

Now: %s.%s`

func planMessages(ask agentAsk) []chatMessage {
	taste := ""
	if ask.Taste != "" {
		taste = " This person often watches: " + ask.Taste + "."
	}
	now := ask.Now.In(vietnamTime).Format("Monday 2006-01-02 15:04")
	messages := []chatMessage{{Role: "system", Content: fmt.Sprintf(agentSystemPrompt, agentLanguage(ask.English), now, taste)}}

	history := ask.History
	if len(history) > agentHistoryTurns {
		history = history[len(history)-agentHistoryTurns:]
	}
	return append(messages, chatMessage{Role: "user", Content: planQuestion(history, ask.Question)})
}

// planQuestion is the one message the plan answers: the conversation so far
// as a transcript, then the latest words. Earlier replies sent as the
// assistant's own turns were imitated: with a conversation behind it the
// model answered in a friendly sentence, no plan, five times in eight.
func planQuestion(history []agentTurn, question string) string {
	if len(history) == 0 {
		return question
	}
	var b strings.Builder
	b.WriteString("Earlier in this conversation:\n")
	for _, t := range history {
		switch t.Role {
		case "user":
			b.WriteString("Person: " + t.Text + "\n")
		case "agent":
			b.WriteString("You: " + t.Text)
			if len(t.Cards) > 0 {
				b.WriteString(" (shown: " + shownLines(t.Cards) + ")")
			}
			b.WriteString("\n")
		}
	}
	b.WriteString("\nTheir latest message: " + question + "\n\nAnswer it with the JSON plan only.")
	return b.String()
}

// shownLines numbers what an answer showed with what a question about it
// needs: who, how many views, how long, when.
func shownLines(cards []agentCard) string {
	parts := make([]string, 0, len(cards))
	for i, c := range cards {
		line := fmt.Sprintf("%d. %s", i+1, c.title())
		if v := c.Video; v != nil {
			line += fmt.Sprintf(" [%s, %d views, %d min", v.ChannelName, v.ViewCount, v.DurationSeconds/60)
			if len(v.PublishedAt) >= 10 {
				line += ", " + v.PublishedAt[:10]
			}
			line += "]"
		}
		parts = append(parts, line)
	}
	return strings.Join(parts, "; ")
}

// vietnamTime is the household's clock. A fixed zone rather than a lookup: the
// tz database is not guaranteed in every build, and Vietnam keeps no summer time.
var vietnamTime = time.FixedZone("ICT", 7*60*60)

// planWith asks the model for a plan.
func planWith(ctx context.Context, chat chatClient, cfg translateConfig, ask agentAsk) (agentPlan, error) {
	raw, err := chat.complete(ctx, cfg, planMessages(ask), 400)
	if err != nil {
		return agentPlan{}, err
	}
	return parsePlan(raw, ask.Question)
}

// parsePlan reads the model's answer.
//
// Models wrap JSON in fences or a sentence often enough that the object is
// taken from between the first brace and the last. A plan that names nowhere
// to look is given the question itself as its YouTube query: the person asked
// something, and an answer with no results reads as broken.
func parsePlan(raw, question string) (agentPlan, error) {
	start := strings.Index(raw, "{")
	end := strings.LastIndex(raw, "}")
	if start < 0 || end <= start {
		return agentPlan{}, fmt.Errorf("the model answered without a plan")
	}
	var plan agentPlan
	if err := json.Unmarshal([]byte(raw[start:end+1]), &plan); err != nil {
		return agentPlan{}, fmt.Errorf("unreadable plan: %w", err)
	}
	plan.Reply = strings.TrimSpace(plan.Reply)
	switch plan.Intent {
	case intentFind, intentChannel, intentFilm, intentPlaylist, intentNews, intentChat:
	default:
		plan.Intent = intentFind
	}
	switch plan.Order {
	case "popular", "recent":
	default:
		plan.Order = "relevant"
	}
	plan.Market = string(marketOf(plan.Market, question+" "+plan.YouTube))
	// A playlist is songs to go through one by one, not one two-hour mix,
	// unless a length was asked for.
	if plan.Intent == intentPlaylist && plan.MinMinutes == 0 && plan.MaxMinutes == 0 {
		plan.MaxMinutes = playlistSongMinutes
	}
	// "bolero hay nhất mọi thời đại" is answered on YouTube by compilations
	// only, and the ten minutes the model guessed left nothing.
	plan.lengthOfASong = plan.MinMinutes == 0 && plan.MaxMinutes > 0 && !lengthWords.MatchString(question)
	if plan.MinMinutes > 0 || plan.MaxMinutes > 0 {
		plan.YouTube = withoutLength(plan.YouTube)
		plan.Library = withoutLength(plan.Library)
	}
	if plan.Intent != intentChat && !plan.looksAnywhere() {
		plan.YouTube = question
	}
	return plan, nil
}

// agentSongs is how many named songs a playlist searches for at most.
const agentSongs = 12

// cleanSongs keeps the named songs worth a search: written, once each, a
// dozen at most.
func cleanSongs(songs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range songs {
		s = strings.TrimSpace(s)
		key := foldVietnamese(s)
		if s == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, s)
		if len(out) == agentSongs {
			break
		}
	}
	return out
}

// playlistSongMinutes is the longest a song of a playlist may run when no
// length was asked for.
const playlistSongMinutes = 10

// lengthWords is a length written into a query: "3-5 phút", "2-3'", "dưới
// 10 phút", "1 tiếng". The model puts it there though told not to, and a
// search for the words finds videos that say them, not videos that long.
var lengthWords = regexp.MustCompile(`(?i)(dưới|trên|khoảng|cỡ|tầm|under|about)?\s*\d+\s*(?:[-–~]\s*\d+\s*)?(phút|ph|p|'|’|tiếng|giờ|minutes?|mins?|hours?)(\s|$)`)

// withoutLength is a query with its length taken out.
func withoutLength(q string) string {
	return strings.Join(strings.Fields(lengthWords.ReplaceAllString(q, " ")), " ")
}

func (p agentPlan) looksAnywhere() bool {
	return p.Library != "" || p.YouTube != "" || p.Films != "" || p.Channel != "" ||
		p.History || p.Chart || p.Web != ""
}

// fallbackPlan is what is searched when the model did not answer in time:
// the question as typed, in the library and on YouTube, as the old search did.
func fallbackPlan(question string) agentPlan {
	return agentPlan{Intent: intentFind, Library: question, YouTube: question, Order: "relevant"}
}

const agentAnswerPrompt = `You are a close friend answering a question in a household's video app, from ONLY the web search results below. Answer in the language of the question (Vietnamese if it is written in Vietnamese, even without accents); only when that is unclear, in %s. In Vietnamese, call the person "bạn" and yourself "mình".

At most 2 short sentences: the answer itself, with the date or version that matters. Talk as if you just checked yourself: never mention "the search results", never warn, lecture or give advice nobody asked for. If the results do not answer it, say only that, in one sentence, with no advice on where to look. No links, no lists. Today is %s.

Results:
%s`

// answerWith turns web results into a short answer.
func answerWith(ctx context.Context, chat chatClient, cfg translateConfig, ask agentAsk, results []webResult) (string, error) {
	var b strings.Builder
	for i, r := range results {
		fmt.Fprintf(&b, "%d. %s — %s\n", i+1, r.Title, r.Snippet)
	}
	messages := []chatMessage{
		{Role: "system", Content: fmt.Sprintf(agentAnswerPrompt, agentLanguage(ask.English), ask.Now.In(vietnamTime).Format("2006-01-02"), b.String())},
		{Role: "user", Content: ask.Question},
	}
	answer, err := chat.complete(ctx, cfg, messages, 300)
	return strings.TrimSpace(answer), err
}

const agentSongsPrompt = `You pick the songs of a playlist for a Vietnamese household's video app. First decide what the request is about: an artist, a genre, an era or a subject. Every song must itself fit that, by its sound and its words, never a hit only because it is popular. When an artist is named, only that artist's own songs. When the request names no artist, genre, era or subject, only a feeling or an activity (sleep, relax, chill, a party, studying), answer [] and nothing else: a search finds those better than a list of hits. Vietnamese songs unless the request is about foreign music. Name %d real songs you are sure exist, as they are titled on YouTube, each as "title - artist" with the singer of the best-known recording. Varied, no compilations, no medleys. Answer with a JSON array of strings and nothing else.

Request: %s
Playlist: %s`

// songsWith asks the model for a playlist's songs.
func songsWith(ctx context.Context, chat chatClient, cfg translateConfig, ask agentAsk, plan agentPlan) ([]string, error) {
	about := firstNonEmpty(plan.PlaylistTitle, plan.YouTube)
	if plan.Artist != "" {
		about += " (artist: " + plan.Artist + ")"
	}
	messages := []chatMessage{
		{Role: "system", Content: fmt.Sprintf(agentSongsPrompt, agentSongs, ask.Question, about)},
		{Role: "user", Content: "The songs, please."},
	}
	raw, err := chat.complete(ctx, cfg, messages, 500)
	if err != nil {
		return nil, err
	}
	return parseSongs(raw)
}

// parseSongs reads the model's list of songs: strings as asked, or, as it
// sometimes answers, objects with a title and an artist.
func parseSongs(raw string) ([]string, error) {
	start := strings.Index(raw, "[")
	end := strings.LastIndex(raw, "]")
	if start < 0 || end <= start {
		return nil, fmt.Errorf("the model answered without songs")
	}
	list := []byte(raw[start : end+1])
	var songs []string
	if err := json.Unmarshal(list, &songs); err == nil {
		return cleanSongs(songs), nil
	}
	var named []struct{ Title, Artist string }
	if err := json.Unmarshal(list, &named); err != nil {
		return nil, fmt.Errorf("unreadable songs: %w", err)
	}
	for _, n := range named {
		songs = append(songs, strings.TrimSpace(n.Title+" - "+n.Artist))
	}
	return cleanSongs(songs), nil
}

// marketOf is the chart a plan's music is from: the model's word, or what
// the question names when the model left it at Vietnam. "nhạc Us" and "ca
// sĩ nước ngoài" were answered with Vietnam's chart.
func marketOf(said, text string) chartRegion {
	switch chartRegion(said) {
	case regionUS, regionGlobal:
		return chartRegion(said)
	}
	words := " " + strings.Join(titleWords(text), " ") + " "
	for _, w := range []string{"us", "uk", "us uk", "my", "au my", "english", "tieng anh", "american", "usa"} {
		// "my" is Mỹ only when written with its accent: the English word
		// is in many a title.
		if w == "my" && !strings.Contains(strings.ToLower(text), "mỹ") {
			continue
		}
		if strings.Contains(words, " "+w+" ") {
			return regionUS
		}
	}
	for _, w := range []string{"nuoc ngoai", "quoc te", "the gioi", "foreign", "international", "global"} {
		if strings.Contains(words, " "+w+" ") {
			return regionGlobal
		}
	}
	return regionVietnam
}

func (p agentPlan) market() chartRegion { return chartRegion(p.Market) }
