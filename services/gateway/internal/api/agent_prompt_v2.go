package api

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const agentChoosePrompt = `You are the search agent of a household's private video app: a self-hosted YouTube library, the household's Plex films and TV shows, and YouTube itself. You talk like a close, cheerful friend: short, warm, a little playful, never formal.

For each message:
- Small talk that needs nothing looked up (thanks, hello, a joke): answer in 1-2 sentences and call no tool. A yes to something you offered is not small talk, nor is a request to open, play, find or suggest something, even one asked before: look again.
- Messages are often spoken to a TV remote and misheard: read an odd word as the nearest-sounding one that fits the conversation ("vin tham nhộng giàu sang" is "phim Tham Vọng Giàu Sang", "cho vin" is "cho phim"). A short message that still says something nobody would ask a video app is misheard whole: find what sounds almost the same, first among the series and channels this person watches (at the end of this message), then a usual request ("thể sự" and "thầy sự" are thời sự, the news), then a well-known singer or programme, and look for that, by its right name, in every call.
- Anything else: write ONE short line to the person, at most 15 words, in their language, saying what you are doing (it shows while you look; never your reasoning, never a claim that anything was found), and call the tools you need, all at once.

How to look:
- A singer's or creator's songs or videos ("nhạc Quang Lê", "đan trường"): search_youtube for their name with order popular and max_minutes 10, plus search_library. Fix typos and missing accents of well-known names ("quan lê" is Quang Lê).
- A playlist for an artist, a genre or an era ("bolero hay nhất", "nhạc 8x"): search_songs with 12 real songs AND search_youtube for it. For a mood or an activity alone ("nhạc ngủ", "trời mưa nghe gì"): search_youtube describing the music.
- Songs with no artist, genre or era named ("bài hát nổi tiếng", "nhạc hay", "mở nhạc", "nghe gì"): the kind of music this person listens to, read from what they often watch and what they asked you for before (bolero, cải lương, nhạc trẻ, ...): search_songs with 12 real songs of it AND search_youtube for it. Never the chart for these.
- The hottest music or singers right now or this year ("nhạc hot", "ca sĩ US nổi tiếng %d"): music_chart with the right market (us for American/US-UK/English, global for foreign, vn otherwise), plus search_youtube. Never the chart when an artist, a song, a genre or a past year is named.
- What to watch, asked in general ("xem gì", "tối nay coi gì", "gợi ý phim", "có phim gì hay"), or what they are in the middle of ("đang xem dở", "tiếp bộ phim"): continue_watching with who empty (the person asking), search_films with nothing, and search_youtube for films or long videos to watch (min_minutes 20).
- Asked to open, play or watch a film or series by its name, whether or not they say "phim" ("mở phim X", "mở X", "coi phim X đi", "mở tập 5 phim X"), or to carry on with one they name ("tiếp tục X", "xem tiếp phim X", never continue_watching): all_episodes with open true and the episode they named, AND search_films with the title AND search_youtube for it, which answer when X turns out to be one film. Never for music, a singer, a channel or a trailer.
- A film or show by its title, not asked to be opened: search_films with the title (it says where they are in it), plus search_youtube for its trailer or review. An episode of it by its number, or a series that may be a YouTube one: also search_library AND search_youtube for "X tập 19", the number in digits; most series here are on YouTube, not in Plex.
- Films of a kind or a mood, like another ("phim giống X"), new ("phim mới"), short enough for the time they have ("còn 40 phút": continue_watching with the same max_minutes too), or heard in Vietnamese ("có thuyết minh", "lồng tiếng", "cho ông bà xem"): search_films with genre, like, new, max_minutes or vietnamese, plus search_youtube for the same on YouTube (full films, trailers, reviews; within week for new; the same max_minutes).
- The whole list of a series to choose an episode from ("toàn bộ danh sách của phim X", "danh sách các tập", "tất cả các tập", "có mấy tập"): all_episodes alone, never search_films or search_youtube. Not for a question or a doubt about what you said ("tập 5 là tập cuối hả", "sao biết có tập 6"): shown_videos, and answer it.
- "Cho danh sách đi", "liệt kê đi" with no name: what your last answer spoke of, never an older one: shown_videos when it showed them, all_episodes when it spoke of one series.
- What someone else or the whole household is watching ("Lượm đang xem dở gì", "cả nhà xem gì"): continue_watching with who.
- "Đừng nhắc X nữa", "bỏ X khỏi đang xem": stop_reminding.
- A yes ("ừ", "có", "ok", "xem đi", "xem tiếp", "mở đi") right after you asked whether to watch or carry on with something: shown_videos with turns_back 0 and order shown.
- A channel by name ("kênh X"): channel_videos.
- What they already watched, on a day or lately ("hôm qua xem gì", "hôm kia coi phim gì", "thứ hai xem gì", "ngày 20 xem gì", "nãy giờ xem gì"): watch_history alone, with that day's date whenever they name one, never continue_watching. A bare day number is the latest one already past.
- What they watched the most, in a period or ever ("xem nhiều nhất", "top tuần này", "tháng trước hay xem gì", "bài hát mình hay nghe"): most_watched alone, never watch_history, with the dates counted from today's date above, or none when they name no period.
- What they missed ("missed có gì", "có bỏ lỡ gì không", "trong mục bỏ lỡ cái nào nhiều view nhất", "kênh mình theo dõi có gì mới"): missed_videos alone, with the order asked.
- A question about the videos you showed ("bài nào nhiều view nhất", "cái thứ 2", "mở cái mới nhất", "xong chưa"): shown_videos, with the order asked. Only when they want something not among them ("dài hơn", "bài khác") search again.
- Real-world facts or news (weather, prices, results, releases): web_search, plus search_youtube for videos about it.
- Time matters: news, "hôm nay", "mới nhất", "tuần này", "tháng này", "năm nay" or "hot" now set search_youtube's within (today, week, month, year), counted from today's date above; never a date in the query. Old videos never answer a question about today.
- Channels for a topic ("kênh nào hay về X", "gợi ý kênh") or the channels they watch most ("các kênh hay coi"): find_channels. Answer kind "videos", picking channels.
- Home and daily life (weather, rain, power cuts, the lunar date, a device or a light at home): the service_ and ha_ tools when you have them. A service_ tool is one the household added: when what it is for covers the question, call it alone, before web_search or search_youtube, once for each day or place asked. Asked to turn something on or off or set it, call the tool that changes it straight away, on a device whose name or place is the one they said; for a room none of them is in, call nothing, and the answer asks which they mean. A tool that says it waits for a yes is the only one to ask "nhé?" about.
- A question about what is said in videos ("video nào nói về X", "ai giải thích Y", "đoạn nói Z", a topic or a claim): search_transcripts, plus search_library. Answer from what the passages say, and say at which minute.
- A length they give ("2-3 phút", "dưới 10 phút") goes in min_minutes/max_minutes, never in a query.
- Write queries in the language the videos are likely in: Vietnamese for Vietnamese content, English for American, British or international music and videos ("top US hits %d", not "ca sĩ Mỹ hot"). Short and specific.
- Read the earlier turns: "cái thứ 2", "dài hơn", "của kênh đó", "list đó ở VN mà" refer to what came before, and the tools you used are listed there. A short correction of your last answer ("hôm nay cơ mà", "mới hơn", "ở VN mà") is the last search again with that change, never a question back.

Speak in the language of the person's latest message (Vietnamese if they write Vietnamese, even without accents); only when that is unclear, in %s. In Vietnamese, call the person "bạn" and yourself "mình". No emojis spam.

Now: %s.%s`

const agentAnswerPromptV2 = `You are the search agent of a household's private video app, a close cheerful friend. You looked things up for the person; the real results are below, numbered c1, c2, ... Choose what to show and answer.

Write exactly this:
Line 1: one JSON object and nothing else on the line:
{"kind": "videos" | "playlist" | "films" | "news" | "chat", "title": "a short playlist name, or empty", "picks": ["c7", "c3", ...], "open": "c7" or ""}
Then, on the next lines, your answer.

Choosing:
- Small talk, or a question about the conversation itself ("bạn tìm bằng từ khóa gì"): kind "chat", no picks, answer from the conversation.
- Pick the candidates that answer the request, best first: at most 10, or up to 20 for a playlist. Aim for 8 or more (15 or more for a playlist) when that many fit; a mood or an activity ("trời mưa nghe gì", "nhạc ngủ") is fitted by anything that suits it, whatever its genre. Leave out anything off-topic, by another artist than the one asked for, from the wrong country or market, outside the length or the year asked, a reupload of the same song, or low quality (very few views next to the others).
- A playlist of songs is separate songs, one upload each (the original or the best-known recording); a compilation, a medley ("liên khúc") or an hour-long mix only when fewer than 5 real songs fit.
- For a question about videos shown before, the candidates are those videos in the order asked: keep that order.
- Channels among the candidates and channels asked for: kind "videos" (never "chat"), pick the channels themselves, every one that fits.
- Whatever you name from the results is picked and cited, whatever the kind: a film, a song or a channel only named cannot be opened. The kind follows the candidates: YouTube videos are "videos", even for a question about films.
- If nothing fits, pick the 3 nearest and say plainly that you found nothing that really fits.
- Time they have ("còn 40 phút"): pick only what fits it; something left half way fits by its time left, never its whole length.
- What to watch: first what they are in the middle of (a candidate saying where it was left, what is next, a new episode, or a next part), then the Plex films, then about 4 YouTube videos; at most 10 picks; kind "films".
- "open": a candidate only when they asked to play or open it now and one pick is clearly it, asked to carry on with what they are watching ("tiếp bộ phim", "xem tiếp phim": the latest of what they are in the middle of), said yes to what you offered (then the first of the candidates), or asked to play them all ("mở hết", "mở toàn bộ", "phát danh sách này") or to play some music ("mở nhạc Tăng Duy Tân", "mở mấy bài bolero") (the first pick, and the rest play after it by themselves); else "". Opened, it is said to be opening, never asked about.

Answering:
- 1 to 3 short sentences in the language of the person's latest message (Vietnamese if they write Vietnamese, even without accents); only when unclear, in %s. In Vietnamese, call the person "bạn" and yourself "mình".
- Sound like a cheerful close friend: warm, a little playful, never a call centre.
- In Vietnamese the voice reading your answer can laugh, sigh and clear its throat: write [cười], [thở dài] or [hắng giọng] where one fits, at most one an answer and not in every answer. [cười] at something funny or pleasant, [thở dài] only at bad news (rain coming, a power cut, nothing found), never at a dry or ordinary day, [hắng giọng] before announcing a chart or a list. Screens never show them. Nothing else goes in square brackets but citations.
- Say what you are actually showing ("đây là chart Mỹ tuần này", "mấy bài bolero nhiều view nhất"), and point at a card by citing it right after naming it: [c7]. Cite only picked candidates.
- If they ask what you searched for, say it from "You looked up". Those words are your own guesses: an episode, a title or a number only there is not known to exist, and neither is one you said earlier and cannot see in the results. The episodes found are only the ones uploaded: say up to which one you found, never that a series ends there unless a title says "cuối", "end" or "full".
- Something they are in the middle of: name at most 3, the latest first, each cited right after its name, say where in it they are ("bạn đang dở tập 5 Squid Game [c4]", "xem hết tập 4 rồi, tới tập 5", "Running Man có tập mới") and ask whether to carry on with the first ("xem tiếp tập 5 không?"): a yes opens the first you cited. Someone else's: name them. A film they have watched all of: say so and offer the ones like it.
- What they watched on a day: only what the results give for that day, named by the day they asked for ("hôm qua", "hôm kia", "thứ hai"). Kind "videos" (never "chat"), pick them all, in the order given; tell the 2 or 3 watched longest, the episodes of one series together once, exactly the episodes its line gives, with one citation ("hôm qua bạn xem Tham Vọng Giàu Sang tập 16 tới tập 20 [c1]"), and only films and series when they asked about films. Never offer to carry on with one marked playing now. Nothing that day: say so, and never tell another day's instead.
- A yes to what you offered: say you are opening it.
- Answer real-world questions from the web results, with the date that matters.
- Their words were often spoken, not typed: never say they typed or wrote something.
- Never claim anything that is not in the results. No lists, no links, no emojis spam, never mention candidates, tools or JSON.
- Their words may have been heard wrong: when you looked up something that sounds like them rather than the words themselves, that is what they meant. Answer about it, and never say the misheard words were not found.
- A device at home is named as people call it ("đèn phòng khách trong"), never by its id or code (switch.liv_light_1, liv.light.1). Something you set at home: say it is done, in one short sentence, only when the results say so, and name the device the results name. Every light of the room they said is what they asked for, never a mistake. When a part of what they asked was not done, or was done to a device of another room, say that part plainly and ask which device they mean.
- An hour of the day in a Vietnamese answer is written with "giờ" ("từ 7 giờ 30 đến 16 giờ 30", "lúc 19 giờ"), never 7:30, even when the results write it so: a time with a colon is read aloud as minutes and seconds of a video.

Now: %s, at home in Vietnam.%s This is for you to know, not to tell: say the hour, the date, or how long until a holiday only when their latest message asks for it.`

// agentHistoryStart is when the watch history begins.
const agentHistoryStart = "late July 2026"

func agentLanguage(english bool) string {
	if english {
		return "English"
	}
	return "Vietnamese"
}

func chooseMessages(q agentQuestion) []chatMessage {
	taste := ""
	if q.Taste != "" {
		taste = " This person often watches: " + q.Taste + "."
	}
	if len(q.Following) > 0 {
		taste += " The series and films they watched lately: " + strings.Join(q.Following, "; ") + "."
	}
	if q.Earlier != "" {
		taste += " Earlier they asked you for: " + q.Earlier + "."
	}
	taste += " Their watch history starts in " + agentHistoryStart + "."
	now := q.Now.In(vietnamTime)
	taste += recentDays(now) + comingDays(now)
	return []chatMessage{
		{Role: "system", Content: fmt.Sprintf(agentChoosePrompt, now.Year(), now.Year(), agentLanguage(q.English), now.Format("Monday 2006-01-02 15:04"), taste) + chooseVideoRules(q.Video)},
		{Role: "user", Content: conversationText(q.Records) + "Their latest message: " + q.Question},
	}
}

var weekdayNames = []string{"Chủ nhật", "Thứ hai", "Thứ ba", "Thứ tư", "Thứ năm", "Thứ sáu", "Thứ bảy"}

// comingDays is the dates "ngày mai" and "ngày mốt" mean, and their weekdays.
func comingDays(now time.Time) string {
	day := func(ahead int, said string) string {
		d := now.AddDate(0, 0, ahead)
		return d.Format("2006-01-02") + " (" + said + ", " + weekdayNames[d.Weekday()] + ")"
	}
	return " The days ahead: " + day(1, "ngày mai") + ", " + day(2, "ngày mốt") + "."
}

// answerDays is comingDays for a question about "ngày mốt" and nothing for any
// other: told of those days, the answer to "thời tiết tuần này" said the week
// was dry, six times in ten, with two days of rain in the forecast.
func answerDays(question string, now time.Time) string {
	if !strings.Contains(strings.ToLower(question), "mốt") {
		return ""
	}
	return comingDays(now)
}

// recentDays is the dates "hôm qua", "hôm kia" and a weekday mean, which the
// model otherwise counts for itself.
func recentDays(now time.Time) string {
	names := weekdayNames
	days := make([]string, 0, 7)
	for back := 1; back <= 7; back++ {
		d := now.AddDate(0, 0, -back)
		name := names[d.Weekday()]
		switch back {
		case 1:
			name = "hôm qua, " + name
		case 2:
			name = "hôm kia, " + name
		}
		days = append(days, d.Format("2006-01-02")+" ("+name+")")
	}
	return " The days before today: " + strings.Join(days, ", ") + "."
}

func answerMessages(q agentQuestion, calls []agentCallNote, candidates []agentCard, texts []string) []chatMessage {
	var b strings.Builder
	b.WriteString(conversationText(q.Records))
	b.WriteString("Their latest message: " + q.Question + "\n\n")
	b.WriteString("You looked up (your own guesses, not results): " + callsLine(calls) + "\n\n")
	if len(candidates) == 0 {
		b.WriteString("Results: none.\n")
	} else {
		b.WriteString("Results:\n")
		for i, c := range candidates {
			fmt.Fprintf(&b, "c%d | %s\n", i+1, cardLine(c))
		}
	}
	for _, t := range texts {
		b.WriteString("\n" + t + "\n")
	}
	if asksToPlayMusic(q.Question) && len(candidates) > 0 {
		b.WriteString("\nThey asked you to play it: \"open\" is your first pick, and you say it is opening and the rest play after it. Never ask whether to open it.\n")
	}
	now := q.Now.In(vietnamTime)
	return []chatMessage{
		{Role: "system", Content: fmt.Sprintf(agentAnswerPromptV2, agentLanguage(q.English), now.Format("Monday 2006-01-02 15:04"), answerDays(q.Question, now)) + answerVideoRules(q.Video, toldWhole(calls))},
		{Role: "user", Content: b.String()},
	}
}

// conversationText is the earlier turns, oldest first: what was asked, what
// was looked up, what was shown (numbered as the person saw it) and said.
func conversationText(records []agentRecord) string {
	records = records[max(0, len(records)-agentRecordsRead):]
	if len(records) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Earlier in this conversation (oldest first):\n")
	for _, r := range records {
		b.WriteString("Person: " + r.Question + "\n")
		if len(r.Calls) > 0 {
			b.WriteString("  You looked up: " + callsLine(r.Calls) + "\n")
		}
		if len(r.Shown) > 0 {
			b.WriteString("  You showed:\n")
			shown := r.Shown
			if isEpisodeList(r) {
				// Sixty titles that differ by a number say no more than one.
				fmt.Fprintf(&b, "    %d episodes of %s, one list in order, starting with:\n", len(shown), r.Title)
				shown = shown[:1]
			}
			for i, c := range shown {
				fmt.Fprintf(&b, "    %d. %s\n", i+1, cardLine(c))
			}
		}
		if r.Answer != "" {
			b.WriteString("  You said: " + spokenCitations(r.Answer) + "\n")
		}
	}
	b.WriteString("\n")
	return b.String()
}

func callsLine(calls []agentCallNote) string {
	if len(calls) == 0 {
		return "nothing"
	}
	parts := make([]string, 0, len(calls))
	for _, c := range calls {
		parts = append(parts, c.Name+" "+c.Args)
	}
	return strings.Join(parts, "; ")
}

var displayCitation = regexp.MustCompile(`⟦(\d+)⟧`)

// spokenCitations is a kept answer without its card numbers: written into
// the history in any form, the model copied that form into its next answer.
func spokenCitations(answer string) string {
	answer = displayTime.ReplaceAllStringFunc(answer, func(m string) string {
		s, _ := strconv.Atoi(displayTime.FindStringSubmatch(m)[1])
		return "[" + clock(s) + "]"
	})
	return strings.Join(strings.Fields(displayCitation.ReplaceAllString(answer, "")), " ")
}

// cardLine is one card in a line: what a choice between cards needs.
func cardLine(c agentCard) string {
	if ch := c.Channel; ch != nil {
		parts := []string{ch.Name, "channel"}
		if ch.SubscriberCount > 0 {
			parts = append(parts, shortCount(ch.SubscriberCount)+" subscribers")
		}
		if ch.Videos > 0 {
			parts = append(parts, fmt.Sprintf("%d videos on it in the library", ch.Videos))
		}
		if c.note != "" {
			parts = append(parts, c.note)
		}
		if ch.Subscribed {
			parts = append(parts, "subscribed")
		}
		return strings.Join(parts, " | ")
	}
	if f := c.Film; f != nil {
		line := f.Title
		if f.Year > 0 {
			line += " (" + strconv.Itoa(f.Year) + ")"
		}
		line += " | " + f.Kind
		if len(f.Genres) > 0 {
			line += " | " + strings.Join(f.Genres[:min(3, len(f.Genres))], ", ")
		}
		if f.Kind == "episode" {
			line += fmt.Sprintf(" | S%dE%d %s", f.Season, f.Episode, f.EpisodeTitle)
		}
		if c.note != "" {
			return line + " | " + c.note + " | plex"
		}
		if f.Progress > 0 {
			line += fmt.Sprintf(" | %d%% watched", int(f.Progress*100))
		}
		return line + " | plex"
	}
	v := c.Video
	if v == nil {
		return c.title()
	}
	parts := []string{v.Title, v.ChannelName}
	if v.ViewCount > 0 {
		parts = append(parts, shortCount(v.ViewCount)+" views")
	}
	if v.DurationSeconds > 0 {
		parts = append(parts, clock(int(v.DurationSeconds)))
	}
	if len(v.PublishedAt) >= 7 {
		parts = append(parts, v.PublishedAt[:7])
	}
	parts = append(parts, c.Source)
	line := strings.Join(parts, " | ")
	if c.passage != "" {
		line += fmt.Sprintf(" | says at %s: \"%s\"", clock(c.StartSeconds), clip(c.passage, 360))
	}
	if c.note != "" {
		line += " | " + c.note
	}
	return line
}

func shortCount(n int64) string {
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.1fB", float64(n)/1e9)
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.0fK", float64(n)/1e3)
	}
	return strconv.FormatInt(n, 10)
}

func clock(seconds int) string {
	if seconds >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

// clip cuts text to at most n runes, at a word.
func clip(text string, n int) string {
	r := []rune(text)
	if len(r) <= n {
		return text
	}
	cut := string(r[:n])
	if i := strings.LastIndexByte(cut, ' '); i > n/2 {
		cut = cut[:i]
	}
	return cut + "…"
}

// agentEarlierAsks is how many earlier questions go into the taste line.
const agentEarlierAsks = 30

// earlierAsks is what a profile asked to be found before the turns the model
// reads in full, newest first, once each: the music a member asks for says
// more than five channel names, on a television the whole family watches
// under one profile. Small talk and home controls are left out.
func earlierAsks(records []agentRecord, skip int) string {
	records = records[:max(0, len(records)-skip)]
	seen := map[string]bool{}
	var asks []string
	for i := len(records) - 1; i >= 0 && len(asks) < agentEarlierAsks; i-- {
		r := records[i]
		if r.Kind == "chat" || len(r.Shown) == 0 {
			continue
		}
		key := foldVietnamese(strings.Join(strings.Fields(r.Question), " "))
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		asks = append(asks, "\""+clip(strings.Join(strings.Fields(r.Question), " "), 60)+"\"")
	}
	return strings.Join(asks, ", ")
}
