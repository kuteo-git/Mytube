package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"golang.org/x/sync/singleflight"
)

// The suggestion chips over the agent's field: what this member might ask
// now, written from what they watch. A model call takes a second or two, so
// chips are kept an hour per member, language and part of the day, and a
// member nobody has asked for yet is shown chips made by rule while the
// model's are written.
const (
	suggestTTL = time.Hour
	// How long a request waits on chips being written before it answers with
	// the rule's: the overlay is open, and chips arriving late still arrive.
	suggestWait = 2500 * time.Millisecond
	// Chips are buttons: a few words each.
	suggestCount    = 8
	suggestMaxRunes = 40
)

type suggestKey struct {
	user    string
	english bool
	daypart string
}

type suggestEntry struct {
	chips []string
	at    time.Time
}

type suggestCache struct {
	mu      sync.Mutex
	now     func() time.Time
	entries map[suggestKey]suggestEntry
	writing singleflight.Group
}

func newSuggestCache(now func() time.Time) *suggestCache {
	return &suggestCache{now: now, entries: map[suggestKey]suggestEntry{}}
}

func (c *suggestCache) get(key suggestKey) ([]string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok || c.now().Sub(entry.at) > suggestTTL {
		return nil, false
	}
	return entry.chips, true
}

// put keeps a member's chips and lets go of any past their hour: the user in
// the key is a header anyone can set, so the cache must not grow for ever.
func (c *suggestCache) put(key suggestKey, chips []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for k, e := range c.entries {
		if now.Sub(e.at) > suggestTTL {
			delete(c.entries, k)
		}
	}
	c.entries[key] = suggestEntry{chips: chips, at: now}
}

// daypart names the part of the household's day: chips for the morning are
// not the evening's, so each part has its own.
func daypart(now time.Time) string {
	switch h := now.In(vietnamTime).Hour(); {
	case h >= 5 && h < 11:
		return "morning"
	case h >= 11 && h < 14:
		return "noon"
	case h >= 14 && h < 18:
		return "afternoon"
	case h >= 18 && h < 22:
		return "evening"
	default:
		return "night"
	}
}

// suggestInput is what the model is told about the member.
type suggestInput struct {
	English bool
	Now     time.Time
	// Newest first: "title — channel".
	Watched []string
	// Channel names.
	Subscribed []string
}

const suggestPrompt = `You write the suggestion chips of a household video app's search agent: things this person might want to ask for right now, as they would type them.

Write %d requests in %s, each 2 to 5 words and under %d characters. Make them personal and concrete, using the real channel names, shows and topics below. Mix: new videos from a channel they love, more like something they watched lately, a film or show for this time of day, music for the moment, and one fresh idea a little outside their habits. No emojis, no numbering, no quotes, no question to them.

Answer with a JSON array of strings and nothing else.

Now: %s (%s).
Recently watched, newest first:
%s
Subscribed channels: %s`

func suggestMessages(in suggestInput) []chatMessage {
	watched := "(nothing yet)"
	if len(in.Watched) > 0 {
		watched = "- " + strings.Join(in.Watched, "\n- ")
	}
	subscribed := "(none)"
	if len(in.Subscribed) > 0 {
		subscribed = strings.Join(in.Subscribed, ", ")
	}
	now := in.Now.In(vietnamTime)
	return []chatMessage{
		{Role: "system", Content: fmt.Sprintf(suggestPrompt, suggestCount, agentLanguage(in.English), suggestMaxRunes,
			now.Format("Monday 15:04"), daypart(now), watched, subscribed)},
		{Role: "user", Content: "Chips, please."},
	}
}

// parseSuggestions reads the model's array, taken from between its first
// bracket and its last, and keeps chips a button can hold.
func parseSuggestions(raw string) ([]string, error) {
	start := strings.Index(raw, "[")
	end := strings.LastIndex(raw, "]")
	if start < 0 || end <= start {
		return nil, fmt.Errorf("the model answered without chips")
	}
	var chips []string
	if err := json.Unmarshal([]byte(raw[start:end+1]), &chips); err != nil {
		return nil, fmt.Errorf("unreadable chips: %w", err)
	}
	return keepChips(chips), nil
}

func keepChips(chips []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, suggestCount)
	for _, c := range chips {
		c = strings.TrimSpace(strings.Trim(c, `"“”`))
		key := foldVietnamese(c)
		if c == "" || seen[key] || utf8.RuneCountInString(c) > suggestMaxRunes {
			continue
		}
		seen[key] = true
		out = append(out, c)
		if len(out) == suggestCount {
			break
		}
	}
	return out
}

// ruleSuggestions are the chips made without a model: the member's most
// watched channels, then what suits the part of the day.
func ruleSuggestions(english bool, now time.Time, favourites []string) []string {
	var chips []string
	for i, name := range favourites {
		if i == 2 {
			break
		}
		if english {
			chips = append(chips, "New from "+name)
		} else {
			chips = append(chips, "Video mới của "+name)
		}
	}
	return keepChips(append(chips, daypartChips(english, daypart(now))...))
}

func daypartChips(english bool, part string) []string {
	if english {
		switch part {
		case "morning":
			return []string{"This morning's news", "Upbeat music to start", "Something to learn"}
		case "noon":
			return []string{"Something funny for lunch", "Short videos for a break", "Today's top music"}
		case "afternoon":
			return []string{"Gaming highlights", "Today's top music", "Something to learn"}
		case "evening":
			return []string{"A good film tonight", "Comedy for the evening", "Today's top music"}
		default:
			return []string{"Soft music to sleep", "A podcast before bed", "Rain sounds"}
		}
	}
	switch part {
	case "morning":
		return []string{"Tin tức sáng nay", "Nhạc sôi động buổi sáng", "Video học gì đó hay"}
	case "noon":
		return []string{"Video hài nghỉ trưa", "Video ngắn giải trí", "Nhạc hot hôm nay"}
	case "afternoon":
		return []string{"Highlight game hay", "Nhạc hot hôm nay", "Video học gì đó hay"}
	case "evening":
		return []string{"Phim hay tối nay", "Hài tối nay", "Nhạc hot hôm nay"}
	default:
		return []string{"Nhạc nhẹ dễ ngủ", "Podcast trước khi ngủ", "Tiếng mưa để ngủ"}
	}
}

// suggestInputOf turns a history and subscriptions into what the model reads.
func suggestInputOf(english bool, now time.Time, history []*catalogv1.Video, subs []*catalogv1.Channel) suggestInput {
	in := suggestInput{English: english, Now: now}
	for i, v := range history {
		if i == 15 {
			break
		}
		line := v.GetTitle()
		if name := v.GetChannel().GetName(); name != "" {
			line += " — " + name
		}
		in.Watched = append(in.Watched, line)
	}
	for i, c := range subs {
		if i == 20 {
			break
		}
		in.Subscribed = append(in.Subscribed, c.GetName())
	}
	return in
}

type suggestionsDTO struct {
	Chips []string `json:"chips"`
	// The model wrote them from this member's watching, rather than the rule.
	Personal bool `json:"personal"`
}

// handleAgentSuggestions answers GET /api/agent/suggestions.
func (g *Gateway) handleAgentSuggestions(w http.ResponseWriter, r *http.Request) {
	english := wantsEnglish(r)
	now := time.Now()
	key := suggestKey{user: g.userID(r), english: english, daypart: daypart(now)}
	if chips, ok := g.suggestions.get(key); ok {
		writeJSON(w, http.StatusOK, suggestionsDTO{Chips: chips, Personal: true})
		return
	}

	// Written on the gateway's own context: a member who closed the overlay
	// still finds the chips there next time.
	tools := g.agentTools(r)
	written := g.suggestions.writing.DoChan(fmt.Sprint(key), func() (any, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		in := suggestInputOf(english, now, tools.historyVideos(ctx, 40), tools.subscriptions(ctx))
		raw, err := tools.chat.complete(ctx, tools.cfg, suggestMessages(in), 300)
		if err != nil {
			return nil, err
		}
		chips, err := parseSuggestions(raw)
		if err != nil || len(chips) < 3 {
			return nil, fmt.Errorf("too few chips: %v", err)
		}
		g.suggestions.put(key, chips)
		return chips, nil
	})

	select {
	case res := <-written:
		if res.Err == nil {
			writeJSON(w, http.StatusOK, suggestionsDTO{Chips: res.Val.([]string), Personal: true})
			return
		}
		g.logger.Warn("agent suggestions", "error", res.Err)
	case <-time.After(suggestWait):
	case <-r.Context().Done():
		return
	}
	favourites := strings.Split(tools.taste(r.Context()), ", ")
	if len(favourites) == 1 && favourites[0] == "" {
		favourites = nil
	}
	writeJSON(w, http.StatusOK, suggestionsDTO{Chips: ruleSuggestions(english, now, favourites)})
}
