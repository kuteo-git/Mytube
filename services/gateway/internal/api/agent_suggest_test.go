package api

import (
	"strings"
	"testing"
	"time"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
)

func TestParseSuggestionsTakesTheArrayOutOfProse(t *testing.T) {
	raw := "Here you go:\n```json\n[\"Video mới của Phê Game\", \"Nhạc chill tối nay\", \"video mới của phê game\", \"\"]\n```"
	chips, err := parseSuggestions(raw)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Video mới của Phê Game", "Nhạc chill tối nay"}
	if strings.Join(chips, "|") != strings.Join(want, "|") {
		t.Fatalf("chips = %q, want %q (repeat folded away, blank dropped)", chips, want)
	}
}

func TestParseSuggestionsRefusesAnAnswerWithoutAnArray(t *testing.T) {
	if _, err := parseSuggestions("Sorry, I can't."); err == nil {
		t.Fatal("no array must be an error")
	}
}

func TestKeepChipsDropsWhatAButtonCannotHoldAndStopsAtEight(t *testing.T) {
	long := strings.Repeat("a", suggestMaxRunes+1)
	in := []string{long, "1", "2", "3", "4", "5", "6", "7", "8", "9"}
	chips := keepChips(in)
	if len(chips) != suggestCount || chips[0] != "1" {
		t.Fatalf("chips = %q", chips)
	}
}

func TestRuleSuggestionsPutTheFavouriteChannelsFirst(t *testing.T) {
	evening := time.Date(2026, 12, 19, 20, 0, 0, 0, vietnamTime)
	chips := ruleSuggestions(false, evening, []string{"Phê Game", "MAZ TV", "Third"})
	if chips[0] != "Video mới của Phê Game" || chips[1] != "Video mới của MAZ TV" {
		t.Fatalf("chips = %q", chips)
	}
	if strings.Contains(strings.Join(chips, "|"), "Third") {
		t.Fatalf("two favourites at most: %q", chips)
	}
	if chips[2] != "Phim hay tối nay" {
		t.Fatalf("the evening's chips follow: %q", chips)
	}
}

func TestDaypartIsTheHouseholdsClock(t *testing.T) {
	// 15:30 UTC is 22:30 in Vietnam.
	if got := daypart(time.Date(2026, 12, 19, 15, 30, 0, 0, time.UTC)); got != "night" {
		t.Fatalf("daypart = %s", got)
	}
	if got := daypart(time.Date(2026, 12, 19, 7, 0, 0, 0, vietnamTime)); got != "morning" {
		t.Fatalf("daypart = %s", got)
	}
}

func TestSuggestCacheForgetsAfterAnHour(t *testing.T) {
	now := time.Date(2026, 12, 19, 20, 0, 0, 0, vietnamTime)
	cache := newSuggestCache(func() time.Time { return now })
	key := suggestKey{user: "u", daypart: "evening"}
	cache.put(key, []string{"a"})
	if _, ok := cache.get(key); !ok {
		t.Fatal("fresh chips must be kept")
	}
	now = now.Add(suggestTTL + time.Minute)
	if _, ok := cache.get(key); ok {
		t.Fatal("chips older than an hour must be written again")
	}
}

func TestSuggestMessagesNameWhatWasWatched(t *testing.T) {
	history := []*catalogv1.Video{{Title: "1666 AMSTERDAM | CHÊ GAME", Channel: &catalogv1.Channel{Name: "Phê Game"}}}
	subs := []*catalogv1.Channel{{Name: "Tinh tế"}}
	in := suggestInputOf(true, time.Date(2026, 12, 19, 22, 36, 0, 0, vietnamTime), history, subs)
	system := suggestMessages(in)[0].Content
	for _, want := range []string{"1666 AMSTERDAM | CHÊ GAME — Phê Game", "Tinh tế", "English", "night"} {
		if !strings.Contains(system, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, system)
		}
	}
}

func TestTasteLeavesFilmsOut(t *testing.T) {
	vids := []*catalogv1.Video{
		{Id: "plex-12", Channel: &catalogv1.Channel{Name: "Phim ảnh"}},
		{Id: "plex-13", Channel: &catalogv1.Channel{Name: "Phim ảnh"}},
		{Id: "abc", Channel: &catalogv1.Channel{Name: "Phê Game"}},
	}
	if got := tasteOf(vids); got != "Phê Game" {
		t.Fatalf("taste = %q, want only the YouTube channel", got)
	}
}
