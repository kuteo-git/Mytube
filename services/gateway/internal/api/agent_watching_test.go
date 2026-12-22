package api

import (
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/services/gateway/internal/plex"
)

var watchNow = time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC)

func days(n int) time.Duration { return time.Duration(n) * 24 * time.Hour }

func episode(key string, season, index int, added time.Time) plex.Item {
	return plex.Item{Key: key, Kind: plex.KindEpisode, Season: season, Index: index, Duration: 45 * time.Minute, AddedAt: added, ShowKey: "show"}
}

func TestAShowIsResumedAtTheEpisodeBeingWatched(t *testing.T) {
	eps := []plex.Item{episode("1", 1, 1, watchNow.Add(-days(90))), episode("2", 1, 2, watchNow.Add(-days(90)))}
	states := map[string]filmState{
		"plex-1": {fraction: 1, lastWatched: watchNow.Add(-days(3))},
		"plex-2": {fraction: 0.3, position: 800, lastWatched: watchNow.Add(-days(1))},
	}
	ep, note, ok := showNote(eps, states)
	if !ok || ep.Key != "2" || note.kind != watchResume || note.position != 800 || note.duration != 2700 || note.episode != 2 {
		t.Fatalf("got %v %+v %v, want episode 2 resumed at 800 of 2700", ep.Key, note, ok)
	}
}

func TestAFinishedEpisodeOffersTheNext(t *testing.T) {
	eps := []plex.Item{episode("1", 1, 1, watchNow.Add(-days(90))), episode("2", 1, 2, watchNow.Add(-days(90)))}
	states := map[string]filmState{"plex-1": {fraction: 1, lastWatched: watchNow.Add(-days(2))}}
	ep, note, ok := showNote(eps, states)
	if !ok || ep.Key != "2" || note.kind != watchNext || !note.at.Equal(watchNow.Add(-days(2))) {
		t.Fatalf("got %v %+v %v, want episode 2 as next, dated by the one finished", ep.Key, note, ok)
	}
}

func TestAnEpisodeAddedAfterCatchingUpIsNew(t *testing.T) {
	eps := []plex.Item{episode("1", 1, 1, watchNow.Add(-days(40))), episode("2", 1, 2, watchNow.Add(-days(4)))}
	states := map[string]filmState{"plex-1": {fraction: 1, lastWatched: watchNow.Add(-days(30))}}
	ep, note, ok := showNote(eps, states)
	if !ok || ep.Key != "2" || note.kind != watchNew || !note.at.Equal(watchNow.Add(-days(4))) {
		t.Fatalf("got %v %+v %v, want episode 2 as new, dated by its arrival", ep.Key, note, ok)
	}
}

func TestAShowWatchedToItsLastEpisodeIsDone(t *testing.T) {
	eps := []plex.Item{episode("1", 1, 1, watchNow.Add(-days(90))), episode("2", 1, 2, watchNow.Add(-days(90)))}
	states := map[string]filmState{
		"plex-1": {fraction: 1, lastWatched: watchNow.Add(-days(9))},
		"plex-2": {fraction: 1, lastWatched: watchNow.Add(-days(8))},
	}
	if _, note, ok := showNote(eps, states); !ok || note.kind != watchDone {
		t.Fatalf("got %+v %v, want done", note, ok)
	}
	if _, _, ok := showNote(eps, map[string]filmState{}); ok {
		t.Fatal("an untouched show has nothing to say")
	}
}

func TestAMovieSaysWhereItWasLeft(t *testing.T) {
	m := plex.Item{Key: "9", Kind: plex.KindMovie, Duration: 2 * time.Hour}
	if n, ok := movieNote(m, filmState{fraction: 0.5, position: 3600, lastWatched: watchNow}); !ok || n.kind != watchResume || n.duration != 7200 {
		t.Fatalf("got %+v %v", n, ok)
	}
	if n, ok := movieNote(m, filmState{fraction: 1}); !ok || n.kind != watchDone {
		t.Fatalf("got %+v %v", n, ok)
	}
	if _, ok := movieNote(m, filmState{fraction: 0.01}); ok {
		t.Fatal("a movie opened for a moment is not being watched")
	}
}

func TestANoteReadsAsTheModelNeedsIt(t *testing.T) {
	for _, c := range []struct {
		note watchNote
		want string
	}{
		{watchNote{kind: watchResume, season: 1, episode: 5, position: 750, duration: 2700, at: watchNow.Add(-days(2))}, "you stopped S1E5 at 12:30 of 45:00 (32:30 left), 2 days ago"},
		{watchNote{kind: watchResume, member: "Lượm", position: 60, duration: 600, at: watchNow.Add(-time.Hour)}, "Lượm stopped at 1:00 of 10:00 (9:00 left), today"},
		{watchNote{kind: watchNext, season: 2, episode: 1, at: watchNow.Add(-days(1))}, "you finished the episode before it yesterday; S2E1 is next"},
		{watchNote{kind: watchNew, season: 1, episode: 9, at: watchNow.Add(-days(3))}, "new episode S1E9 added 3 days ago; you had watched every one before it"},
		{watchNote{kind: watchDone}, "you have watched all of it"},
		{watchNote{kind: watchNextPart, of: "Lịch sử Việt Nam phần 1", at: watchNow.Add(-days(1))}, `the next part of "Lịch sử Việt Nam phần 1", which you finished yesterday`},
		{watchNote{kind: watchNobody}, "nobody at home has watched it"},
	} {
		if got := c.note.line(watchNow); got != c.want {
			t.Errorf("line = %q, want %q", got, c.want)
		}
	}
}

func testFilmIndex() *filmIndex {
	old := watchNow.Add(-days(200))
	show := plex.Item{Key: "show", Kind: plex.KindShow, Title: "Running Man", AddedAt: old}
	caught := plex.Item{Key: "caught", Kind: plex.KindShow, Title: "Caught Up", AddedAt: old}
	stale := plex.Item{Key: "stale", Kind: plex.KindShow, Title: "Left Long Ago", AddedAt: old}
	ix := &filmIndex{
		movies: []plex.Item{
			{Key: "m1", Kind: plex.KindMovie, Title: "Mid Movie", Duration: 2 * time.Hour, AddedAt: old},
			{Key: "m2", Kind: plex.KindMovie, Title: "Old Movie", Duration: 2 * time.Hour, AddedAt: old},
			{Key: "m3", Kind: plex.KindMovie, Title: "Never", Duration: 2 * time.Hour, AddedAt: old},
		},
		shows: []plex.Item{show, caught, stale},
		episodes: map[string][]plex.Item{
			"show":   {episode("s1", 1, 1, old), episode("s2", 1, 2, old)},
			"caught": {episode("c1", 1, 1, old), episode("c2", 1, 2, watchNow.Add(-days(5)))},
			"stale":  {episode("l1", 1, 1, old), episode("l2", 1, 2, old)},
		},
	}
	return ix
}

func TestContinuingFilmsAreWhatWasWatchedLately(t *testing.T) {
	states := map[string]filmState{
		"plex-m1": {fraction: 0.5, position: 3600, lastWatched: watchNow.Add(-days(2))},
		"plex-m2": {fraction: 0.5, position: 3600, lastWatched: watchNow.Add(-days(20))},
		"plex-s1": {fraction: 1, lastWatched: watchNow.Add(-days(1))},
		"plex-c1": {fraction: 1, lastWatched: watchNow.Add(-days(60))},
		"plex-l1": {fraction: 1, lastWatched: watchNow.Add(-days(40))},
	}
	got := continuingFilms(&Gateway{}, testFilmIndex(), states, watchNow, "")
	if ids := agentIDs(got); ids != "plex-s2,plex-m1,plex-c2" {
		t.Fatalf("continuing = %s, want the next episode, the movie of two days ago, then the new episode (newest first; nothing older than 15 days)", ids)
	}
	if got[0].Film.Kind != "episode" || !strings.Contains(got[0].note, "S1E2 is next") {
		t.Fatalf("the next episode is offered as an episode that plays: %+v %q", got[0].Film, got[0].note)
	}
}

func historyVideo(id string, seconds int32, fraction float32, at time.Time, topics ...string) *catalogv1.Video {
	return &catalogv1.Video{
		Id: id, Title: "Video " + id, DurationSeconds: seconds, Topics: topics,
		UserState: &catalogv1.VideoUserState{WatchProgress: fraction, WatchPositionSeconds: int32(float32(seconds) * fraction), LastWatchedAt: timestamppb.New(at)},
	}
}

func TestContinuingVideosAreLongNotMusicAndRecent(t *testing.T) {
	history := []*catalogv1.Video{
		historyVideo("doc", 3600, 0.4, watchNow.Add(-days(1))),
		historyVideo("song", 1200, 0.4, watchNow.Add(-days(1)), "Music"),
		historyVideo("short", 300, 0.4, watchNow.Add(-days(1))),
		historyVideo("old", 3600, 0.4, watchNow.Add(-days(16))),
		historyVideo("done", 3600, 0.99, watchNow.Add(-days(1))),
		historyVideo("plex-m1", 3600, 0.4, watchNow.Add(-days(1))),
	}
	got := continuingVideos(history, watchNow, "")
	if agentIDs(got) != "doc" {
		t.Fatalf("continuing videos = %s, want only the long, recent, unfinished, non-music one", agentIDs(got))
	}
	if got[0].StartSeconds != 1440 || !strings.Contains(got[0].note, "you stopped at 24:00 of 1:00:00 (36:00 left)") {
		t.Fatalf("it opens where it was left: %d %q", got[0].StartSeconds, got[0].note)
	}
}

func TestPartsAreReadFromTitles(t *testing.T) {
	for _, c := range []struct {
		title string
		n     int
		ok    bool
	}{
		{"Lịch sử Việt Nam - Phần 1", 1, true},
		{"Building a cabin PART 3 | woodworking", 3, true},
		{"Hành trình xuyên Việt tập 12", 12, true},
		{"Vlog #4: Đà Lạt", 4, true},
		{"Top 10 phim hay", 0, false},
	} {
		_, n, ok := partOf(c.title)
		if n != c.n || ok != c.ok {
			t.Errorf("partOf(%q) = %d %v, want %d %v", c.title, n, ok, c.n, c.ok)
		}
	}
	if !isNextPart("Lịch sử Việt Nam - Phần 1", "Lịch Sử Việt Nam - phần 2") {
		t.Error("part 2 follows part 1, case and accents aside")
	}
	if isNextPart("Lịch sử Việt Nam - Phần 1", "Lịch sử Việt Nam - Phần 3") || isNextPart("Lịch sử Việt Nam - Phần 1", "Địa lý Việt Nam - Phần 2") {
		t.Error("only the very next part of the same series")
	}
}

func TestFinishedPartsAreTheLongRecentOnesWithANumber(t *testing.T) {
	part := historyVideo("p1", 2400, 1, watchNow.Add(-days(2)))
	part.Title = "Lịch sử Việt Nam - Phần 1"
	plain := historyVideo("x", 2400, 1, watchNow.Add(-days(2)))
	song := historyVideo("s", 2400, 1, watchNow.Add(-days(2)), "Music")
	song.Title = "Liên khúc phần 1"
	got := finishedParts([]*catalogv1.Video{part, plain, song}, watchNow)
	if len(got) != 1 || got[0].GetId() != "p1" {
		t.Fatalf("finished parts = %v", got)
	}
}

func TestLikeScoresSharedGenresAndCast(t *testing.T) {
	target := plex.Item{Key: "t", Genres: []string{"Hành Động", "Gây Cấn"}, Cast: []plex.Person{{Name: "Lee Jung-jae"}}}
	both := plex.Item{Key: "b", Genres: []string{"Hành Động"}, Cast: []plex.Person{{Name: "Lee Jung-jae"}}}
	genre := plex.Item{Key: "g", Genres: []string{"Gây Cấn", "Hành Động"}}
	none := plex.Item{Key: "n", Genres: []string{"Hài"}}
	if !(likeScore(target, both) > likeScore(target, genre) && likeScore(target, genre) > 0 && likeScore(target, none) == 0) {
		t.Fatalf("scores: both %d, genre %d, none %d", likeScore(target, both), likeScore(target, genre), likeScore(target, none))
	}
	if likeScore(target, target) != 0 {
		t.Fatal("a film is not like itself")
	}
}

func TestAFilmAskKeepsWhatItNames(t *testing.T) {
	ix := testFilmIndex()
	ix.movies[0].Duration = 90 * time.Minute
	ix.movies[2].AddedAt = watchNow.Add(-days(2))
	keep := func(ask filmAsk, it plex.Item) bool {
		return filmAskKeeps(ask, ix, it, watchNow, func(plex.Item) bool { return false })
	}
	if !keep(filmAsk{MaxMinutes: 100}, ix.movies[0]) || keep(filmAsk{MaxMinutes: 100}, ix.movies[1]) {
		t.Error("max_minutes keeps a movie that fits")
	}
	if !keep(filmAsk{MaxMinutes: 50}, ix.shows[0]) || keep(filmAsk{MaxMinutes: 40}, ix.shows[0]) {
		t.Error("a show fits by its episodes' length")
	}
	if !keep(filmAsk{New: true}, ix.movies[2]) || keep(filmAsk{New: true}, ix.movies[1]) {
		t.Error("new keeps what arrived this week")
	}
	if !keep(filmAsk{New: true}, ix.shows[1]) {
		t.Error("a show with a new episode this week is new")
	}
	if keep(filmAsk{Vietnamese: true}, ix.movies[0]) {
		t.Error("vietnamese keeps only a film with a Vietnamese track")
	}
}

func TestWhoIsWatchingIsFoundByName(t *testing.T) {
	list := []profile{{ID: "u_lm", Name: "Lượm"}, {ID: "u_thnghim", Name: "Thử nghiệm"}}
	if p, ok := profileNamed(list, "luom"); !ok || p.ID != "u_lm" {
		t.Fatalf("got %+v %v", p, ok)
	}
	if _, ok := profileNamed(list, "Bố"); ok {
		t.Fatal("nobody is called Bố")
	}
}

func TestAnExactTitleBeingWatchedGoesToTheModel(t *testing.T) {
	tools := &fakeTools{exact: []agentCard{agentFilm("plex-1", "Running Man")}}
	if _, _, _, ok := exactAnswer(t.Context(), "running man", tools); !ok {
		t.Fatal("an untouched film still opens at once")
	}
	tools.exact[0].note = "you stopped S1E5 at 12:30 of 45:00, 2 days ago"
	if _, _, _, ok := exactAnswer(t.Context(), "running man", tools); ok {
		t.Fatal("a film being watched goes to the model, which says where they are")
	}
}

func TestWhatTheyAreInTheMiddleOfIsReadAndShownWithWhereItWasLeft(t *testing.T) {
	resumed := agentCard{Source: sourceFilms, Film: &filmCardDTO{ID: "plex-e5", Kind: "episode", Title: "Squid Game", Season: 1, Episode: 5}}
	resumed.note = "you stopped S1E5 at 12:30 of 45:00, 2 days ago"
	tools := &fakeTools{continuingOut: []agentCard{resumed}}
	brain := &fakeBrain{
		reply:  toolReply{Content: "Để mình xem", Calls: []toolCall{call("continue_watching", map[string]any{"who": "Lượm"})}},
		pieces: []string{`{"kind":"films","title":"","picks":["c1"],"open":""}`, "\nLượm đang dở tập 5 [c1]."},
	}
	events, _ := ask2(t, tools, brain, "Lượm đang xem dở gì")
	if strings.Join(tools.continuingWho, ",") != "Lượm" {
		t.Fatalf("asked about %v", tools.continuingWho)
	}
	if cards := eventsOf(events, "cards"); len(cards) != 1 || agentIDs(cards[0].Cards) != "plex-e5" {
		t.Fatalf("cards %+v", cards)
	}
	var said string
	for _, m := range brain.answered {
		said += m.Content
	}
	if !strings.Contains(said, "S1E5") || !strings.Contains(said, "you stopped S1E5 at 12:30 of 45:00, 2 days ago") {
		t.Fatalf("the answer reads the episode and where it was left: %s", said)
	}
}

func TestAFilmAskPastATitleReachesTheLibrary(t *testing.T) {
	tools := &fakeTools{filmsAskedOut: []agentCard{agentFilm("plex-1", "Alike")}}
	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("search_films", map[string]any{"like": "Squid Game", "vietnamese": true, "max_minutes": 50})}},
		pieces: []string{`{"kind":"films","title":"","picks":["c1"],"open":""}`, "\nĐây [c1]."},
	}
	ask2(t, tools, brain, "phim giống squid game có thuyết minh dưới 50 phút")
	if len(tools.filmAsks) != 1 || (tools.filmAsks[0] != filmAsk{Like: "Squid Game", Vietnamese: true, MaxMinutes: 50}) {
		t.Fatalf("asks %+v", tools.filmAsks)
	}
}

func TestStopRemindingMarksWhatTheyNamed(t *testing.T) {
	tools := &fakeTools{}
	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("stop_reminding", map[string]any{"title": "Running Man"})}},
		pieces: []string{`{"kind":"chat","title":"","picks":[],"open":""}`, "\nXong, mình không nhắc nữa."},
	}
	ask2(t, tools, brain, "đừng nhắc running man nữa")
	if strings.Join(tools.stopped, ",") != "Running Man" {
		t.Fatalf("stopped %v", tools.stopped)
	}
	var said string
	for _, m := range brain.answered {
		said += m.Content
	}
	if !strings.Contains(said, "Marked Running Man as watched.") {
		t.Fatalf("the answer is told it was done: %s", said)
	}
}

func TestAShowBeingWatchedComesAsItsEpisodeFirst(t *testing.T) {
	tools := &gatewayAgentTools{g: &Gateway{}}
	ix := testFilmIndex()
	states := map[string]filmState{"plex-s1": {fraction: 1, lastWatched: watchNow.Add(-days(1))}}
	got := tools.filmNotes(ix, states, func(it plex.Item) bool { return it.Key == "show" || it.Key == "m3" }, watchNow)
	if agentIDs(got) != "plex-m3,plex-s2,plex-show" {
		t.Fatalf("cards = %s, want the untouched movie, then the next episode before its show", agentIDs(got))
	}
	if got[0].note != "" || !strings.Contains(got[1].note, "S1E2 is next") || got[2].note != "" {
		t.Fatalf("notes %q %q %q", got[0].note, got[1].note, got[2].note)
	}
}

func TestABareYesOpensTheFirstThingOfferedThatTheyAreInTheMiddleOf(t *testing.T) {
	yt := agentVideo(sourceYouTube, "new", "A new video")
	movie := agentFilm("plex-m", "Mật Danh")
	movie.Film.Progress = 0.2
	ep := agentCard{Source: sourceFilms, Film: &filmCardDTO{ID: "plex-e", Kind: "episode", Title: "Squid Game", Season: 1, Episode: 5}}
	offer := agentRecord{Question: "tối nay xem gì", Shown: []agentCard{yt, movie, ep}, Answer: "Bạn đang dở Squid Game ⟦3⟧ và Mật Danh ⟦2⟧, xem tiếp không?", Kind: "films"}
	tools := &fakeTools{}
	brain := &fakeBrain{}
	events, rec := ask2(t, tools, brain, "Ừ, xem đi!", offer)
	if brain.chooses != 0 {
		t.Fatal("a yes to an offer needs no model")
	}
	done := events[len(events)-1]
	if done.OpenID != "plex-e" || agentIDs(rec.Shown) != "plex-e" || answerOf(events) == "" {
		t.Fatalf("opens the first offered in the answer's words, said: open %q shown %s answer %q", done.OpenID, agentIDs(rec.Shown), answerOf(events))
	}
}

func TestAYesIsTheModelsWhenNothingWasOfferedOrAnActionWaits(t *testing.T) {
	plain := agentRecord{Question: "nhạc bolero", Shown: []agentCard{agentVideo(sourceYouTube, "a", "A")}, Answer: "Đây ⟦1⟧", Kind: "playlist"}
	if _, ok := yesTo("ừ", []agentRecord{plain}); ok {
		t.Fatal("nothing half watched was offered")
	}
	ep := agentCard{Source: sourceFilms, Film: &filmCardDTO{ID: "plex-e", Kind: "episode"}}
	waiting := agentRecord{Shown: []agentCard{ep}, Answer: "⟦1⟧ nhé?", Actions: []agentPending{{}}}
	if _, ok := yesTo("ừ", []agentRecord{waiting}); ok {
		t.Fatal("a yes to a waiting action at home is that action's")
	}
	offer := agentRecord{Shown: []agentCard{ep}, Answer: "Xem tiếp ⟦1⟧ không?"}
	if _, ok := yesTo("cái thứ hai", []agentRecord{offer}); ok {
		t.Fatal("only a bare yes")
	}
	if c, ok := yesTo("ok", []agentRecord{offer}); !ok || c.id() != "plex-e" {
		t.Fatal("ok is a yes")
	}
}

func TestMusicIsKnownByItsTitleTooWhenYouTubeFilesItElsewhere(t *testing.T) {
	for title, music := range map[string]bool{
		"LK Nhạc Trữ Tình Bolero KHÔNG QUẢNG CÁO Cả Xóm Phê":                  true,
		"BẠC LIÊU HOÀI CỔ 💘 LK DÂN CA TRỮ TÌNH Hay Nhất 2022":                true,
		"Trách Ai Vô Tình ♪ Mai Tiến Đạt ➤ LK Nhạc Vàng Xưa":                  true,
		"Đêm Nhạc Noel Hải Ngoại Nhiều Ca Sĩ 2026 | Liên Khúc":                true,
		"THAM VỌNG GIÀU SANG Tập 43 | Phim truyền hình Việt Nam":              false,
		"CUỘC CHIẾN BIÊN GIỚI VIỆT NAM - TRUNG QUỐC 1979":                     false,
		"Bạn thân bị sát hại, cô gái rơi vào tay kẻ biến thái | Review phim": false,
	} {
		if got := isMusicVideo(&catalogv1.Video{Title: title}); got != music {
			t.Errorf("isMusicVideo(%q) = %v, want %v", title, got, music)
		}
	}
}

func TestWhatFitsTheTimeTheyHaveIsWhatIsLeftOfIt(t *testing.T) {
	long := noted(agentFilm("plex-m", "Long"), watchNote{kind: watchResume, position: 1260, duration: 7200}, watchNow)
	nearlyDone := noted(agentFilm("plex-n", "Nearly done"), watchNote{kind: watchResume, position: 6000, duration: 7200}, watchNow)
	next := agentCard{Source: sourceFilms, Film: &filmCardDTO{ID: "plex-e", Kind: "episode", DurationSeconds: 2700}}
	next = noted(next, watchNote{kind: watchNext, episode: 2}, watchNow)
	got := fittingIn([]agentCard{long, nearlyDone, next}, 40)
	if agentIDs(got) != "plex-n" {
		t.Fatalf("fits in 40 minutes: %s, want only the movie with 20 minutes left", agentIDs(got))
	}
	if agentIDs(fittingIn([]agentCard{long, next}, 0)) != "plex-m,plex-e" {
		t.Fatal("no time given keeps everything")
	}
}

func TestAPassageFoundInCaptionsIsNotSomethingBeingCarriedOn(t *testing.T) {
	// Kept in the conversation, a passage card has lost its words but not
	// its second: it must not pass for a video left half way.
	said := agentVideo(sourceTranscript, "said", "Where it is said")
	said.StartSeconds = 300
	offer := agentRecord{Shown: []agentCard{said}, Answer: "Ở phút 5 ⟦1⟧ nhé?"}
	if _, ok := yesTo("ok", []agentRecord{offer}); ok {
		t.Fatal("a passage is not an offer to carry on")
	}
}
