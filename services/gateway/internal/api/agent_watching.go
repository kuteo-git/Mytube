package api

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/services/gateway/internal/plex"
)

// Where a member is in what they watch, as the agent tells it: the episode
// being watched or next, a movie left half way, a long video stopped, a new
// episode of a show they had caught up with. Each card carries one line of
// it (agentCard.note) that the answer reads.

const (
	// agentWatchingWindow is how long something left half way is still
	// offered: the household's word, 15 days.
	agentWatchingWindow = 15 * 24 * time.Hour
	// agentNewFilmWindow is how recently a film arrived to be "new".
	agentNewFilmWindow = 7 * 24 * time.Hour
	// agentLongVideoSeconds: a YouTube video shorter than this, or music, is
	// not something one is in the middle of.
	agentLongVideoSeconds = 10 * 60
	// agentPartsLooked is how many finished parts have their next one looked for.
	agentPartsLooked = 2
)

type watchKind int

const (
	watchResume watchKind = iota + 1
	watchNext
	watchNew
	watchDone
	watchNextPart
	watchNobody
)

// watchNote is one member's place in one film or video.
type watchNote struct {
	kind watchKind
	// member names someone else; empty is the person asking.
	member             string
	position, duration int
	season, episode    int
	// at is when it was last watched, or when a new episode arrived.
	at time.Time
	// of is the part finished, for watchNextPart.
	of string
}

// line is the note as the model reads it.
func (n watchNote) line(now time.Time) string {
	who, have := "you", "you have"
	if n.member != "" {
		who, have = n.member, n.member+" has"
	}
	ep := ""
	if n.episode > 0 {
		ep = fmt.Sprintf("S%dE%d ", n.season, n.episode)
	}
	switch n.kind {
	case watchResume:
		return fmt.Sprintf("%s stopped %sat %s of %s (%s left), %s", who, ep, clock(n.position), clock(n.duration), clock(max(0, n.duration-n.position)), agoText(now, n.at))
	case watchNext:
		return fmt.Sprintf("%s finished the episode before it %s; %sis next", who, agoText(now, n.at), ep)
	case watchNew:
		had := "you had"
		if n.member != "" {
			had = n.member + " had"
		}
		return fmt.Sprintf("new episode %sadded %s; %s watched every one before it", ep, agoText(now, n.at), had)
	case watchDone:
		return have + " watched all of it"
	case watchNextPart:
		return fmt.Sprintf("the next part of %q, which %s finished %s", n.of, who, agoText(now, n.at))
	case watchNobody:
		return "nobody at home has watched it"
	}
	return ""
}

// agoText is how many days ago at was by the calendar at home: an episode
// finished yesterday afternoon was "today" to somebody asking this morning.
func agoText(now, at time.Time) string {
	day := func(t time.Time) time.Time {
		y, m, d := t.In(vietnamTime).Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	d := int(day(now).Sub(day(at)).Hours() / 24)
	switch {
	case d <= 0:
		return "today"
	case d == 1:
		return "yesterday"
	}
	return strconv.Itoa(d) + " days ago"
}

func seconds(d time.Duration) int { return int(d / time.Second) }

// movieNote is where a member is in a movie; false when they never started it.
func movieNote(m plex.Item, st filmState) (watchNote, bool) {
	switch {
	case st.inProgress():
		return watchNote{kind: watchResume, position: st.position, duration: seconds(m.Duration), at: st.lastWatched}, true
	case st.finished():
		return watchNote{kind: watchDone, at: st.lastWatched}, true
	}
	return watchNote{}, false
}

// showNote is the episode to watch now and where the member is in the show:
// the episode being watched, the one after the last finished (new when it
// arrived after that), or the whole show done. False for a show never started.
func showNote(episodes []plex.Item, states map[string]filmState) (plex.Item, watchNote, bool) {
	ep, st, ok := nextUp(episodes, states)
	if !ok {
		for _, e := range episodes {
			if s := states[filmID(e.Key)]; s.fraction > filmStartedFraction {
				return plex.Item{}, watchNote{kind: watchDone, at: s.lastWatched}, true
			}
		}
		return plex.Item{}, watchNote{}, false
	}
	n := watchNote{season: ep.Season, episode: ep.Index}
	switch {
	case st.inProgress():
		n.kind, n.position, n.duration, n.at = watchResume, st.position, seconds(ep.Duration), st.lastWatched
	case ep.AddedAt.After(st.lastWatched):
		n.kind, n.at = watchNew, ep.AddedAt
	default:
		n.kind, n.at = watchNext, st.lastWatched
	}
	return ep, n, true
}

// noted is a card with its note written.
func noted(c agentCard, n watchNote, now time.Time) agentCard {
	c.note, c.watchedAt = n.line(now), n.at
	c.NextPart = n.kind == watchNextPart
	if n.kind == watchResume {
		c.leftSeconds = max(0, n.duration-n.position)
	}
	return c
}

// fittingIn is the cards whose time to watch, what is left of one stopped
// part way, fits in maxMinutes; all of them when maxMinutes is 0.
func fittingIn(cards []agentCard, maxMinutes int) []agentCard {
	if maxMinutes <= 0 {
		return cards
	}
	var out []agentCard
	for _, c := range cards {
		need := c.leftSeconds
		if need == 0 {
			switch {
			case c.Film != nil:
				need = c.Film.DurationSeconds
			case c.Video != nil:
				need = int(c.Video.DurationSeconds)
			}
		}
		if need > 0 && need <= maxMinutes*60 {
			out = append(out, c)
		}
	}
	return out
}

// continuingFilms is what a member is in the middle of in Plex lately,
// newest first: movies left half way and shows' episodes being watched or
// next, within agentWatchingWindow; a new episode of a show they had caught
// up with, by its arrival. A show's card is the episode, which plays.
func continuingFilms(g *Gateway, ix *filmIndex, states map[string]filmState, now time.Time, member string) []agentCard {
	type dated struct {
		card agentCard
		at   time.Time
	}
	var found []dated
	recent := func(at time.Time) bool { return now.Sub(at) <= agentWatchingWindow }
	for _, m := range ix.movies {
		if n, ok := movieNote(m, states[filmID(m.Key)]); ok && n.kind == watchResume && recent(n.at) {
			n.member = member
			card := g.movieCard(ix, m, states)
			found = append(found, dated{noted(agentCard{Source: sourceFilms, Film: &card}, n, now), n.at})
		}
	}
	for _, show := range ix.shows {
		ep, n, ok := showNote(ix.episodes[show.Key], states)
		if !ok || n.kind == watchDone || !recent(n.at) {
			continue
		}
		n.member = member
		card := episodeCard(show, ep, states[filmID(ep.Key)])
		found = append(found, dated{noted(agentCard{Source: sourceFilms, Film: &card}, n, now), n.at})
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].at.After(found[j].at) })
	out := make([]agentCard, 0, len(found))
	for _, d := range found {
		out = append(out, d.card)
	}
	return out
}

// musicTitleWords are words a music upload's title carries, folded: YouTube
// files much of the household's music (a "LK Bolero" mix) under no topic or
// People & Blogs, so the title is read too.
var musicTitleWords = []string{"nhac", "lk", "lien khuc", "bolero", "tru tinh", "dan ca", "karaoke", "music", "song", "songs", "mv", "album", "playlist", "remix", "nonstop", "hoa tau"}

// isMusicVideo reports a music upload: filed under Music, a ♪ in its title,
// or a music word in it.
func isMusicVideo(v *catalogv1.Video) bool {
	if slices.ContainsFunc(v.GetTopics(), func(t string) bool { return strings.EqualFold(t, "Music") }) || strings.ContainsRune(v.GetTitle(), '♪') {
		return true
	}
	words := " " + strings.Join(strings.FieldsFunc(foldVietnamese(v.GetTitle()), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	}), " ") + " "
	return slices.ContainsFunc(musicTitleWords, func(w string) bool { return strings.Contains(words, " "+w+" ") })
}

// isLongWatch is a YouTube video one can be in the middle of: long, and not music.
func isLongWatch(v *catalogv1.Video) bool {
	return !strings.HasPrefix(v.GetId(), filmIDPrefix) && v.GetDurationSeconds() >= agentLongVideoSeconds && !isMusicVideo(v)
}

// continuingVideos is the long YouTube videos in a history left half way
// within agentWatchingWindow, in the history's order, each opening where it
// was left.
func continuingVideos(history []*catalogv1.Video, now time.Time, member string) []agentCard {
	var out []agentCard
	for _, v := range history {
		us := v.GetUserState()
		if !isLongWatch(v) || us == nil {
			continue
		}
		st := filmState{fraction: us.GetWatchProgress(), position: int(us.GetWatchPositionSeconds()), lastWatched: us.GetLastWatchedAt().AsTime()}
		if !st.inProgress() || now.Sub(st.lastWatched) > agentWatchingWindow {
			continue
		}
		dto := libraryDTO(v)
		card := agentCard{Source: sourceHistory, Video: &dto, StartSeconds: st.position}
		out = append(out, noted(card, watchNote{kind: watchResume, member: member, position: st.position, duration: int(v.GetDurationSeconds()), at: st.lastWatched}, now))
	}
	return out
}

// partNumber is "Phần 2", "Part 3", "tập 12", "#4" in a title.
var partNumber = regexp.MustCompile(`(?i)(?:^|[^\pL\pN])(phần|phan|part|tập|tap|ep|episode|kỳ|#)\.?\s*(\d{1,3})(?:[^\pN]|$)`)

// partOf is a title's series (its words without the part) and its part number.
func partOf(title string) (string, int, bool) {
	m := partNumber.FindStringSubmatchIndex(title)
	if m == nil {
		return "", 0, false
	}
	n, err := strconv.Atoi(title[m[4]:m[5]])
	if err != nil {
		return "", 0, false
	}
	stem := title[:m[2]] + " " + title[m[5]:]
	return strings.Join(strings.FieldsFunc(foldVietnamese(stem), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127)
	}), " "), n, true
}

// isNextPart reports a title that is the part right after another's, of the same series.
func isNextPart(finished, candidate string) bool {
	_, n1, ok1 := partOf(finished)
	_, n2, ok2 := partOf(candidate)
	return ok1 && ok2 && seriesOf(finished) == seriesOf(candidate) && n2 == n1+1
}

// seriesOf is the series a title's part belongs to: its words before the
// part, since what follows changes with the episode ("Tập 47 Cuối"), or the
// words after when it opens with the part. Empty when it names no part.
func seriesOf(title string) string {
	m := partNumber.FindStringSubmatchIndex(title)
	if m == nil {
		return ""
	}
	if before, _, _ := partOf(title[:m[5]]); before != "" {
		return before
	}
	whole, _, _ := partOf(title)
	return whole
}

// channelSeries is seriesOf within its channel: two channels each have a
// "Vlog #4". Empty when the title names no part.
func channelSeries(channel, title string) string {
	if s := seriesOf(title); s != "" {
		return channel + "\x00" + s
	}
	return ""
}

// latestOfEach is the cards latest first, each series once, at its latest:
// an episode opened out of turn days ago is not a second thing being watched.
func latestOfEach(cards []agentCard) []agentCard {
	sorted := slices.Clone(cards)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].watchedAt.After(sorted[j].watchedAt) })
	seen := map[string]bool{}
	return slices.DeleteFunc(sorted, func(c agentCard) bool {
		if c.Video == nil {
			return false
		}
		series := channelSeries(c.Video.ChannelName, c.Video.Title)
		if series == "" {
			return false
		}
		if seen[series] {
			return true
		}
		seen[series] = true
		return false
	})
}

// bySeries is a day's cards with each series together, its episodes in
// order, the longest watched first, and a line saying which episodes of each:
// counting them from the cards, the model said "tập 11 tới 15" of a day that
// began at 10.
func bySeries(cards []agentCard) ([]agentCard, string) {
	type run struct {
		name  string
		parts []int
		cards []agentCard
		spent time.Duration
	}
	var runs []*run
	bySeries := map[string]*run{}
	for _, c := range cards {
		var key string
		var part int
		if c.Video != nil {
			key = channelSeries(c.Video.ChannelName, c.Video.Title)
			_, part, _ = partOf(c.Video.Title)
		}
		r := bySeries[key]
		if key == "" || r == nil {
			r = &run{}
			runs = append(runs, r)
			if key != "" {
				bySeries[key] = r
				r.name = seriesName(c.Video.Title)
			}
		}
		r.parts, r.cards, r.spent = append(r.parts, part), append(r.cards, c), r.spent+c.spent
	}
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].spent > runs[j].spent })
	var out []agentCard
	var lines []string
	for _, r := range runs {
		sort.SliceStable(r.cards, func(i, j int) bool {
			_, a, _ := partOf(r.cards[i].title())
			_, b, _ := partOf(r.cards[j].title())
			return a < b
		})
		out = append(out, r.cards...)
		if r.name != "" && len(r.cards) > 1 {
			lines = append(lines, fmt.Sprintf("%s: episodes %s, about %d min in all", r.name, numberRuns(r.parts), int(r.spent.Minutes())))
		}
	}
	return out, strings.Join(lines, "\n")
}

// numberRuns is numbers as "10-12, 47".
func numberRuns(numbers []int) string {
	sorted := slices.Clone(numbers)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)
	var out []string
	for i := 0; i < len(sorted); {
		j := i
		for j+1 < len(sorted) && sorted[j+1] == sorted[j]+1 {
			j++
		}
		text := strconv.Itoa(sorted[i])
		if j > i {
			text += "-" + strconv.Itoa(sorted[j])
		}
		out = append(out, text)
		i = j + 1
	}
	return strings.Join(out, ", ")
}

// nextInHistory is the part after finished among what they have opened,
// when they have not watched it, and whether they have opened it at all.
func nextInHistory(finished *catalogv1.Video, history []*catalogv1.Video) (*catalogv1.Video, bool) {
	for _, v := range history {
		if v.GetChannel().GetName() != finished.GetChannel().GetName() || !isNextPart(finished.GetTitle(), v.GetTitle()) {
			continue
		}
		if v.GetUserState().GetWatchProgress() > filmStartedFraction {
			return nil, true
		}
		return v, true
	}
	return nil, false
}

// nextPartTitle is the title the next part would most likely have.
func nextPartTitle(title string) string {
	m := partNumber.FindStringSubmatchIndex(title)
	if m == nil {
		return title
	}
	n, _ := strconv.Atoi(title[m[4]:m[5]])
	return title[:m[4]] + strconv.Itoa(n+1) + title[m[5]:]
}

// finishedParts is the long videos finished within agentWatchingWindow
// whose titles name a part, the latest of each series, newest first, at most
// agentPartsLooked.
func finishedParts(history []*catalogv1.Video, now time.Time) []*catalogv1.Video {
	var out []*catalogv1.Video
	seen := map[string]bool{}
	for _, v := range history {
		us := v.GetUserState()
		if !isLongWatch(v) || us == nil || us.GetWatchProgress() <= filmFinishedFraction {
			continue
		}
		if now.Sub(us.GetLastWatchedAt().AsTime()) > agentWatchingWindow {
			continue
		}
		series := channelSeries(v.GetChannel().GetName(), v.GetTitle())
		if series != "" && !seen[series] {
			seen[series] = true
			out = append(out, v)
			if len(out) == agentPartsLooked {
				break
			}
		}
	}
	return out
}

// filmAsk is search_films's narrowing of the library.
type filmAsk struct {
	Query      string `json:"query"`
	Genre      string `json:"genre"`
	Like       string `json:"like"`
	New        bool   `json:"new"`
	Vietnamese bool   `json:"vietnamese"`
	MaxMinutes int    `json:"max_minutes"`
}

// narrows reports an ask past a title or a genre alone.
func (a filmAsk) narrows() bool {
	return strings.TrimSpace(a.Like) != "" || a.New || a.Vietnamese || a.MaxMinutes > 0
}

// filmArrived is when a film last brought something new: a show's newest episode.
func filmArrived(ix *filmIndex, it plex.Item) time.Time {
	at := it.AddedAt
	for _, e := range ix.episodes[it.Key] {
		if e.AddedAt.After(at) {
			at = e.AddedAt
		}
	}
	return at
}

// filmLength is a movie's length, or a show's episodes' (its first).
func filmLength(ix *filmIndex, it plex.Item) time.Duration {
	if it.Kind == plex.KindShow {
		if eps := ix.episodes[it.Key]; len(eps) > 0 {
			return eps[0].Duration
		}
		return 0
	}
	return it.Duration
}

// filmAskKeeps reports a movie or show the ask allows. vietnamese reports a
// film that can be heard in Vietnamese; it is asked only when wanted.
func filmAskKeeps(a filmAsk, ix *filmIndex, it plex.Item, now time.Time, vietnamese func(plex.Item) bool) bool {
	if q := strings.TrimSpace(a.Query); q != "" && !filmMatches(it, q) {
		return false
	}
	if g := strings.TrimSpace(a.Genre); g != "" && !slices.ContainsFunc(it.Genres, func(x string) bool {
		return strings.Contains(foldVietnamese(x), foldVietnamese(g))
	}) {
		return false
	}
	if a.New && now.Sub(filmArrived(ix, it)) > agentNewFilmWindow {
		return false
	}
	if a.MaxMinutes > 0 {
		if l := filmLength(ix, it); l <= 0 || l > time.Duration(a.MaxMinutes)*time.Minute {
			return false
		}
	}
	return !a.Vietnamese || vietnamese(it)
}

// likeScore is how much a film is like another: two for each genre shared,
// three for each of the target's first five cast in it too. Zero for itself.
func likeScore(target, it plex.Item) int {
	if it.Key == target.Key {
		return 0
	}
	score := 0
	for _, g := range it.Genres {
		if slices.Contains(target.Genres, g) {
			score += 2
		}
	}
	cast := target.Cast[:min(5, len(target.Cast))]
	for _, p := range it.Cast {
		if slices.ContainsFunc(cast, func(c plex.Person) bool { return c.Name == p.Name }) {
			score += 3
		}
	}
	return score
}

// whoAsked is continue_watching's who as the tool reads it: empty for the
// person asking. The model passed a stray quote ("\"", "\"\"") or a word for
// itself, which named nobody and answered with nothing; and it passed
// everyone for a plain "hôm nay xem gì", which told a grandmother what every
// other member was in the middle of. Everyone stands only when the question
// names the household.
func whoAsked(who, question string) string {
	who = strings.Trim(strings.TrimSpace(who), "\"'“”‘’ .,")
	switch foldVietnamese(who) {
	case "", "me", "i", "myself", "tao", "toi", "minh", "ta", "em", "con", "chau":
		return ""
	case "everyone":
		q := foldVietnamese(question)
		for _, w := range []string{"ca nha", "moi nguoi", "nha minh", "nha ta", "everyone", "family", "ai dang", "ai cung"} {
			if strings.Contains(q, w) {
				return "everyone"
			}
		}
		return ""
	}
	return who
}

// profileNamed is the member a name says, accents or not.
func profileNamed(list []profile, name string) (profile, bool) {
	want := foldVietnamese(strings.TrimSpace(name))
	if want == "" {
		return profile{}, false
	}
	for _, p := range list {
		if foldVietnamese(p.Name) == want {
			return p, true
		}
	}
	for _, p := range list {
		if strings.Contains(foldVietnamese(p.Name), want) {
			return p, true
		}
	}
	return profile{}, false
}

// bareYes is a whole message that only says yes, folded and unpunctuated.
var bareYes = map[string]bool{
	"u": true, "uh": true, "um": true, "co": true, "ok": true, "oke": true, "okay": true, "yes": true, "duoc": true, "dong y": true,
	"xem di": true, "xem tiep": true, "mo di": true, "u xem di": true, "u xem tiep": true, "co xem tiep": true, "ok xem di": true,
	"ok xem tiep": true, "u mo di": true, "co mo di": true, "xem luon": true, "mo luon": true, "u di": true, "sure": true, "play it": true,
}

// carryOnWords is every word a request to carry on with what they are
// watching is made of; one more names something, and is the model's. "vin"
// is "phim" as the remote's microphone hears it.
var carryOnWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields("tiep tuc xem coi mo phat chay cho bat bo phim vin cai dang do hom qua do nay luon di nha nhe nhen nghe a oi u ok roi thoi tao toi minh con chau em me giup gium dum lai") {
		carryOnWords[w] = true
	}
}

// carriesOn reports a request to play on what they are in the middle of,
// naming nothing ("tiếp bộ phim", "xem tiếp đi"). A bare "tiếp tục" may be
// about what was just said.
func carriesOn(question string) bool {
	next, watching := false, false
	for _, w := range strings.FieldsFunc(foldVietnamese(question), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') }) {
		if !carryOnWords[w] {
			return false
		}
		next = next || w == "tiep"
		watching = watching || slices.Contains([]string{"xem", "coi", "phim", "vin"}, w)
	}
	return next && watching
}

// carriedOn is which of what they are in the middle of "tiếp bộ phim" means:
// the latest film or episode, never the news left half way after it.
func carriedOn(cards []agentCard) (agentCard, bool) {
	for _, c := range cards {
		if c.Film != nil || c.Video != nil && seriesOf(c.Video.Title) != "" {
			return c, true
		}
	}
	return agentCard{}, false
}

// carriedOnName is the series a request to carry on named ("tiếp tục duyên
// vận"), as the model heard it; empty for any other request.
func carriedOnName(question string, calls []toolCall) string {
	words := strings.Fields(plainWords(question))
	// "trực tiếp" is live, not "tiếp".
	if !slices.Contains(words, "tiep") && !slices.Contains(words, "continue") || strings.Contains(strings.Join(words, " "), "truc tiep") {
		return ""
	}
	for _, c := range calls {
		var a struct {
			Title string `json:"title"`
			Open  bool   `json:"open"`
		}
		if c.Name == episodesTool && json.Unmarshal([]byte(c.Args), &a) == nil && a.Open {
			return strings.TrimSpace(a.Title)
		}
	}
	return ""
}

// offerInstead answers a request to carry on with something not found: it says
// so, and offers what they are in the middle of, which a yes opens. Left to the
// model, it said it was opening the one it had not found.
func offerInstead(ctx context.Context, rec agentRecord, q agentQuestion, src agentTools, name string, emit func(agentEvent)) agentRecord {
	lookCtx, cancel := context.WithTimeout(ctx, agentToolBudget)
	defer cancel()
	cards, _, err := src.continuing(lookCtx, "", 0)
	card, ok := carriedOn(cards)
	ok = ok && err == nil
	rec.Answer = notFoundWords(name, card, ok, q.English)
	if ok {
		rec.Shown = []agentCard{card}
		emit(agentEvent{Type: "cards", Cards: rec.Shown, Intent: kindIntent[rec.Kind]})
	}
	emit(agentEvent{Type: "answer", Delta: rec.Answer})
	emit(agentEvent{Type: "done", Intent: kindIntent[rec.Kind], MoreQuery: name})
	return rec
}

// notFoundWords says name was not found, and offers card when there is one.
func notFoundWords(name string, card agentCard, offered, english bool) string {
	switch {
	case english && offered:
		return fmt.Sprintf("I can't find %s. You are part way through %s ⟦1⟧, carry on with it?", name, spokenName(card, true))
	case english:
		return fmt.Sprintf("I can't find %s.", name)
	case offered:
		return fmt.Sprintf("Mình không thấy %s. Bạn đang dở %s ⟦1⟧, xem tiếp không?", name, spokenName(card, false))
	}
	return fmt.Sprintf("Mình không thấy %s.", name)
}

var citedCard = regexp.MustCompile(`⟦(\d+)⟧`)

// halfWatched reports a card the answer offered to carry on: an episode,
// a film with progress, the next part of a series, a video that opens part way and was not found in
// its captions (a kept card loses its passage, never its source).
func halfWatched(c agentCard) bool {
	if f := c.Film; f != nil {
		return f.Kind == string(plex.KindEpisode) || f.Progress > 0
	}
	return c.Video != nil && (c.NextPart || c.StartSeconds > 0 && c.Source != sourceTranscript)
}

// yesTo is what a bare yes opens: of the last answer's cards, the first it
// named that is something to carry on, else the first such card shown.
// False when the message is more than a yes, nothing to carry on was
// shown, or an action at home waits for that yes.
func yesTo(question string, records []agentRecord) (agentCard, bool) {
	words := strings.Join(strings.FieldsFunc(foldVietnamese(question), func(r rune) bool {
		return !(r >= 'a' && r <= 'z')
	}), " ")
	if !bareYes[words] || len(records) == 0 {
		return agentCard{}, false
	}
	last := records[len(records)-1]
	if len(last.Actions) > 0 {
		return agentCard{}, false
	}
	for _, m := range citedCard.FindAllStringSubmatch(last.Answer, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil && n >= 1 && n <= len(last.Shown) && halfWatched(last.Shown[n-1]) {
			return last.Shown[n-1], true
		}
	}
	for _, c := range last.Shown {
		if halfWatched(c) {
			return c, true
		}
	}
	return agentCard{}, false
}
