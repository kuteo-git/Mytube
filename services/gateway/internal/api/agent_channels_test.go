package api

import (
	"strings"
	"testing"
)

func suggested(id string) agentCard {
	return agentCard{Source: sourceChannels, Channel: &agentChannelDTO{ID: id, Name: id, Videos: 3}}
}

// "có cái kênh hài nào hay không" was answered as small talk: the channels
// were named, and not one was on the screen to press.
func TestChannelsLookedUpAreShownWhateverTheModelPicks(t *testing.T) {
	tools := &fakeTools{channelsOut: map[string][]agentCard{"hài": {suggested("a"), suggested("b")}}}
	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("find_channels", map[string]any{"topic": "hài"})}},
		pieces: []string{`{"kind":"chat","title":"","picks":[],"open":""}` + "\nCó a và b nha."},
	}
	events, rec := ask2(t, tools, brain, "có cái kênh hài nào hay không")
	cards := eventsOf(events, "cards")
	if len(cards) != 1 || agentIDs(cards[0].Cards) != "channel:a,channel:b" || rec.Kind != "videos" || len(rec.Shown) != 2 {
		t.Fatalf("the channels are shown: %+v, kept %+v", cards, rec)
	}
}

// It picked videos beside them and named the channels: still none to press.
func TestChannelsLookedUpComeBeforeVideosPickedInstead(t *testing.T) {
	tools := &fakeTools{
		channelsOut: map[string][]agentCard{"hài": {suggested("a"), suggested("b")}},
		youtubeOut:  map[string][]agentCard{"hài": {viewed("v", "V", 10)}},
	}
	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("find_channels", map[string]any{"topic": "hài"}), call("search_youtube", map[string]any{"query": "hài"})}},
		pieces: []string{`{"kind":"videos","title":"","picks":["c3"],"open":""}` + "\nCó a, b, và V [c3]."},
	}
	events, _ := ask2(t, tools, brain, "có cái kênh hài nào hay không")
	if cards := eventsOf(events, "cards"); len(cards) != 1 || agentIDs(cards[0].Cards) != "channel:a,channel:b,v" || !strings.Contains(answerOf(events), "V ⟦3⟧") {
		t.Fatalf("cards = %+v, answer %q", cards, answerOf(events))
	}
}

func TestTheChannelsTheModelPicksAreLeftAsPicked(t *testing.T) {
	tools := &fakeTools{channelsOut: map[string][]agentCard{"hài": {suggested("a"), suggested("b")}}}
	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("find_channels", map[string]any{"topic": "hài"})}},
		pieces: []string{`{"kind":"videos","title":"","picks":["c2"],"open":""}` + "\nCó b [c2] nha."},
	}
	events, _ := ask2(t, tools, brain, "kênh hài nào hay nhất")
	if cards := eventsOf(events, "cards"); len(cards) != 1 || agentIDs(cards[0].Cards) != "channel:b" {
		t.Fatalf("cards = %+v", cards)
	}
}

// "danh sách các kênh hay coi": the channels they watch, not a topic's.
func TestWithNoTopicTheChannelsAreTheOnesTheyWatch(t *testing.T) {
	tools := &fakeTools{watchedChannelsOut: []agentCard{suggested("thvl")}}
	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("find_channels", map[string]any{"topic": ""})}},
		pieces: []string{`{"kind":"chat","title":"","picks":[],"open":""}` + "\nBạn hay xem thvl."},
	}
	events, _ := ask2(t, tools, brain, "danh sách các kênh hay coi")
	if cards := eventsOf(events, "cards"); len(cards) != 1 || agentIDs(cards[0].Cards) != "channel:thvl" {
		t.Fatalf("cards = %+v", cards)
	}
}

func TestAWatchedChannelIsNotToldAsATopics(t *testing.T) {
	line := cardLine(agentCard{Channel: &agentChannelDTO{Name: "THVL"}, note: "they watched 9 of its videos lately"})
	if strings.Contains(line, "0 videos") || !strings.Contains(line, "watched 9") {
		t.Fatalf("line = %q", line)
	}
}
