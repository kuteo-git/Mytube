package api

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func videoCard(source, title, channel string, seconds int32, views int64) agentCard {
	return agentCard{Source: source, Video: &externalVideoDTO{ID: title, Title: title, ChannelName: channel, DurationSeconds: seconds, ViewCount: views}}
}

func agentCardIDs(cards []agentCard) []string {
	out := make([]string, 0, len(cards))
	for _, c := range cards {
		out = append(out, c.id())
	}
	return out
}

func TestFitPlanKeepsOnlyTheArtistAsked(t *testing.T) {
	// "nhạc quan lê" read as Quang Lê: the cải lương with "Lệ Quân" in its
	// title came from the library's any-word search and must go.
	plan := agentPlan{Artist: "Quang Lê"}
	cards := []agentCard{
		videoCard(sourceLibrary, "Cải Lương | Mạnh Lệ Quân | Lệ Thủy", "Blue Ocean Music TV", 9853, 0),
		videoCard(sourceLibrary, "Cô Hàng Xóm", "Quang Lê Official", 280, 0),
		videoCard(sourceLibrary, "Yêu Một Mình - Quang Lê | Bolero", "HOA DƯƠNG TV", 268, 0),
	}
	got := agentCardIDs(fitPlan(plan, sourceLibrary, cards))
	if len(got) != 2 || got[0] != "Cô Hàng Xóm" || got[1] != "Yêu Một Mình - Quang Lê | Bolero" {
		t.Fatalf("kept %q", got)
	}
}

func TestFitPlanDropsTheChartWhenAnArtistIsNamed(t *testing.T) {
	plan := agentPlan{Artist: "Đan Trường", Chart: true}
	cards := []agentCard{videoCard(sourceChart, "SƠN TÙNG M-TP | SUPERCAR", "Sơn Tùng M-TP Official", 173, 0)}
	if got := fitPlan(plan, sourceChart, cards); len(got) != 0 {
		t.Fatalf("Sơn Tùng is not Đan Trường: %q", agentCardIDs(got))
	}
}

func TestFitPlanHoldsVideosToTheLengthAsked(t *testing.T) {
	// "nhạc quang lê 2-3 phút" opened on a live show of 1:20:56.
	plan := agentPlan{MinMinutes: 2, MaxMinutes: 3}
	cards := []agentCard{
		videoCard(sourceYouTube, "Live Show Xuân Đinh Mùi", "Quang Lê Official", 4856, 0),
		videoCard(sourceYouTube, "Cô Hàng Xóm", "Quang Lê Official", 170, 0),
		videoCard(sourceYouTube, "Unknown length", "Quang Lê Official", 0, 0),
		videoCard(sourceYouTube, "Too short", "Quang Lê Official", 60, 0),
	}
	if got := agentCardIDs(fitPlan(plan, sourceYouTube, cards)); len(got) != 1 || got[0] != "Cô Hàng Xóm" {
		t.Fatalf("kept %q", got)
	}
}

func TestFitPlanPutsTheMostViewedFirstForTheHottest(t *testing.T) {
	plan := agentPlan{Order: "popular"}
	cards := []agentCard{
		videoCard(sourceYouTube, "a", "x", 200, 10),
		videoCard(sourceYouTube, "b", "x", 200, 1000),
	}
	if got := agentCardIDs(fitPlan(plan, sourceYouTube, cards)); got[0] != "b" {
		t.Fatalf("order %q", got)
	}
}

func TestFitPlanLeavesAChannelAskedForAndFilmsAlone(t *testing.T) {
	plan := agentPlan{Artist: "Quang Lê"}
	cards := []agentCard{videoCard(sourceChannel, "Tân cổ giao duyên", "Quang Lê Official", 300, 0)}
	cards[0].Video.ChannelName = ""
	if got := fitPlan(plan, sourceChannel, cards); len(got) != 1 {
		t.Fatal("a channel's own upload is kept whatever its title")
	}
	film := []agentCard{{Source: sourceFilms, Film: &filmCardDTO{ID: "plex-1", Title: "Bí Kíp Luyện Rồng"}}}
	if got := fitPlan(agentPlan{Artist: "Quang Lê", MaxMinutes: 3}, sourceFilms, film); len(got) != 1 {
		t.Fatal("films are not held to an artist or a length")
	}
}

func TestParsePlanReadsArtistAndLength(t *testing.T) {
	plan, err := parsePlan(`{"intent":"find","reply":"ok","youtube":"Quang Lê","artist":"Quang Lê","minMinutes":2,"maxMinutes":3}`, "nhạc quan lê 2-3'")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Artist != "Quang Lê" || plan.MinMinutes != 2 || plan.MaxMinutes != 3 {
		t.Fatalf("plan = %+v", plan)
	}
}

func TestYouTubeIsAskedForMoreWhenAnswersAreFiltered(t *testing.T) {
	if youTubeAsk(agentPlan{}) != agentYouTubeAsk {
		t.Fatal("plain")
	}
	if youTubeAsk(agentPlan{MaxMinutes: 10}) != agentYouTubeAskFiltered {
		t.Fatal("filtered")
	}
}

func TestFitPlanFallsBackToTheNearestLengthWhenNoneFits(t *testing.T) {
	// Quang Lê's songs run four to seven minutes; "2-3 phút" found nothing.
	plan := agentPlan{Artist: "Quang Lê", MinMinutes: 2, MaxMinutes: 3}
	cards := []agentCard{
		videoCard(sourceYouTube, "Cô Hàng Xóm - Quang Lê", "Thuy Nga", 303, 0),
		videoCard(sourceYouTube, "Yêu Một Mình - Quang Lê", "HOA DƯƠNG TV", 268, 0),
		videoCard(sourceYouTube, "Tình Đẹp Mùa Chôm Chôm - Quang Lê", "Quang Lê Official", 448, 0),
	}
	got := agentCardIDs(fitPlan(plan, sourceYouTube, cards))
	if len(got) != 1 || got[0] != "Yêu Một Mình - Quang Lê" {
		t.Fatalf("kept %q: the 4:28 one only (5:03 is past two minutes over)", got)
	}
}

func TestFitPlanWantsTheArtistsNameWhole(t *testing.T) {
	plan := agentPlan{Artist: "Quang Lê"}
	cards := []agentCard{
		videoCard(sourceLibrary, "Trò chuyện cùng Bác sĩ Lê Quang Hào", "AKIO", 300, 0),
		videoCard(sourceLibrary, "Sầu Tím Thiệp Hồng - Quang Lê, Lệ Quyên", "Quang Lê Official", 300, 0),
	}
	if got := agentCardIDs(fitPlan(plan, sourceLibrary, cards)); len(got) != 1 || got[0] != "Sầu Tím Thiệp Hồng - Quang Lê, Lệ Quyên" {
		t.Fatalf("kept %q", got)
	}
}

func TestFitPlanLeavesKaraokeOutUnlessAsked(t *testing.T) {
	cards := []agentCard{videoCard(sourceYouTube, "[KARAOKE] CHUYỆN BA MÙA MƯA - QUANG LÊ", "HOA DƯƠNG TV", 276, 0)}
	if got := fitPlan(agentPlan{Artist: "Quang Lê", YouTube: "Quang Lê"}, sourceYouTube, cards); len(got) != 0 {
		t.Fatal("a karaoke beat is not the singer singing")
	}
	if got := fitPlan(agentPlan{YouTube: "karaoke Quang Lê"}, sourceYouTube, cards); len(got) != 1 {
		t.Fatal("asked for karaoke, karaoke is kept")
	}
}

func TestALengthIsTakenOutOfTheQueries(t *testing.T) {
	for in, want := range map[string]string{
		"Quang Lê bài hát 3-5 phút": "Quang Lê bài hát",
		"nhạc quang lê 2-3'":        "nhạc quang lê",
		"bolero dưới 10 phút":       "bolero",
		"lofi 1 tiếng":              "lofi",
		"Top 10 bài hay":            "Top 10 bài hay",
	} {
		if got := withoutLength(in); got != want {
			t.Errorf("withoutLength(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAPlaylistIsSongsUnlessALengthWasAsked(t *testing.T) {
	plan, _ := parsePlan(`{"intent":"playlist","youtube":"nhạc acoustic mưa"}`, "trời mưa nghe nhạc êm")
	if plan.MaxMinutes != playlistSongMinutes {
		t.Fatalf("maxMinutes = %d", plan.MaxMinutes)
	}
	plan, _ = parsePlan(`{"intent":"playlist","youtube":"nhạc ngủ","minMinutes":60}`, "nhạc ngủ 1 tiếng")
	if plan.MaxMinutes != 0 || plan.MinMinutes != 60 {
		t.Fatalf("a length asked for stands: %+v", plan)
	}
}

func TestCleanSongsKeepsEachOnceADozenAtMost(t *testing.T) {
	in := []string{"Mưa Hồng - Trịnh Công Sơn", " ", "mưa hồng - trịnh công sơn", "Ngày Chưa Giông Bão - Bùi Lan Hương"}
	if got := cleanSongs(in); len(got) != 2 || got[1] != "Ngày Chưa Giông Bão - Bùi Lan Hương" {
		t.Fatalf("songs = %q", got)
	}
	many := make([]string, 20)
	for i := range many {
		many[i] = string(rune('a'+i)) + " - x"
	}
	if got := cleanSongs(many); len(got) != agentSongs {
		t.Fatalf("%d songs", len(got))
	}
}

func TestAPlaylistPutsItsNamedSongsFirst(t *testing.T) {
	tools := &fakeTools{
		planFn: func(context.Context, agentAsk) (agentPlan, error) {
			return agentPlan{Intent: intentPlaylist, Reply: "ok", YouTube: "nhạc mưa"}, nil
		},
		songsOut: []string{"Mưa Hồng - Hồng Nhung"},
		youtubeOut: map[string][]agentCard{
			"nhạc mưa":              {videoCard(sourceYouTube, "Nhạc mưa buồn", "x", 240, 0)},
			"Mưa Hồng - Hồng Nhung": {videoCard(sourceYouTube, "Mưa Hồng (Trịnh Công Sơn)", "Hồng Nhung Official", 260, 0)},
		},
	}
	var last []agentCard
	runAgent(context.Background(), agentAsk{Question: "nhạc mưa"}, tools, func(e agentEvent) {
		if e.Type == "cards" {
			last = e.Cards
		}
	})
	if got := agentCardIDs(last); len(got) != 2 || got[0] != "Mưa Hồng (Trịnh Công Sơn)" {
		t.Fatalf("cards %q", got)
	}
}

func TestNamedSongsKeepTheFirstFittingAnswerOfEachInOrder(t *testing.T) {
	tools := &fakeTools{youtubeOut: map[string][]agentCard{
		"Mưa Hồng - Hồng Nhung": {
			videoCard(sourceYouTube, "Mưa Hồng | Liên khúc 2 tiếng", "x", 7200, 0),
			videoCard(sourceYouTube, "Mưa Hồng (Trịnh Công Sơn)", "Hồng Nhung Official", 260, 0),
		},
		"Nobody - Nowhere":                    {},
		"Ngày Chưa Giông Bão - Bùi Lan Hương": {videoCard(sourceYouTube, "Ngày Chưa Giông Bão", "Bùi Lan Hương", 290, 0)},
	}}
	plan := agentPlan{Intent: intentPlaylist, MaxMinutes: 10, Songs: []string{"Mưa Hồng - Hồng Nhung", "Nobody - Nowhere", "Ngày Chưa Giông Bão - Bùi Lan Hương"}}
	got := agentCardIDs(namedSongs(context.Background(), tools, plan))
	if len(got) != 2 || got[0] != "Mưa Hồng (Trịnh Công Sơn)" || got[1] != "Ngày Chưa Giông Bão" {
		t.Fatalf("songs %q", got)
	}
}

func TestNamedSongsRefuseAnAnswerThatIsAnotherSong(t *testing.T) {
	tools := &fakeTools{youtubeOut: map[string][]agentCard{
		"Chuyện tình yêu - Vũ Cát Tường": {videoCard(sourceYouTube, "MƠ (DREAMING) - VŨ CÁT TƯỜNG", "Lululola Show", 267, 0)},
	}}
	plan := agentPlan{Intent: intentPlaylist, MaxMinutes: 10, Songs: []string{"Chuyện tình yêu - Vũ Cát Tường"}}
	if got := namedSongs(context.Background(), tools, plan); len(got) != 0 {
		t.Fatalf("kept %q", agentCardIDs(got))
	}
}

func TestAPlaylistSaysItIsOneBeforeItsFirstCard(t *testing.T) {
	tools := &fakeTools{
		planFn: func(context.Context, agentAsk) (agentPlan, error) {
			return agentPlan{Intent: intentPlaylist, Reply: "ok", YouTube: "nhạc mưa", PlaylistTitle: "Mưa"}, nil
		},
		youtubeOut: map[string][]agentCard{"nhạc mưa": {videoCard(sourceYouTube, "Mưa", "x", 240, 0)}},
	}
	var events []agentEvent
	runAgent(context.Background(), agentAsk{Question: "nhạc mưa"}, tools, func(e agentEvent) { events = append(events, e) })
	if len(events) == 0 || events[0].Type != "reply" || events[0].Intent != intentPlaylist || events[0].PlaylistTitle != "Mưa" {
		t.Fatalf("first event %+v", events[0])
	}
}

func dated(c agentCard, publishedAt string) agentCard {
	c.Video.PublishedAt = publishedAt
	return c
}

func TestTheNewestAskedForComeNewestFirstFromEverySource(t *testing.T) {
	// "nhạc mới nhất của đan trường": the library's 2013 MVs came before
	// the year's videos YouTube found.
	var library []agentCard
	for i := range agentCardLimit {
		library = append(library, dated(videoCard(sourceLibrary, fmt.Sprintf("2013 MV %d", i), "Đan Trường", 280, 0), "2013-10-22T08:47:06Z"))
	}
	library = append(library, dated(videoCard(sourceLibrary, "Tình khúc", "Đan Trường", 280, 0), "2026-11-28T11:19:40Z"))
	tools := &fakeTools{
		planFn: func(context.Context, agentAsk) (agentPlan, error) {
			return agentPlan{Intent: intentFind, Reply: "ok", YouTube: "Đan Trường", Library: "Đan Trường", Order: "recent"}, nil
		},
		libraryOut: map[string][]agentCard{"Đan Trường": library},
		youtubeOut: map[string][]agentCard{"Đan Trường": {
			videoCard(sourceYouTube, "Undated", "Đan Trường", 280, 0),
			dated(videoCard(sourceYouTube, "Đừng khóc trên vai anh", "Đan Trường", 280, 0), "2026-12-17T17:43:18Z"),
		}},
	}
	var last []agentCard
	runAgent(context.Background(), agentAsk{Question: "nhạc mới nhất của đan trường"}, tools, func(e agentEvent) {
		if e.Type == "cards" {
			last = e.Cards
		}
	})
	got := agentCardIDs(last)
	if len(got) != agentCardLimit || got[0] != "Đừng khóc trên vai anh" || got[1] != "Tình khúc" {
		t.Fatalf("cards %q", got)
	}
	for _, id := range got {
		if id == "Undated" {
			t.Fatal("a video of no known date is not among the newest")
		}
	}
}

func TestANamedSongIsAnsweredOnlyByItsOwnSinger(t *testing.T) {
	// "nhạc bolero hải ngoại": the model named songs with the wrong singer,
	// and any video holding the title's words was taken: a karaoke beat by
	// someone else, a reaction video.
	tools := &fakeTools{youtubeOut: map[string][]agentCard{
		"Lá Thư Không Gửi - Như Quỳnh": {videoCard(sourceYouTube, "[BEAT] Lá Thư Không Gửi - Mạnh Quỳnh (Phối Chuẩn)", "HOANG THANHBINHSTUDIO", 150, 0)},
		"Mai Đây Tôi Về - Công Tuấn": {
			videoCard(sourceYouTube, "Mai Đây Tôi Về (Beat Chuẩn) - Công Tuấn", "Beat Bolero", 250, 0),
			videoCard(sourceYouTube, "MAI ĐÂY TÔI VỀ | Công Tuấn Bolero", "Bolero Cố Nhân", 250, 0),
		},
		"Căn Nhà Ngoại Ô - Mai Thiên Vân": {videoCard(sourceYouTube, "Căn Nhà Ngoại Ô (Anh Bằng) | Official Music Video", "Mai Thiên Vân Official", 300, 0)},
	}}
	plan := agentPlan{Intent: intentPlaylist, MaxMinutes: 10, Songs: []string{"Lá Thư Không Gửi - Như Quỳnh", "Mai Đây Tôi Về - Công Tuấn", "Căn Nhà Ngoại Ô - Mai Thiên Vân"}}
	got := agentCardIDs(namedSongs(context.Background(), tools, plan))
	if len(got) != 2 || got[0] != "MAI ĐÂY TÔI VỀ | Công Tuấn Bolero" || got[1] != "Căn Nhà Ngoại Ô (Anh Bằng) | Official Music Video" {
		t.Fatalf("songs %q", got)
	}
}

func TestALibraryWordWrittenWithItsAccentsMustBeThere(t *testing.T) {
	// "video hài hay": the library's accent-blind search answered "hài"
	// (comedy) with "Hai vụ tai nạn" (two accidents).
	plan := agentPlan{Intent: intentFind, Library: "hài hay"}
	cards := []agentCard{
		videoCard(sourceLibrary, "Hai vụ tai nạn ở Tp. Hải Phòng", "Tây Ninh TV", 60, 0),
		videoCard(sourceLibrary, "HÀI TẾT 2027 - HOÀI LINH", "Tuyệt Đỉnh Phim", 5400, 0),
		videoCard(sourceLibrary, "Tong hop video hai hay nhat", "No accents", 600, 0),
	}
	got := agentCardIDs(fitPlan(plan, sourceLibrary, cards))
	if len(got) != 2 || got[0] != "HÀI TẾT 2027 - HOÀI LINH" || got[1] != "Tong hop video hai hay nhat" {
		t.Fatalf("kept %q", got)
	}
}

func TestNoSongsAreNamedForMusicNewerThanTheModelKnows(t *testing.T) {
	// "nhạc đề cử của năm 2026" was answered with Miley Cyrus and Taylor
	// Swift hits of 2023: the model cannot know this year's songs.
	for _, tc := range []struct {
		question, order string
		named           bool
	}{
		{"nhạc đề cử của năm 2026", "relevant", false},
		{"nhạc mới nhất", "recent", false},
		{"nhạc bolero hải ngoại", "relevant", true},
		{"nhạc hay năm 2019", "relevant", true},
	} {
		tools := &fakeTools{planFn: func(context.Context, agentAsk) (agentPlan, error) {
			return agentPlan{Intent: intentPlaylist, Reply: "ok", YouTube: tc.question, Order: tc.order}, nil
		}}
		now := time.Date(2026, 12, 20, 1, 0, 0, 0, vietnamTime)
		runAgent(context.Background(), agentAsk{Question: tc.question, Now: now}, tools, func(agentEvent) {})
		if named := tools.songsCalls > 0; named != tc.named {
			t.Errorf("%q: songs named = %v", tc.question, named)
		}
	}
}

func TestALibraryCardHoldsEveryWordOfTheLibraryQuery(t *testing.T) {
	// "nhạc mới nhất 2026": the library matches any word, and every bolero
	// video with "nhạc" in it came back, newest first.
	plan := agentPlan{Intent: intentPlaylist, Library: "nhạc mới 2026"}
	cards := []agentCard{
		videoCard(sourceLibrary, "Chuyện Hoa Sim | Nghe Hay Lịm Tim", "PHỐ NHẠC VIỆT", 300, 0),
		videoCard(sourceLibrary, "Nhạc Trẻ Mới Nhất 2026", "Miu Music", 300, 0),
	}
	if got := agentCardIDs(fitPlan(plan, sourceLibrary, cards)); len(got) != 1 || got[0] != "Nhạc Trẻ Mới Nhất 2026" {
		t.Fatalf("kept %q", got)
	}
	if got := fitPlan(plan, sourceYouTube, cards); len(got) != 2 {
		t.Fatal("YouTube's own search is trusted as it is")
	}
}

func TestTheSameTitleIsShownOnce(t *testing.T) {
	// "video hài hay": four uploads of one compilation, under one title,
	// filled four of the first five cards.
	same := func(id, title string) agentCard {
		return agentCard{Source: sourceYouTube, Video: &externalVideoDTO{ID: id, Title: title, ChannelName: "Hà Hà Hí", DurationSeconds: 600}}
	}
	tools := &fakeTools{
		planFn: func(context.Context, agentAsk) (agentPlan, error) {
			return agentPlan{Intent: intentFind, Reply: "ok", YouTube: "video hài"}, nil
		},
		youtubeOut: map[string][]agentCard{"video hài": {
			same("a", "Hà Hà Hí I TỔNG HỢP VIDEO HÀI HƯỚC NHẤT"),
			same("b", "Hà Hà Hí I TỔNG HỢP VIDEO HÀI HƯỚC NHẤT"),
			same("c", "hà hà hí i tổng hợp video hài hước nhất"),
			same("d", "Cười Mỏi Miệng"),
		}},
	}
	var last []agentCard
	runAgent(context.Background(), agentAsk{Question: "video hài hay"}, tools, func(e agentEvent) {
		if e.Type == "cards" {
			last = e.Cards
		}
	})
	if got := agentCardIDs(last); len(got) != 2 || got[0] != "a" || got[1] != "d" {
		t.Fatalf("cards %q", got)
	}
}

func TestASingersSongsAreAlsoSearchedByTheirNameAlone(t *testing.T) {
	// "quang lê" planned as "Quang Lê nhạc hay nhất": YouTube answered with
	// two-hour compilations, the ten-minute cap left two songs.
	tools := &fakeTools{
		planFn: func(context.Context, agentAsk) (agentPlan, error) {
			return agentPlan{Intent: intentFind, Reply: "ok", YouTube: "Quang Lê nhạc hay nhất", Artist: "Quang Lê", MaxMinutes: 10}, nil
		},
		youtubeOut: map[string][]agentCard{
			"Quang Lê nhạc hay nhất": {
				videoCard(sourceYouTube, "Quang Lê - Top 20 Bài Hát Hay Nhất", "Quang Lê Official", 5940, 0),
				videoCard(sourceYouTube, "PBN 72 | Quang Lê - Cô Hàng Xóm", "Thuy Nga", 303, 0),
			},
			"Quang Lê": {
				videoCard(sourceYouTube, "PBN 72 | Quang Lê - Cô Hàng Xóm", "Thuy Nga", 303, 0),
				videoCard(sourceYouTube, "Sầu Tím Thiệp Hồng - Quang Lê & Lệ Quyên", "Quang Lê Official", 291, 0),
			},
		},
	}
	var last []agentCard
	runAgent(context.Background(), agentAsk{Question: "quang lê"}, tools, func(e agentEvent) {
		if e.Type == "cards" {
			last = e.Cards
		}
	})
	if got := agentCardIDs(last); len(got) != 2 || got[0] != "PBN 72 | Quang Lê - Cô Hàng Xóm" || got[1] != "Sầu Tím Thiệp Hồng - Quang Lê & Lệ Quyên" {
		t.Fatalf("cards %q", got)
	}
}

func TestAChartSongIsNotNewBecauseThisWeeksChartHoldsIt(t *testing.T) {
	// A chart is a playlist written again every week, and a playlist row's
	// date is the day it was added: "nhạc mới nhất 2026" put every chart
	// song first, each "two weeks old".
	cards := chartCards([]externalVideoDTO{{ID: "a", Title: "Chuyện Hoa Sim", PublishedAt: "2026-12-05T00:00:00Z"}})
	if len(cards) != 1 || cards[0].Source != sourceChart || cards[0].Video.PublishedAt != "" {
		t.Fatalf("cards %+v", cards[0].Video)
	}
}

func TestSongsAnsweredAsObjectsAreReadToo(t *testing.T) {
	// "nhạc trịnh" was answered [{"title":..,"artist":..}] and read as no songs.
	got, err := parseSongs("```json\n[{\"title\":\"Diễm Xưa\",\"artist\":\"Khánh Ly\"},{\"title\":\"Biển Nhớ\",\"artist\":\"Khánh Ly\"}]\n```")
	if err != nil || len(got) != 2 || got[0] != "Diễm Xưa - Khánh Ly" {
		t.Fatalf("songs %q, %v", got, err)
	}
	if got, err := parseSongs(`["Lòng Mẹ - Thanh Tuyền"]`); err != nil || len(got) != 1 {
		t.Fatalf("strings %q, %v", got, err)
	}
	if got, err := parseSongs(`[]`); err != nil || len(got) != 0 {
		t.Fatalf("none %q, %v", got, err)
	}
}

func TestTheNewestMusicIsAnsweredFromTheChartToo(t *testing.T) {
	// "nhạc mới nhất 2026": YouTube answered with hour-long compilations,
	// the song length left one card, and the chart was not asked for.
	for _, tc := range []struct {
		name, artist string
		chart        bool
	}{
		{"no artist", "", true},
		{"an artist's newest", "Đan Trường", false},
	} {
		tools := &fakeTools{planFn: func(context.Context, agentAsk) (agentPlan, error) {
			return agentPlan{Intent: intentFind, Reply: "ok", YouTube: "nhạc mới nhất 2026", Artist: tc.artist, Order: "recent", MaxMinutes: 10}, nil
		}}
		var last []agentCard
		now := time.Date(2026, 12, 20, 1, 0, 0, 0, vietnamTime)
		runAgent(context.Background(), agentAsk{Question: "nhạc mới nhất 2026", Now: now}, tools, func(e agentEvent) {
			if e.Type == "cards" {
				last = e.Cards
			}
		})
		charted := false
		for _, c := range last {
			charted = charted || c.Source == sourceChart
		}
		if charted != tc.chart {
			t.Errorf("%s: chart = %v", tc.name, charted)
		}
	}
}

func TestAPlaylistOfMixesIsBetterThanNoPlaylist(t *testing.T) {
	// "nhạc buồn để ngủ": YouTube answered with hour-long mixes only, the
	// playlist's own ten minutes left nothing, and the answer was empty.
	plan, _ := parsePlan(`{"intent":"playlist","youtube":"nhạc buồn để ngủ"}`, "nhạc buồn để ngủ")
	mixes := []agentCard{
		videoCard(sourceYouTube, "NGHE LÀ NGỦ SAY", "Gió Xuân Chill", 9420, 0),
		videoCard(sourceYouTube, "Playlist mình thích ngủ", "âm nhạc chữa lành", 2160, 0),
	}
	if got := agentCardIDs(fitPlan(plan, sourceYouTube, mixes)); len(got) != 2 {
		t.Fatalf("kept %q", got)
	}
	// A length that was asked for is kept to.
	asked, _ := parsePlan(`{"intent":"playlist","youtube":"nhạc ngủ","maxMinutes":10}`, "nhạc ngủ dưới 10 phút")
	if got := fitPlan(asked, sourceYouTube, mixes); len(got) != 0 {
		t.Fatalf("asked: kept %d", len(got))
	}
}

func TestANamedSongIsNeverAnsweredByAMix(t *testing.T) {
	plan, _ := parsePlan(`{"intent":"playlist","youtube":"nhạc trịnh"}`, "nhạc trịnh")
	plan.Songs = []string{"Diễm Xưa - Khánh Ly"}
	tools := &fakeTools{youtubeOut: map[string][]agentCard{"Diễm Xưa - Khánh Ly": {
		videoCard(sourceYouTube, "LK Diễm Xưa, Hạ Trắng - Khánh Ly", "Khánh Ly", 5400, 0),
	}}}
	if got := namedSongs(context.Background(), tools, plan); len(got) != 0 {
		t.Fatalf("songs %q", agentCardIDs(got))
	}
}

func TestAPastYearIsNotAnsweredFromThisWeeksChart(t *testing.T) {
	// "nhạc bình chọn 2024": the model asked for the chart, and the
	// answer was this week's songs of 2026.
	tools := &fakeTools{planFn: func(context.Context, agentAsk) (agentPlan, error) {
		return agentPlan{Intent: intentPlaylist, Reply: "ok", YouTube: "nhạc hot nhất 2024", Chart: true, MaxMinutes: 10}, nil
	}}
	var last []agentCard
	now := time.Date(2026, 12, 20, 6, 0, 0, 0, vietnamTime)
	runAgent(context.Background(), agentAsk{Question: "nhạc bình chọn 2024", Now: now}, tools, func(e agentEvent) {
		if e.Type == "cards" {
			last = e.Cards
		}
	})
	for _, c := range last {
		if c.Source == sourceChart {
			t.Fatalf("this week's chart answered 2024: %q", agentCardIDs(last))
		}
	}
}

func TestACardNamingAnotherYearIsLeftOut(t *testing.T) {
	// "nhạc bình chọn 2024" was answered with "Hay Nhất 2025" and "BXH 2026".
	plan := agentPlan{YouTube: "nhạc hot nhất 2024", year: 2024}
	cards := []agentCard{
		videoCard(sourceYouTube, "Nhạc Trẻ Hay Nhất 2025", "a", 200, 0),
		videoCard(sourceYouTube, "Lê Bảo Bình TOP Hits 2024", "b", 200, 0),
		videoCard(sourceYouTube, "BXH Nhạc Trẻ Ballad 2026", "c", 200, 0),
		videoCard(sourceYouTube, "Lạc Trôi", "d", 200, 0),
	}
	got := fitPlan(plan, sourceYouTube, cards)
	if len(got) != 2 || got[0].Video.Title != "Lê Bảo Bình TOP Hits 2024" || got[1].Video.Title != "Lạc Trôi" {
		t.Fatalf("kept %q", agentCardIDs(got))
	}
}

func TestALengthTheModelGuessedGivesWayToMixes(t *testing.T) {
	// "bolero hay nhất mọi thời đại": the model set ten minutes on its own,
	// YouTube answered with compilations of an hour or more, and the answer
	// was "Nothing came up".
	plan, _ := parsePlan(`{"intent":"find","youtube":"bolero hay nhất mọi thời đại","maxMinutes":10}`, "bolero hay nhất mọi thời đại")
	mixes := []agentCard{
		videoCard(sourceYouTube, "Mưa Đêm Tỉnh Nhỏ - LK Nhạc Vàng Hải Ngoại", "Kho Nhạc", 4881, 29606827),
		videoCard(sourceYouTube, "Bolero CẢ XÓM KHEN HAY", "Mê Nhạc", 9996, 20956558),
	}
	if got := agentCardIDs(fitPlan(plan, sourceYouTube, mixes)); len(got) != 2 {
		t.Fatalf("guessed: kept %q", got)
	}
	asked, _ := parsePlan(`{"intent":"find","youtube":"bolero","maxMinutes":10}`, "bolero dưới 10 phút")
	if got := fitPlan(asked, sourceYouTube, mixes); len(got) != 0 {
		t.Fatalf("asked: kept %q", agentCardIDs(got))
	}
}

func TestASongIsAnsweredByItsMostWatchedUpload(t *testing.T) {
	// "nhạc sến": the first answer to "Biển Nhớ - Phương Dung" was a
	// 122-view upload, and "Hướng Dương - Ngọc Sơn", a song the model made
	// up, was answered by a kindergarten song from a place called Ngọc Sơn.
	tools := &fakeTools{youtubeOut: map[string][]agentCard{
		"Biển Nhớ - Phương Dung": {
			videoCard(sourceYouTube, "ca khúc biển nỗi nhớ và em , phương dung thể hiện", "x", 240, 122),
			videoCard(sourceYouTube, "Biển Nhớ - Phương Dung | Nhạc Vàng Xưa", "Phương Dung", 250, 2_100_000),
		},
		"Hướng Dương - Ngọc Sơn": {
			videoCard(sourceYouTube, "Bài hát mầm non Hướng Dương, Ngọc Sơn, Kiến An, Hải Phòng", "Văn Nguyễn", 126, 59),
		},
	}}
	plan := agentPlan{Intent: intentPlaylist, MaxMinutes: 10, Songs: []string{"Biển Nhớ - Phương Dung", "Hướng Dương - Ngọc Sơn"}}
	got := agentCardIDs(namedSongs(context.Background(), tools, plan))
	if len(got) != 1 || got[0] != "Biển Nhớ - Phương Dung | Nhạc Vàng Xưa" {
		t.Fatalf("songs %q", got)
	}
}

// answeredWith runs a song-length plan whose YouTube search answers with
// cards, and returns every list of cards sent, the last being the answer.
func answeredWith(library, youtube []agentCard) [][]agentCard {
	tools := &fakeTools{
		planFn: func(context.Context, agentAsk) (agentPlan, error) {
			return agentPlan{Intent: intentPlaylist, Reply: "ok", YouTube: "nhạc trữ tình bolero", Library: "bolero", MaxMinutes: 10, lengthOfASong: true}, nil
		},
		libraryOut: map[string][]agentCard{"bolero": library},
		youtubeOut: map[string][]agentCard{"nhạc trữ tình bolero": youtube},
	}
	var sent [][]agentCard
	runAgent(context.Background(), agentAsk{Question: "tạo playlist nhạc trữ tình bolero", Now: time.Now()}, tools, func(e agentEvent) {
		if e.Type == "cards" {
			sent = append(sent, e.Cards)
		}
	})
	return sent
}

func TestMixesAreLeftOutOfAnAnswerWithSongsEnough(t *testing.T) {
	// "tạo playlist nhạc trữ tình bolero" had its songs, and YouTube's
	// compilations were still added because YouTube alone had few songs;
	// "bài nào hay nhất" then answered with a three-hour compilation.
	library := []agentCard{
		videoCard(sourceLibrary, "Yêu Một Mình - Quang Lê | Bolero", "Hoa Dương TV", 268, 862000),
		videoCard(sourceLibrary, "Quang Lê & Lệ Quyên - 15 Ca Khúc Song Ca Bolero", "x", 4320, 301716),
		videoCard(sourceLibrary, "Tình Xa Ngàn Lối - Bolero", "Ánh Như", 260, 1250061),
	}
	youtube := []agentCard{
		videoCard(sourceYouTube, "Liên Khúc Bolero 3 tiếng", "x", 10740, 3765933),
		videoCard(sourceYouTube, "Đoạn Tuyệt - Thanh Thủy", "y", 360, 23822),
		videoCard(sourceYouTube, "Sầu Tím Thiệp Hồng - Phi Nhung", "z", 300, 50000),
		videoCard(sourceYouTube, "Đêm Nhớ Mẹ - Phi Nhung", "z", 280, 90000),
	}
	sent := answeredWith(library, youtube)
	for _, cards := range sent {
		for _, c := range cards {
			if c.Video.DurationSeconds > 600 {
				t.Fatalf("a compilation was shown: %q", agentCardIDs(cards))
			}
		}
	}
	if got := sent[len(sent)-1]; len(got) != 5 {
		t.Fatalf("answer %q", agentCardIDs(got))
	}
}

func TestMixesFillAnAnswerOfFewSongsAfterTheSongs(t *testing.T) {
	youtube := []agentCard{
		videoCard(sourceYouTube, "Liên Khúc Bolero 3 tiếng", "x", 10740, 3765933),
		videoCard(sourceYouTube, "Đoạn Tuyệt - Thanh Thủy", "y", 360, 23822),
	}
	sent := answeredWith(nil, youtube)
	got := agentCardIDs(sent[len(sent)-1])
	if len(got) != 2 || got[0] != "Đoạn Tuyệt - Thanh Thủy" {
		t.Fatalf("answer %q", got)
	}
}

func TestASongNamedWithTheWrongSingerIsSungByAnotherWellKnownOne(t *testing.T) {
	// "bolero hay nhất mọi thời đại": the model paired eleven of twelve
	// songs with singers who never sang them, none was kept, and the
	// playlist was eighteen compilations.
	tools := &fakeTools{youtubeOut: map[string][]agentCard{
		"Mưa Sài Gòn - Khánh Ly": {
			videoCard(sourceYouTube, "Mưa Sài Gòn Mưa Hà Nội - Hoài Lâm", "Hoài Lâm", 280, 2_000_000),
		},
		"Đêm Nhớ Mẹ - Phương Dung": {
			videoCard(sourceYouTube, "Đêm Nhớ Mẹ - Bé Na hát", "Na Kids", 260, 5_000),
		},
	}}
	plan := agentPlan{Intent: intentPlaylist, MaxMinutes: 10, Songs: []string{"Mưa Sài Gòn - Khánh Ly", "Đêm Nhớ Mẹ - Phương Dung"}}
	got := agentCardIDs(namedSongs(context.Background(), tools, plan))
	if len(got) != 1 || got[0] != "Mưa Sài Gòn Mưa Hà Nội - Hoài Lâm" {
		t.Fatalf("songs %q", got)
	}
}

func TestTheChartIsTheMarketAskedFor(t *testing.T) {
	// "ý là ca sĩ ở Us hot nổi tiếng 2026": the model asked for the chart
	// and US pop, and the answer was Vietnam's chart: Sơn Tùng, J97.
	cases := []struct {
		question, raw string
		want          chartRegion
	}{
		{"ý là ca sĩ ở Us hot nổi tiếng 2026", `{"intent":"find","youtube":"US pop hits 2026","chart":true,"market":"us"}`, regionUS},
		{"ca sĩ nước ngoài á", `{"intent":"find","youtube":"ca sĩ nước ngoài nhạc hay nhất 2026"}`, regionGlobal},
		{"nhạc US-UK hot", `{"intent":"find","youtube":"nhạc US-UK hot","chart":true}`, regionUS},
		{"nhạc hot nhất bây giờ", `{"intent":"find","youtube":"nhạc hot","chart":true}`, regionVietnam},
	}
	for _, c := range cases {
		plan, err := parsePlan(c.raw, c.question)
		if err != nil {
			t.Fatal(err)
		}
		tools := &fakeTools{planFn: func(context.Context, agentAsk) (agentPlan, error) { return plan, nil }}
		runAgent(context.Background(), agentAsk{Question: c.question, Now: time.Date(2026, 12, 20, 11, 0, 0, 0, vietnamTime)}, tools, func(agentEvent) {})
		if tools.chartRegion != c.want {
			t.Errorf("%q: chart of %q, want %q", c.question, tools.chartRegion, c.want)
		}
	}
}
