package innertube

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// serve answers every request with one fixture and records what was asked.
func serve(t *testing.T, fixture []byte) (*Client, *[]map[string]any) {
	t.Helper()
	var asked []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		asked = append(asked, body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(fixture)
	}))
	t.Cleanup(server.Close)
	client := New(server.Client())
	client.endpoint = server.URL
	return client, &asked
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// The first page of the panel beside a drama's first episode, as YouTube sent
// it on 2026-12-10 (hl=en, gl=VN), trimmed to four cards and the continuation.
func TestRelatedReadsTheWatchPagePanel(t *testing.T) {
	client, asked := serve(t, fixture(t, "next_first_page.json"))

	page, err := client.Related(t.Context(), "dV7nllqQ4Hc", "")
	if err != nil {
		t.Fatalf("Related: %v", err)
	}
	if len(page.Videos) != 4 {
		t.Fatalf("got %d videos, want 4", len(page.Videos))
	}
	v := page.Videos[0]
	if v.ID != "4mYTvm0kSZQ" || !strings.HasPrefix(v.Title, "[THUYẾT MINH] Cốc Vũ - Tập 02") {
		t.Errorf("first card = %q %q, want the second episode", v.ID, v.Title)
	}
	if v.ChannelID != "UCGL4rIvKrANb0_t0G-2hY0A" || v.ChannelName != "YOUKU Vietnam-Tải APP Ngay" {
		t.Errorf("channel = %q %q", v.ChannelID, v.ChannelName)
	}
	if v.DurationSeconds != 45*60+36 {
		t.Errorf("DurationSeconds = %d, want 2736", v.DurationSeconds)
	}
	if v.ViewCount != 34_000 {
		t.Errorf("ViewCount = %d, want 34000 from the bare \"34K\"", v.ViewCount)
	}
	if v.PublishedAt.IsZero() {
		t.Error("PublishedAt is zero; \"1mo ago\" was not read")
	}
	if v.SourceURL != "https://www.youtube.com/watch?v=4mYTvm0kSZQ" || v.ThumbnailURL == "" {
		t.Errorf("SourceURL = %q, ThumbnailURL = %q", v.SourceURL, v.ThumbnailURL)
	}
	if len(v.Topics) != 0 {
		t.Errorf("related videos must not be assigned a topic, got %v", v.Topics)
	}
	if page.NextPageToken != "PAGE2" {
		t.Errorf("NextPageToken = %q, want PAGE2", page.NextPageToken)
	}

	request := (*asked)[0]
	if request["videoId"] != "dV7nllqQ4Hc" || request["continuation"] != nil {
		t.Errorf("first page asked %v, want the video and no continuation", request)
	}
	client2 := request["context"].(map[string]any)["client"].(map[string]any)
	if client2["gl"] != "VN" || client2["hl"] != "en" {
		t.Errorf("asked as %v/%v, want hl=en gl=VN", client2["hl"], client2["gl"])
	}
}

// A later page, from a continuation, with a Mix among its cards.
func TestRelatedReadsALaterPageAndLeavesOutAMix(t *testing.T) {
	client, asked := serve(t, fixture(t, "next_continuation.json"))

	page, err := client.Related(t.Context(), "dV7nllqQ4Hc", "PAGE2")
	if err != nil {
		t.Fatalf("Related: %v", err)
	}
	var ids []string
	for _, v := range page.Videos {
		ids = append(ids, v.ID)
	}
	if strings.Join(ids, ",") != "wp6mG57WqZs,1Z4w5-4bMfo" {
		t.Errorf("videos = %v, want the two videos and not the Mix", ids)
	}
	if page.NextPageToken != "PAGE3" {
		t.Errorf("NextPageToken = %q, want PAGE3", page.NextPageToken)
	}
	if request := (*asked)[0]; request["continuation"] != "PAGE2" || request["videoId"] != nil {
		t.Errorf("later page asked %v, want the continuation and no video", request)
	}
}

// A Short and a broadcast come as ordinary video cards; what tells them apart
// is the endpoint on the tap and the badge with no length on it.
func TestRelatedLeavesOutShortsAndBroadcasts(t *testing.T) {
	var decoded map[string]any
	if err := json.Unmarshal(fixture(t, "next_first_page.json"), &decoded); err != nil {
		t.Fatal(err)
	}
	results, _ := valueAt(decoded, "contents", "twoColumnWatchNextResults",
		"secondaryResults", "secondaryResults", "results")
	items := results.([]any)

	short, _ := valueAt(items[1], "lockupViewModel", "rendererContext", "commandContext", "onTap", "innertubeCommand")
	tap := short.(map[string]any)
	tap["reelWatchEndpoint"] = tap["watchEndpoint"]
	delete(tap, "watchEndpoint")

	live, _ := valueAt(items[2], "lockupViewModel", "contentImage", "thumbnailViewModel", "overlays")
	badge, _ := valueAt(live.([]any)[0], "thumbnailBottomOverlayViewModel", "badges")
	badge.([]any)[0].(map[string]any)["thumbnailBadgeViewModel"].(map[string]any)["text"] = "LIVE"

	page := parseRelated(decoded)
	var ids []string
	for _, v := range page.Videos {
		ids = append(ids, v.ID)
	}
	if strings.Join(ids, ",") != "4mYTvm0kSZQ,PBqNGD5AXgU" {
		t.Errorf("videos = %v, want the Short and the broadcast left out", ids)
	}
}

func TestRelatedReturnsNothingRatherThanFailingOnUnexpectedShape(t *testing.T) {
	client, _ := serve(t, []byte(`{"contents":{}}`))

	page, err := client.Related(t.Context(), "seed1", "")
	if err != nil {
		t.Fatalf("a shape change must not be an error, got %v", err)
	}
	if len(page.Videos) != 0 || page.NextPageToken != "" {
		t.Fatalf("got %+v, want an empty page", page)
	}
}

func TestParseRelativeTimeReadsBothSpellings(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	cases := map[string]time.Time{
		"2 years ago":         now.AddDate(-2, 0, 0),
		"2y ago":              now.AddDate(-2, 0, 0),
		"1mo ago":             now.AddDate(0, -1, 0),
		"8 months ago":        now.AddDate(0, -8, 0),
		"2w ago":              now.AddDate(0, 0, -14),
		"6d ago":              now.AddDate(0, 0, -6),
		"19h ago":             now.Add(-19 * time.Hour),
		"5 minutes ago":       now.Add(-5 * time.Minute),
		"Streamed 3 days ago": now.AddDate(0, 0, -3),
	}
	for input, want := range cases {
		if got := parseRelativeTime(input, now); !got.Equal(want) {
			t.Errorf("parseRelativeTime(%q) = %v, want %v", input, got, want)
		}
	}
}

func TestParseDuration(t *testing.T) {
	cases := map[string]int32{
		"0:45":    45,
		"12:34":   754,
		"1:02:03": 3723,
		"":        0,
		"LIVE":    0,
	}
	for input, want := range cases {
		if got := parseDuration(input); got != want {
			t.Errorf("parseDuration(%q) = %d, want %d", input, got, want)
		}
	}
}
