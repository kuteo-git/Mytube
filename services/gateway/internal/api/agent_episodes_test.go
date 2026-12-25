package api

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// part is one upload of a series on a channel.
func part(channel, title string, seconds int32) agentCard {
	c := agentVideo(sourceYouTube, channel+title, title)
	c.Video.ChannelName, c.Video.DurationSeconds = channel, seconds
	return c
}

func parts(channel, name string, numbers ...int) []agentCard {
	var out []agentCard
	for _, n := range numbers {
		out = append(out, part(channel, fmt.Sprintf("%s Tập %d | Phim Bộ Việt Nam", name, n), 2700))
	}
	return out
}

func numbersOf(list []seriesEpisode) []int {
	var out []int
	for _, e := range list {
		out = append(out, e.number)
	}
	return out
}

func upTo(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i + 1
	}
	return out
}

func listOf(name string, cards []agentCard) episodeList {
	return episodeList{name: name, episodes: episodesAmong(cards, name, 0, "")}
}

func TestSeasonAndNumber(t *testing.T) {
	for title, want := range map[string][3]int{
		"THAM VỌNG GIÀU SANG Tập 19 | Phim Bộ":   {1, 19, 1},
		"THAM VỌNG GIÀU SANG Tập 47 Cuối | THVL": {1, 47, 1},
		"Funny with Đômakase Ep01 #mixigaming":   {1, 1, 1},
		"Cạm Bẫy Phần 2 Tập 5":                   {2, 5, 1},
		"Attack on Titan (S4 Part 3)":            {4, 3, 1},
		"CHUYỆN MA | TẬP 619: PHẦN 14: QUỶ NGẢI": {1, 619, 1},
		"Cạm Bẫy Tập 5 Phần 2":                   {1, 5, 1},
		"Chuyện Ma Phần 5":                       {1, 5, 1},
		"Tuyển tập 1-5 | Cạm Bẫy Tập 1-5":        {0, 0, 0},
		"Cạm Bẫy tập 1 đến 5":                    {0, 0, 0},
		"Một video không có số":                  {1, 0, 0},
	} {
		s, n, ok := seasonAndNumber(title)
		if ok != (want[2] == 1) || ok && (s != want[0] || n != want[1]) {
			t.Errorf("%q = season %d number %d %v, want %v", title, s, n, ok, want)
		}
	}
}

func TestEpisodesAreInOrderOnceEachAndOfOneChannel(t *testing.T) {
	cards := parts("THVL Phim", "THAM VỌNG GIÀU SANG", 10, 2, 1, 9)
	cards = append(cards, parts("Reup", "Tham Vọng Giàu Sang", 3, 2)...)
	cards = append(cards,
		part("THVL Phim", "THAM VỌNG GIÀU SANG Tập 2 | Trích đoạn", 60),
		part("THVL Phim", "Trailer THAM VỌNG GIÀU SANG Tập 11", 90),
		part("THVL Phim", "PHIM KHÁC Tập 3", 2700),
		part("THVL Phim", "Phim Trên THVL - Kỳ 465: Gặp gỡ diễn viên THAM VỌNG GIÀU SANG", 2700),
		part("THVL Phim", "THAM VỌNG GIÀU SANGNAM Tập 4", 2700))
	got := episodesAmong(cards, "tham vong giau sang", 0, "")
	if !slices.Equal(numbersOf(got), []int{1, 2, 9, 10}) {
		t.Fatalf("got %v", numbersOf(got))
	}
	if d := got[1].card.Video.DurationSeconds; d != 2700 {
		t.Errorf("episode 2 is the %d second clip, want the whole one", d)
	}
}

func TestTheListIsNamedAsItsUploadsNameIt(t *testing.T) {
	cards := []agentCard{part("K", "Phim Mới 2025 | Trọn bộ Liệt Hỏa Như Ca - Tập 1", 9), part("K", "(Lồng tiếng) Liệt Hỏa Như Ca - Tập 2", 9)}
	if got := listName(episodesAmong(cards, "liet hoa nhu ca", 0, ""), "liet hoa nhu ca"); got != "Liệt Hỏa Như Ca" {
		t.Errorf("named %q", got)
	}
	if got := listName(episodesAmong([]agentCard{part("K", "Tập 1 | Cốc Vũ", 9)}, "Cốc Vũ", 0, ""), "Cốc Vũ"); got != "Cốc Vũ" {
		t.Errorf("named %q", got)
	}
}

func TestTheChannelTheyWatchItOnIsKept(t *testing.T) {
	cards := append(parts("Kênh A", "Cạm Bẫy", upTo(10)...), parts("Kênh B", "Cạm Bẫy", upTo(7)...)...)
	if got := episodesAmong(cards, "Cạm Bẫy", 0, "Kênh B"); len(got) != 7 {
		t.Errorf("got %d episodes, want Kênh B's 7", len(got))
	}
	cards = append(parts("Kênh A", "Cạm Bẫy", upTo(10)...), parts("Kênh B", "Cạm Bẫy", 1, 2)...)
	if got := episodesAmong(cards, "Cạm Bẫy", 0, "Kênh B"); len(got) != 10 {
		t.Errorf("got %d episodes, want the whole series from Kênh A", len(got))
	}
}

func TestTheRestOfASeriesComesFromItsOwnChannel(t *testing.T) {
	inId := func(id string, cards []agentCard) []agentCard {
		for _, c := range cards {
			c.Video.ChannelID = id
		}
		return cards
	}
	found := append(inId("UCthvl", parts("THVL Phim", "Tham Vọng Giàu Sang", 1, 2, 60)), inId("UCreup", parts("Reup", "Tham Vọng Giàu Sang", 5, 6))...)
	var asked string
	var listed int32
	got := wholeSeries(found, "Tham Vọng Giàu Sang", 0, "", func(channelID string, limit int32) []agentCard {
		asked, listed = channelID, limit
		// An upload shared with another channel is named for both.
		return inId("UCthvl", parts("THVL Phim and Phim Việt", "THAM VỌNG GIÀU SANG", upTo(60)...))
	})
	if asked != "UCthvl" || listed != agentEpisodesLeast || !slices.Equal(numbersOf(got), upTo(60)) {
		t.Errorf("asked %q for %d, got %v", asked, listed, numbersOf(got))
	}
	none := wholeSeries(nil, "X", 0, "", func(string, int32) []agentCard { t.Error("searched no channel"); return nil })
	if len(none) != 0 {
		t.Errorf("got %v", numbersOf(none))
	}
}

func listReply() toolReply {
	return toolReply{Calls: []toolCall{call("all_episodes", map[string]any{"title": "Tham Vọng Giàu Sang"})}}
}

func TestTheWholeListIsShownInOrderWithNoSecondModelCall(t *testing.T) {
	list := listOf("THAM VỌNG GIÀU SANG", parts("THVL Phim", "THAM VỌNG GIÀU SANG", append([]int{47}, upTo(43)...)...))
	list.reached = &seriesEpisode{season: 1, number: 18}
	brain := &fakeBrain{reply: listReply()}
	events, rec := ask2(t, &fakeTools{episodesOut: list}, brain, "toàn bộ danh sách của phim tham vọng giàu sang")
	if len(rec.Shown) != 44 || !strings.Contains(rec.Shown[43].title(), "Tập 47") {
		t.Fatalf("shown %d, last %q", len(rec.Shown), rec.Shown[len(rec.Shown)-1].title())
	}
	if got := rec.Shown[43].Number; got != 47 || strings.Contains(rec.Answer, "⟦") {
		t.Errorf("the 44th card wears %d, answer %q", got, rec.Answer)
	}
	if len(brain.answered) != 0 {
		t.Error("the model was asked to pick among the episodes")
	}
	said := answerOf(events)
	for _, want := range []string{"tập 1 tới tập 47", "chưa tìm thấy tập 44", "Lần trước bạn xem tập 18"} {
		if !strings.Contains(said, want) {
			t.Errorf("%q lacks %q", said, want)
		}
	}
	if done := events[len(events)-1]; done.OpenID != "" || done.PlaylistTitle != "THAM VỌNG GIÀU SANG" {
		t.Errorf("done = %+v", done)
	}
}

func TestANumberAfterTheListOpensThatEpisode(t *testing.T) {
	list := listOf("X", parts("K", "X", 1, 2, 5, 19))
	_, listed := ask2(t, &fakeTools{episodesOut: list}, &fakeBrain{reply: listReply()}, "toàn bộ danh sách phim X")
	for _, said := range []string{"tập 19", "mở tập 19 đi", "số 19", "19", "Xem tập 19 nha"} {
		brain := &fakeBrain{}
		events, _ := ask2(t, &fakeTools{}, brain, said, listed)
		if got := events[len(events)-1].OpenID; got != "KX Tập 19 | Phim Bộ Việt Nam" || brain.chooses != 0 {
			t.Errorf("%q opened %q after %d model calls", said, got, brain.chooses)
		}
	}
	if c := episodePicked("tập 19", []agentRecord{listed}); len(c) != 1 || c[0].Number != 0 {
		t.Errorf("the opened card must wear no episode beside an answer that says ①: %+v", c)
	}
	for _, said := range []string{"tập 3", "tập 19 phim khác", "mở nhạc", "xem 19 phút", "phần 2 tập 19", "phần 2"} {
		if c := episodePicked(said, []agentRecord{listed}); len(c) > 0 {
			t.Errorf("%q opened %q", said, c[0].title())
		}
	}
	// The next number still means the list, though an episode was opened since.
	opened := agentRecord{Shown: list.cards()[:1], Calls: []agentCallNote{{Name: "open_episode"}}}
	if c := episodePicked("tập 5", []agentRecord{listed, opened}); len(c) != 1 || !strings.Contains(c[0].title(), "Tập 5") {
		t.Errorf("after an episode was opened: %+v", c)
	}
	other := agentRecord{Shown: list.cards()[:1], Calls: []agentCallNote{{Name: "search_youtube"}}}
	if c := episodePicked("tập 5", []agentRecord{listed, other}); len(c) > 0 {
		t.Error("the list was read past another answer")
	}
}

func TestTheSameNumberInTwoSeasonsAsksWhich(t *testing.T) {
	list := listOf("X", append(parts("K", "X Phần 1", 1, 5), parts("K", "X Phần 2", 1, 5)...))
	if len(list.episodes) != 4 {
		t.Fatalf("%d episodes", len(list.episodes))
	}
	_, listed := ask2(t, &fakeTools{episodesOut: list}, &fakeBrain{reply: listReply()}, "toàn bộ danh sách phim X")
	events, asked := ask2(t, &fakeTools{}, &fakeBrain{}, "tập 5", listed)
	if said := answerOf(events); said != "Tập 5 có ở phần 1 ⟦1⟧, phần 2 ⟦2⟧. Bạn muốn xem phần nào?" || len(asked.Shown) != 2 {
		t.Errorf("said %q over %d cards", said, len(asked.Shown))
	}
	events, _ = ask2(t, &fakeTools{}, &fakeBrain{}, "phần 2 tập 5", listed, asked)
	if got := events[len(events)-1].OpenID; !strings.Contains(got, "Phần 2 Tập 5") {
		t.Errorf("opened %q", got)
	}
}

func TestALongSeriesSaysHowManyWereFound(t *testing.T) {
	said := episodesWords(listOf("X", parts("K", "X", 1, 50, 99)), false)
	if !strings.Contains(said, "chỉ tìm được 3 tập") || strings.Contains(said, "chưa tìm thấy") {
		t.Errorf("said %q", said)
	}
}

func TestNoSuchSeriesIsSaid(t *testing.T) {
	brain := &fakeBrain{reply: listReply(), pieces: []string{"Mình không tìm thấy bộ đó."}}
	events, _ := ask2(t, &fakeTools{}, brain, "toàn bộ danh sách phim zzz")
	if len(brain.answered) == 0 || !strings.Contains(answerOf(events), "không tìm thấy") {
		t.Errorf("answered %q", answerOf(events))
	}
}
