package api

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"connectrpc.com/connect"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	ingestv1 "github.com/lucnguyen/local-youtube/gen/go/ingest/v1"
	"github.com/lucnguyen/local-youtube/services/gateway/internal/plex"
)

// Every episode of one series, in order: what somebody asks for when the
// agent's guess at their episode was wrong ("toàn bộ danh sách của phim X").
// The list is found, sorted and told here, with no second model call: the
// model picks at most twenty cards, and sorts them its own way.

const (
	episodesTool = "all_episodes"
	// agentEpisodesBudget is longer than the other tools': a search says whose
	// series it is, and one in that channel lists it, two seconds a hundred.
	agentEpisodesBudget = 14 * time.Second
	// agentEpisodesSearch ends the searches before that budget does, so what
	// they found by then is still a list.
	agentEpisodesSearch = 12 * time.Second
	// agentEpisodesLeast is the fewest of a channel's videos listed for a
	// series: YouTube orders them anew each time, and of 47 episodes a
	// hundred videos held 42 one time in three, two hundred all of them.
	agentEpisodesLeast = 200
	// agentEpisodesMost is the most.
	agentEpisodesMost = 300
	// agentEpisodeWatched is the seconds from which an opened episode counts as
	// watched: the household's word, a minute.
	agentEpisodeWatched = 60
	// agentEpisodesTold is the most missing episodes named one by one.
	agentEpisodesTold = 6
)

// seriesEpisode is one card of the list and its place in the series.
type seriesEpisode struct {
	season, number int
	card           agentCard
}

// episodeList is a series' episodes in order.
type episodeList struct {
	name     string
	episodes []seriesEpisode
	// reached is the episode the asker is at (placeIn), or nil.
	reached *seriesPlace
}

// seriesPlace is an episode somebody watched, all of it when finished.
type seriesPlace struct {
	season, number int
	finished       bool
}

// before reports an episode that comes earlier in the series.
func (p seriesPlace) before(season, number int) bool {
	return p.season < season || p.season == season && p.number < number
}

// countsAsWatched is false for an episode opened by a slip: one opened for a
// moment would otherwise be where somebody is in the series.
func countsAsWatched(st filmState) bool {
	return st.finished() || st.position >= agentEpisodeWatched
}

// episodeKey is an episode's season and number.
type episodeKey [2]int

// placeIn is the episode somebody is at: the latest watched of those whose
// next is not watched yet, so an old one opened again is not it. One behind
// others must follow an episode watched too: neither the first opened by a
// slip, nor the last looked at days before the middle was reached, is where
// they are. Nil when they have watched none.
func placeIn(episodes []seriesEpisode, states map[episodeKey]filmState) *seriesPlace {
	watched := func(i int) bool {
		return i >= 0 && i < len(episodes) && countsAsWatched(states[episodeKey{episodes[i].season, episodes[i].number}])
	}
	var at *seriesPlace
	var latest time.Time
	furthest := true
	for i := len(episodes) - 1; i >= 0; i-- {
		if !watched(i) {
			continue
		}
		e := episodes[i]
		st := states[episodeKey{e.season, e.number}]
		if !watched(i+1) && (furthest || watched(i-1)) && (at == nil || st.lastWatched.After(latest)) {
			at, latest = &seriesPlace{season: e.season, number: e.number, finished: st.finished()}, st.lastWatched
		}
		furthest = false
	}
	return at
}

func (l episodeList) cards() []agentCard {
	out := make([]agentCard, 0, len(l.episodes))
	for _, e := range l.episodes {
		c := e.card
		c.Number = e.number
		out = append(out, c)
	}
	return out
}

// seasons is how many seasons the list has.
func (l episodeList) seasons() int {
	seen := map[int]bool{}
	for _, e := range l.episodes {
		seen[e.season] = true
	}
	return len(seen)
}

// missing is the episodes absent from 1 to the last found; of one season only.
func (l episodeList) missing() []int {
	if l.seasons() != 1 {
		return nil
	}
	have := map[int]bool{}
	last := 0
	for _, e := range l.episodes {
		have[e.number] = true
		last = max(last, e.number)
	}
	var out []int
	for n := 1; n < last; n++ {
		if !have[n] {
			out = append(out, n)
		}
	}
	return out
}

var (
	// episodeWord is an episode's number: "Tập 19", "Ep01", "#4". Read before
	// partNumber, whose "Phần 2" is the season of "Phần 2 Tập 5".
	episodeWord = regexp.MustCompile(`(?i)(?:^|[^\pL\pN])(?:tập|tap|ep|episode|#)\.?\s*(\d{1,4})(?:[^\pN]|$)`)
	seasonWord  = regexp.MustCompile(`(?i)(?:^|[^\pL\pN])(?:phần|phan|season|mùa|ss|s)\.?\s*(\d{1,2})(?:[^\pN]|$)`)
	// episodeRange is several episodes in one upload: "Tập 1-5", "tập 1 đến 5".
	episodeRange = regexp.MustCompile(`(?i)(?:tập|tap|ep|episode)\.?\s*(\d{1,4})\s*(?:[-–~+&]|đến|tới)\s*(?:tập\s*)?(\d{1,4})(?:[^\pN]|$)`)
	// notAnEpisode is an upload about an episode rather than the episode.
	notAnEpisode = []string{"trailer", "teaser", "preview", "review", "tom tat", "gioi thieu", "hau truong", "reaction"}
)

// seasonAndNumber is the season and episode a title gives; season 1 when it
// names none. The season comes before the episode: "Tập 5 Phần 2" is the
// second half of the fifth.
func seasonAndNumber(title string) (season, number int, ok bool) {
	_, season, number, ok = readEpisode(title)
	return season, number, ok
}

// readEpisode is seasonAndNumber and the part of the title that names the
// series: what comes before the episode, or, when the title opens with the
// episode, what follows it. "Phim Trên THVL - Kỳ 465: Gặp gỡ diễn viên của X"
// is no episode of X.
func readEpisode(title string) (names string, season, number int, ok bool) {
	if m := episodeRange.FindStringSubmatch(title); m != nil {
		from, _ := strconv.Atoi(m[1])
		to, _ := strconv.Atoi(m[2])
		if to > from {
			return "", 0, 0, false
		}
	}
	marker := episodeWord
	if !marker.MatchString(title) {
		marker = partNumber
	}
	at := marker.FindStringSubmatchIndex(title)
	if at == nil {
		return "", 0, 0, false
	}
	for i := 2; i+1 < len(at) && number == 0; i += 2 {
		if at[i] >= 0 {
			number, _ = strconv.Atoi(title[at[i]:at[i+1]])
		}
	}
	season = 1
	if s := seasonWord.FindStringSubmatch(title[:at[0]] + " "); s != nil {
		season, _ = strconv.Atoi(s[1])
	}
	if names = title[:at[0]]; plainWords(names) == "" {
		names = title[at[1]:]
	}
	return names, season, number, number > 0
}

// plainWords is text folded to its words, one space between, for whole-word
// comparison.
func plainWords(text string) string {
	return strings.Join(strings.FieldsFunc(foldVietnamese(text), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127)
	}), " ")
}

func holdsWords(text, words string) bool {
	return words != "" && strings.Contains(" "+withDigits(plainWords(text))+" ", " "+withDigits(words)+" ")
}

// numberWords is a series' number as it is written or said, folded.
var numberWords = map[string]string{
	"ii": "2", "iii": "3", "iv": "4", "hai": "2", "ba": "3", "bon": "4",
	"two": "2", "three": "3", "four": "4",
}

// withDigits is folded words with those numbers as digits: a remote's
// microphone hears "Liêu Trai II" as "liêu trai hai".
func withDigits(words string) string {
	parts := strings.Fields(words)
	for i, w := range parts {
		if d, ok := numberWords[w]; ok {
			parts[i] = d
		}
	}
	return strings.Join(parts, " ")
}

// barredWords is a title's plain words with each "|" kept as one, so that a
// name is never read across it: "Mỹ Duyên|Vân Trang" is not Duyên Vận.
func barredWords(text string) string {
	var parts []string
	for _, p := range strings.FieldsFunc(text, func(r rune) bool { return r == '|' || r == '｜' }) {
		if words := plainWords(p); words != "" {
			parts = append(parts, withDigits(words))
		}
	}
	return strings.Join(parts, " | ")
}

// names reports a title that says this name, given as barredWords.
func names(title, want string) bool {
	return want != "" && strings.Contains(" "+barredWords(title)+" ", " "+want+" ")
}

// seriesName is a title's series as it is written, before its episode; empty
// when the title opens with the episode or names none.
func seriesName(title string) string {
	at := partNumber.FindStringIndex(title)
	if at == nil {
		return ""
	}
	return strings.TrimRight(title[:at[0]], " -–—:|([")
}

// uploadOf is the season and episode an upload is of the series called want
// (plainWords); false for another series, another season than the one asked
// (0 for any), and an upload about an episode.
func uploadOf(title, want string, season int) (s, n int, ok bool) {
	series, s, n, ok := readEpisode(title)
	if !ok || season > 0 && s != season || !names(series, want) {
		return 0, 0, false
	}
	about := plainWords(title)
	return s, n, !slices.ContainsFunc(notAnEpisode, func(w string) bool { return holdsWords(about, w) })
}

// episodesAmong is the episodes of the series called name among cards, in
// order: one channel's, since every popular series is uploaded again by
// others in pieces. The channel with the most episodes, but the one they
// watch it on when it has at least half as many. season 0 is every season.
func episodesAmong(cards []agentCard, name string, season int, watchedOn string) []seriesEpisode {
	want := barredWords(name)
	channels := map[string]map[[2]int]seriesEpisode{}
	seen := map[string]bool{}
	for _, c := range cards {
		v := c.Video
		if v == nil || seen[v.ID] {
			continue
		}
		s, n, ok := uploadOf(v.Title, want, season)
		if !ok {
			continue
		}
		seen[v.ID] = true
		channel := cmp.Or(v.ChannelID, v.ChannelName)
		in := channels[channel]
		if in == nil {
			in = map[[2]int]seriesEpisode{}
			channels[channel] = in
		}
		// Two uploads of one episode: the longer is the whole one.
		if had, twice := in[[2]int{s, n}]; !twice || v.DurationSeconds > had.card.Video.DurationSeconds {
			in[[2]int{s, n}] = seriesEpisode{season: s, number: n, card: c}
		}
	}
	best := ""
	for channel, in := range channels {
		if len(in) > len(channels[best]) || len(in) == len(channels[best]) && channel < best {
			best = channel
		}
	}
	if mine := channels[watchedOn]; watchedOn != "" && 2*len(mine) >= len(channels[best]) {
		best = watchedOn
	}
	out := make([]seriesEpisode, 0, len(channels[best]))
	for _, e := range channels[best] {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].season != out[j].season {
			return out[i].season < out[j].season
		}
		return out[i].number < out[j].number
	})
	return out
}

// wholeSeries is a series' episodes: found says whose series it is, and that
// channel, searched for it, gives the rest. Its numbers say how far to list.
func wholeSeries(found []agentCard, name string, season int, watchedOn string, inChannel func(channelID string, limit int32) []agentCard) []seriesEpisode {
	list := episodesAmong(found, name, season, watchedOn)
	if len(list) == 0 || list[0].card.Video.ChannelID == "" {
		return list
	}
	channel := list[0].card.Video.ChannelID
	limit := min(max(2*int32(list[len(list)-1].number), agentEpisodesLeast), agentEpisodesMost)
	return episodesAmong(append(found, inChannel(channel, limit)...), name, season, channel)
}

// episodes is every episode of the series called title, or of the one they
// are watching when title is empty. An empty list when there is none.
func (t *gatewayAgentTools) episodes(ctx context.Context, title string, season int) (episodeList, error) {
	title = strings.TrimSpace(title)
	history := t.historyOf(ctx, t.userID)
	if title == "" {
		cards, _, err := t.continuing(ctx, "", 0)
		if err != nil {
			return episodeList{}, err
		}
		c, ok := carriedOn(cards)
		if !ok {
			return episodeList{}, nil
		}
		if title = c.title(); c.Video != nil {
			title = seriesName(title)
		}
		if title == "" {
			return episodeList{}, nil
		}
	}
	if list, ok := t.showEpisodes(ctx, title, season); ok {
		return list, nil
	}

	watchedOn, watched := watchedOf(history, title, season)
	key := plainWords(title) + " " + strconv.Itoa(season) + " " + watchedOn
	list, kept := t.g.episodeLists.get(key)
	if !kept {
		searchCtx, cancel := context.WithTimeout(ctx, agentEpisodesSearch)
		defer cancel()
		searched := true
		// YouTube answers one search in different ways: a series it left out is
		// often there when asked again.
		for try := 0; try < 2 && len(list) < 2 && searchCtx.Err() == nil; try++ {
			found := libraryCards(sourceHistory, history)
			if cards, err := t.library(searchCtx, title); err == nil {
				found = append(found, cards...)
			}
			asked := title
			if season > 0 {
				asked = fmt.Sprintf("%s phần %d", title, season)
			}
			found = append(found, t.whoseSeries(searchCtx, asked)...)
			searched = true
			list = wholeSeries(found, title, season, watchedOn, func(channelID string, limit int32) []agentCard {
				cards, err := t.channelSearch(searchCtx, channelID, asked, limit)
				if err != nil {
					searched = false
					t.g.logger.Warn("agent episodes: channel search failed", "channel", channelID, "err", err)
				}
				return cards
			})
		}
		// Without the channel's own answer it is not the series: asked again, it
		// is looked for again.
		if searched && len(list) > 1 {
			t.g.episodeLists.keep(key, list)
		}
	}
	if len(list) < 2 {
		return episodeList{}, nil
	}
	// The history read is short, and an episode of this list may be older.
	ids := make([]string, 0, len(list))
	for _, e := range list {
		ids = append(ids, e.card.id())
	}
	if states, err := t.g.watchStates(ctx, t.userID, ids); err == nil {
		for _, e := range list {
			keepLatest(watched, episodeKey{e.season, e.number}, states[e.card.id()])
		}
	}
	return episodeList{name: listName(list, title), episodes: list, reached: placeIn(list, watched)}, nil
}

// whoseSeries is what YouTube finds for a series: by its name, and by its
// first episode, since a name alone may bring only whole-series uploads.
func (t *gatewayAgentTools) whoseSeries(ctx context.Context, name string) []agentCard {
	search := func(query string) []agentCard {
		cards, err := t.youtube(ctx, query, ingestv1.UploadedWithin_UPLOADED_WITHIN_UNSPECIFIED, 50)
		if err != nil {
			t.g.logger.Warn("agent episodes: search failed", "query", query, "err", err)
		}
		return cards
	}
	first := make(chan []agentCard, 1)
	go func() { first <- search(name + " tập 1") }()
	return append(search(name), <-first...)
}

// channelSearch is what a channel's own search box answers.
func (t *gatewayAgentTools) channelSearch(ctx context.Context, channelID, query string, limit int32) ([]agentCard, error) {
	resp, err := t.g.ingest.SearchChannel(ctx, connect.NewRequest(&ingestv1.SearchChannelRequest{ChannelId: channelID, Query: query, Limit: limit}))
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

// listName is what a list's uploads call their series: the shortest, since a
// title wears more before its episode, never less. Else what was asked for.
func listName(list []seriesEpisode, asked string) string {
	best := ""
	for _, e := range list {
		for _, name := range strings.Split(bracketed.ReplaceAllString(seriesName(e.card.title()), " "), "|") {
			if name = strings.TrimSpace(name); holdsWords(name, plainWords(asked)) && (best == "" || len(name) < len(best)) {
				best = name
			}
		}
	}
	if best == "" {
		return asked
	}
	return best
}

// watchedOf is what a history holds of a series: the id of the channel they
// watch it on, the one with most of the episodes, and where each was left.
func watchedOf(history []*catalogv1.Video, title string, season int) (channel string, states map[episodeKey]filmState) {
	want := barredWords(title)
	states = map[episodeKey]filmState{}
	on := map[string]int{}
	for _, v := range history {
		s, n, ok := uploadOf(v.GetTitle(), want, season)
		if !ok {
			continue
		}
		us := v.GetUserState()
		keepLatest(states, episodeKey{s, n}, filmState{fraction: us.GetWatchProgress(), position: int(us.GetWatchPositionSeconds()), lastWatched: us.GetLastWatchedAt().AsTime()})
		id := v.GetChannel().GetId()
		if on[id]++; channel == "" || on[id] > on[channel] {
			channel = id
		}
	}
	return channel, states
}

// keepLatest keeps where an episode was left the last time it was watched:
// it may have been watched as two uploads.
func keepLatest(states map[episodeKey]filmState, e episodeKey, st filmState) {
	if had, ok := states[e]; countsAsWatched(st) && (!ok || st.lastWatched.After(had.lastWatched)) {
		states[e] = st
	}
}

// showEpisodes is a Plex show's episodes; false when Plex has no such show.
func (t *gatewayAgentTools) showEpisodes(ctx context.Context, title string, season int) (episodeList, bool) {
	ix := t.filmIndex(ctx)
	if ix == nil {
		return episodeList{}, false
	}
	want := plainWords(title)
	// Plex lists a show in one language and people name it in either.
	texts := t.g.filmTexts()
	at := slices.IndexFunc(ix.shows, func(s plex.Item) bool {
		return holdsWords(s.Title, want) || holdsWords(s.OriginalTitle, want) || holdsWords(localize(s, texts).Title, want)
	})
	if at < 0 {
		return episodeList{}, false
	}
	show := ix.shows[at]
	states, err := t.g.filmStates(ctx, t.userID, ix.playable())
	if err != nil {
		states = map[string]filmState{}
	}
	list := episodeList{name: show.Title}
	watched := map[episodeKey]filmState{}
	for _, e := range ix.episodes[show.Key] {
		if season > 0 && e.Season != season {
			continue
		}
		st := states[filmID(e.Key)]
		list.episodes = append(list.episodes, seriesEpisode{season: e.Season, number: e.Index, card: agentCard{Source: sourceFilms, Film: filmPtr(episodeCard(show, e, st))}})
		keepLatest(watched, episodeKey{e.Season, e.Index}, st)
	}
	list.reached = placeIn(list.episodes, watched)
	return list, len(list.episodes) > 0
}

// tellEpisodes answers with a whole list: its cards numbered in order, and
// how to pick one.
func tellEpisodes(rec agentRecord, q agentQuestion, list episodeList, emit func(agentEvent)) agentRecord {
	return showEpisodes(rec, q, list.name, list.cards(), episodesWords(list, q.English), "", emit)
}

// episodesWords says which episodes the list has, what is missing, and where
// they are. An app from before agentCard.Number numbers cards by position once
// one is cited, so the first is cited only where position and episode agree.
func episodesWords(l episodeList, english bool) string {
	first, last := l.episodes[0], l.episodes[len(l.episodes)-1]
	several := l.seasons() > 1
	name := func(season, number int) string {
		switch {
		case english && several:
			return fmt.Sprintf("season %d episode %d", season, number)
		case english:
			return fmt.Sprintf("episode %d", number)
		case several:
			return fmt.Sprintf("phần %d tập %d", season, number)
		}
		return fmt.Sprintf("tập %d", number)
	}
	from, to := name(first.season, first.number), name(last.season, last.number)
	var b strings.Builder
	missing := l.missing()
	gaps := ""
	if len(missing) <= agentEpisodesTold {
		gaps = numberRuns(missing)
	}
	cited := ""
	if first.number == 1 && !several && len(missing) == 0 {
		cited = " ⟦1⟧"
	}
	if english {
		fmt.Fprintf(&b, "Here is %s, %s%s to %s.", l.name, from, cited, to)
		if gaps != "" {
			fmt.Fprintf(&b, " I could not find episode %s.", gaps)
		} else if len(missing) > 0 {
			fmt.Fprintf(&b, " I found only %d of them.", len(l.episodes))
		}
		if l.reached != nil {
			fmt.Fprintf(&b, " You last watched %s.", name(l.reached.season, l.reached.number))
		}
		return b.String() + " Pick one, or say its number."
	}
	fmt.Fprintf(&b, "Danh sách %s đây, từ %s%s tới %s.", l.name, from, cited, to)
	if gaps != "" {
		fmt.Fprintf(&b, " Mình chưa tìm thấy tập %s.", gaps)
	} else if len(missing) > 0 {
		fmt.Fprintf(&b, " Trong đó mình chỉ tìm được %d tập.", len(l.episodes))
	}
	if l.reached != nil {
		fmt.Fprintf(&b, " Lần trước bạn xem %s.", name(l.reached.season, l.reached.number))
	}
	return b.String() + " Bạn chọn tập nào, hay nói số tập là mình mở nha."
}

// episodePickWords is what may stand around the number that picks an episode.
var episodePickWords = map[string]bool{"tap": true, "so": true, "chon": true, "bam": true, "vao": true, "qua": true, "episode": true, "play": true, "open": true, "number": true}

// askedEpisode is the season and number a whole message picks: "tập 19",
// "mở phần 2 tập 5 đi", or "19" alone. Season 0 when it names none; false
// when the message says anything more.
func askedEpisode(question string) (season, number int, ok bool) {
	words := strings.Fields(plainWords(question))
	named := false
	for i, w := range words {
		n, err := strconv.Atoi(w)
		switch {
		case err != nil && slices.Contains([]string{"phan", "mua", "season"}, w):
			if i+1 == len(words) || season != 0 {
				return 0, 0, false
			}
			if season, err = strconv.Atoi(words[i+1]); err != nil {
				return 0, 0, false
			}
		case err != nil:
			if !episodePickWords[w] && !carryOnWords[w] {
				return 0, 0, false
			}
			named = named || slices.Contains([]string{"tap", "so", "episode", "number"}, w)
		case i > 0 && slices.Contains([]string{"phan", "mua", "season"}, words[i-1]):
		case number != 0:
			return 0, 0, false
		default:
			number = n
		}
	}
	return season, number, number > 0 && (named || len(words) == 1)
}

// afterEpisode is what may follow "tập" when it names no number, folded: "tập
// mới nhất", "tập tiếp theo", "tập đang coi".
var afterEpisode = map[string]bool{"moi": true, "cuoi": true, "tiep": true, "ke": true, "sau": true, "dang": true, "dau": true,
	"truoc": true, "gan": true, "hom": true, "nay": true, "do": true, "nao": true, "phim": true, "cua": true, "con": true,
	"di": true, "luon": true, "chua": true, "da": true, "minh": true, "tao": true, "toi": true, "ma": true, "o": true}

// heardEpisode is the episode a question names when the model told none:
// "tập chính" is "tập chín" as a microphone hears it. unheard is a word after
// "tập" that is neither a number nor any of afterEpisode ("tập ngoài phố"):
// they named an episode, and nobody knows which.
func heardEpisode(question string) (number int, unheard bool) {
	words := strings.FieldsFunc(strings.ToLower(question), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for i, w := range words {
		if w != "tập" || i+1 == len(words) {
			continue
		}
		rest := words[i+1:]
		if n := spokenNumber(rest); n > 0 {
			return n, false
		}
		if rest[0] == "chính" && !(len(rest) > 1 && rest[1] == "thức") {
			return 9, false
		}
		unheard = !afterEpisode[foldVietnamese(rest[0])]
	}
	return 0, unheard
}

// digitWords keep their marks: "tập sáu" is the sixth and "tập sau" the next.
var digitWords = map[string]int{"một": 1, "mốt": 1, "hai": 2, "ba": 3, "bốn": 4, "tư": 4, "năm": 5, "lăm": 5, "nhăm": 5,
	"sáu": 6, "bảy": 7, "bẩy": 7, "tám": 8, "chín": 9}

// spokenNumber is the number words begin with, written or said: "hai mươi lăm",
// and "ba hai" for 32. 0 when they begin with none.
func spokenNumber(words []string) int {
	if n, err := strconv.Atoi(words[0]); err == nil {
		return n
	}
	total, digit := 0, 0
	for _, w := range words {
		switch d := digitWords[w]; {
		case d > 0 && digit > 0:
			total, digit = total+digit*10, d
		case d > 0:
			digit = d
		case w == "mười" || w == "mươi":
			total, digit = total+max(digit, 1)*10, 0
		case w == "trăm":
			total, digit = total+max(digit, 1)*100, 0
		case total > 0 && (w == "lẻ" || w == "linh"):
		default:
			return total + digit
		}
	}
	return total + digit
}

// episodePicked is the episodes with the number said after a list, in the last
// one shown: one to open, or one of each season to choose from. None when the
// message says more, or something else was shown since.
func episodePicked(question string, records []agentRecord) []agentCard {
	season, number, ok := askedEpisode(question)
	if !ok {
		return nil
	}
	var picked []agentCard
	for _, c := range lastEpisodeList(records).Shown {
		if c.Number == number && (season == 0 || seasonOf(c) == season) {
			picked = append(picked, c)
		}
	}
	return picked
}

// lastEpisodeList is the last list of episodes shown, empty when something
// else was shown since; an episode opened from it is not something else.
func lastEpisodeList(records []agentRecord) agentRecord {
	for _, r := range slices.Backward(records) {
		if len(r.Shown) == 0 || slices.ContainsFunc(r.Calls, func(c agentCallNote) bool {
			return c.Name == openEpisodeCall || c.Name == whichSeasonCall
		}) {
			continue
		}
		if !isEpisodeList(r) {
			return agentRecord{}
		}
		return r
	}
	return agentRecord{}
}

func seasonOf(c agentCard) int {
	if c.Film != nil {
		return c.Film.Season
	}
	season, _, _ := seasonAndNumber(c.title())
	return season
}

const (
	openEpisodeCall = "open_episode"
	whichSeasonCall = "which_season"
)

// askWhichSeason shows the same episode of several seasons to choose from.
func askWhichSeason(rec agentRecord, q agentQuestion, picked []agentCard, emit func(agentEvent)) agentRecord {
	// Few in their answer, they wear their place in it: ①.
	for i := range picked {
		picked[i].Number = 0
	}
	rec.Kind, rec.Shown = "find", picked
	if picked[0].Film != nil {
		rec.Kind = "films"
	}
	rec.Calls = []agentCallNote{{Name: whichSeasonCall}}
	var in []string
	for i, c := range picked {
		word := "phần"
		if q.English {
			word = "season"
		}
		in = append(in, fmt.Sprintf("%s %d ⟦%d⟧", word, seasonOf(c), i+1))
	}
	_, number, _ := askedEpisode(q.Question)
	rec.Answer = fmt.Sprintf("Tập %d có ở %s. Bạn muốn xem phần nào?", number, strings.Join(in, ", "))
	if q.English {
		rec.Answer = fmt.Sprintf("Episode %d is in %s. Which season?", number, strings.Join(in, ", "))
	}
	intent := kindIntent[rec.Kind]
	emit(agentEvent{Type: "cards", Cards: picked, Intent: intent})
	emit(agentEvent{Type: "answer", Delta: rec.Answer})
	emit(agentEvent{Type: "done", Intent: intent})
	return rec
}

// isEpisodeList reports a turn answered with a series' episodes in order: the
// whole list, or the ones from the episode it opened. all_episodes alone does
// not say so: it may have found none.
func isEpisodeList(r agentRecord) bool {
	return slices.ContainsFunc(r.Shown, func(c agentCard) bool { return c.Number > 0 }) &&
		slices.ContainsFunc(r.Calls, func(c agentCallNote) bool { return c.Name == episodesTool })
}
