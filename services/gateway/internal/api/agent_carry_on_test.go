package api

import (
	"strings"
	"testing"
)

func carryOnReply(title string) toolReply {
	return toolReply{Calls: []toolCall{call(episodesTool, map[string]any{"title": title, "open": true})}}
}

func halfWay(title string) agentCard {
	c := part("HTVC", title, 2700)
	c.StartSeconds, c.Source = 1200, sourceHistory
	return c
}

// "tiếp tục duyên vận" said it opened Duyên Vận and played this film, whose
// cast reads "Mỹ Duyên|Vân Trang" (2026-12-27).
const twoActorsOneName = "Phim Việt Nam Hay | Ánh Sáng Thiên Đường - Tập 1 | Lương Thế Thành, Mỹ Duyên|Vân Trang"

func TestASeriesIsNotNamedAcrossABar(t *testing.T) {
	uploads := []agentCard{part("K", "Mỹ Duyên|Vân Trang | Ánh Sáng Thiên Đường Tập 1", 2700), part("K", twoActorsOneName, 2700)}
	if got := episodesAmong(uploads, "Duyên Vận", 0, ""); len(got) != 0 {
		t.Errorf("Duyên Vận found %q", got[0].card.title())
	}
	if got := episodesAmong(uploads, "Ánh Sáng Thiên Đường", 0, ""); len(got) != 1 {
		t.Errorf("its own name found %d episodes", len(got))
	}
}

func TestASeriesWhoseNameHasABarIsFoundByAllOfItAndByEitherPart(t *testing.T) {
	uploads := []agentCard{
		part("K", "Thám Tử Lừng Danh Conan | Hồ Sơ Phá Án Tập 1", 1400),
		part("K", "Thám Tử Lừng Danh Conan ｜ Hồ Sơ Phá Án Tập 2", 1400),
	}
	for _, asked := range []string{"Thám Tử Lừng Danh Conan | Hồ Sơ Phá Án", "Thám tử lừng danh conan", "Hồ sơ phá án"} {
		if got := episodesAmong(uploads, asked, 0, ""); len(got) != 2 {
			t.Errorf("%q found %d of 2", asked, len(got))
		}
	}
}

func TestASeriesNotFoundOffersWhatTheyAreInTheMiddleOf(t *testing.T) {
	danhPhan := halfWay("DANH PHẬN TẬP 1 | Phim Truyện Việt Nam")
	brain := &fakeBrain{reply: carryOnReply("Duyên Vận"), pieces: []string{`{"kind":"videos","picks":[]}` + "\nMở Duyên Vận nha."}}
	events, offered := ask2(t, &fakeTools{continuingOut: []agentCard{danhPhan}}, brain, "tiếp tục duyên vận")
	done := events[len(events)-1]
	if said := answerOf(events); said != "Mình không thấy Duyên Vận. Bạn đang dở DANH PHẬN TẬP 1 ⟦1⟧, xem tiếp không?" || done.OpenID != "" || len(offered.Shown) != 1 {
		t.Fatalf("said %q, opened %q, %d cards", said, done.OpenID, len(offered.Shown))
	}

	series := listOf("DANH PHẬN", []agentCard{danhPhan, part("HTVC", "DANH PHẬN TẬP 2 | Phim Truyện Việt Nam", 2700)})
	events, _ = ask2(t, &fakeTools{episodesOut: series}, &fakeBrain{}, "ừ", offered)
	if got := events[len(events)-1].OpenID; got != danhPhan.id() {
		t.Errorf("a yes opened %q", got)
	}
}

func TestASeriesNotFoundWithNothingInProgressIsOnlySaid(t *testing.T) {
	events, rec := ask2(t, &fakeTools{}, &fakeBrain{reply: carryOnReply("Duyên Vận")}, "xem tiếp duyên vận")
	if said := answerOf(events); said != "Mình không thấy Duyên Vận." || len(rec.Shown) != 0 || len(eventsOf(events, "cards")) != 0 {
		t.Errorf("said %q over %d cards", said, len(rec.Shown))
	}
}

func TestTheOfferIsInEnglishForAnEnglishApp(t *testing.T) {
	said := notFoundWords("Duyên Vận", halfWay("DANH PHẬN TẬP 1 | Phim"), true, true)
	if said != "I can't find Duyên Vận. You are part way through DANH PHẬN TẬP 1 ⟦1⟧, carry on with it?" {
		t.Errorf("said %q", said)
	}
}

// What the model still answers: a film of that name was found, a series is
// opened for the first time, or "trực tiếp" (live) was heard.
func TestOnlyAMissingSeriesToCarryOnWithIsAnsweredWithoutTheModel(t *testing.T) {
	film := agentVideo(sourceYouTube, "v1", "Duyên Vận | Phim Lẻ Trọn Bộ")
	for question, tools := range map[string]*fakeTools{
		"tiếp tục duyên vận":     {youtubeOut: map[string][]agentCard{"Duyên Vận": {film}}},
		"mở phim duyên vận":      {},
		"mở duyên vận trực tiếp": {},
	} {
		reply := carryOnReply("Duyên Vận")
		reply.Calls = append(reply.Calls, call("search_youtube", map[string]any{"query": "Duyên Vận"}))
		brain := &fakeBrain{reply: reply, pieces: []string{`{"kind":"videos","picks":[]}` + "\nĐây nè."}}
		if events, _ := ask2(t, tools, brain, question); !strings.Contains(answerOf(events), "Đây nè") {
			t.Errorf("%q was not left to the model: %q", question, answerOf(events))
		}
	}
}

// all_episodes that found nothing left a turn read as a list of episodes: a
// yes to its card said "Mở  tập 0" with an unrelated video queued behind it.
func TestAnAnswerWithNoEpisodesIsNoList(t *testing.T) {
	half := halfWay("Một phim lẻ rất dài | Phim")
	last := agentRecord{Question: "mở phim X", Kind: "videos", Calls: []agentCallNote{{Name: episodesTool, Args: "{}"}},
		Shown: []agentCard{half, part("Q", "Video khác", 100)}, Answer: "Bạn xem tiếp không?"}
	events, rec := ask2(t, &fakeTools{}, &fakeBrain{}, "xem tiếp", last)
	if done := events[len(events)-1]; done.OpenID != half.id() || len(rec.Shown) != 1 || strings.Contains(rec.Answer, "tập 0") {
		t.Errorf("opened %q with %d cards, said %q", done.OpenID, len(rec.Shown), rec.Answer)
	}
}
