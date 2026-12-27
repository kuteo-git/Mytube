package ytdlp

import (
	"context"
	"strings"
	"testing"
	"time"

	goytdlp "github.com/lrstanley/go-ytdlp"

	"github.com/lucnguyen/local-youtube/services/ingest/internal/domain"
)

func ptr[T any](v T) *T { return &v }

// A search for a singer's name answers with the singer's channel among the
// videos — measured on the household's gateway for "son tung": id
// UClyA28-01x4z60eWQ2kiNbA, sourceUrl https://www.youtube.com/channel/…,
// duration 0. Listed as a video, opening it asked ingest to fetch a channel
// as one video.
func TestSearchResultsAreVideosOnly(t *testing.T) {
	infos := []*goytdlp.ExtractedInfo{
		{ID: "FN7ALfpGxiI", Title: ptr("NƠI NÀY CÓ ANH"), WebpageURL: ptr("https://www.youtube.com/watch?v=FN7ALfpGxiI")},
		{ID: "UClyA28-01x4z60eWQ2kiNbA", Title: ptr("Sơn Tùng M-TP Official"), WebpageURL: ptr("https://www.youtube.com/channel/UClyA28-01x4z60eWQ2kiNbA")},
		{ID: "PLx0sYbCqOb8TBPRdmBHs5Iftvv9TPboYG", Title: ptr("A playlist")},
		{ID: ""},
		{ID: "xypzmu5mMPY", Title: ptr("MUỘN RỒI MÀ SAO CÒN")},
	}

	got := searchResults(infos)

	var ids []string
	for _, v := range got {
		ids = append(ids, v.ID)
	}
	if len(ids) != 2 || ids[0] != "FN7ALfpGxiI" || ids[1] != "xypzmu5mMPY" {
		t.Fatalf("ids = %v, want the two videos", ids)
	}
}

// The app asks for a larger page each time the reader reaches the bottom: 20,
// 40, 60. Anything over 50 used to fall back to 20, so the third page came
// back shorter than the second and the list shrank under the reader.
func TestSearchLimitIsCappedNotReset(t *testing.T) {
	for _, tc := range []struct{ asked, want int32 }{{0, 20}, {-1, 20}, {20, 20}, {40, 40}, {60, 50}, {500, 50}} {
		if got := searchLimit(tc.asked); got != tc.want {
			t.Errorf("searchLimit(%d) = %d, want %d", tc.asked, got, tc.want)
		}
	}
}

// A YouTube search said nothing of when a video came out: a flat listing
// leaves the page's "6 months ago" unread unless asked, and asking costs no
// request more.
func TestSearchReadsTheListingsOwnUploadAge(t *testing.T) {
	args := strings.Join(searchCommand().BuildCommand(context.Background()).Args, " ")
	if !strings.Contains(args, "--extractor-args youtubetab:approximate_date") {
		t.Fatalf("args = %s", args)
	}
	if !strings.Contains(args, "--flat-playlist") {
		t.Fatalf("search is no longer one listing: %s", args)
	}
}

func TestAnApproximateUploadAgeIsThePublishedDate(t *testing.T) {
	got := searchResults([]*goytdlp.ExtractedInfo{{ID: "FN7ALfpGxiI", Timestamp: ptr(1766188800.0)}})
	if want := time.Date(2025, 12, 20, 0, 0, 0, 0, time.UTC); !got[0].PublishedAt.Equal(want) {
		t.Fatalf("published %v, want %v", got[0].PublishedAt, want)
	}
}

// "tin công nghệ" searched by relevance answered with videos from 2021,
// 2022 and March, sorted by date or not; YouTube's own upload-date filter
// answered with ten from the last day (measured 2026-12-20).
func TestARecentSearchAsksYouTubeForItsUploadDateFilter(t *testing.T) {
	cases := []struct {
		within domain.UploadWindow
		want   string
	}{
		{domain.AnyTime, "ytsearch20:tin công nghệ"},
		{domain.UploadedToday, "https://www.youtube.com/results?search_query=tin+c%C3%B4ng+ngh%E1%BB%87&sp=EgQIAhAB"},
		{domain.UploadedThisWeek, "https://www.youtube.com/results?search_query=tin+c%C3%B4ng+ngh%E1%BB%87&sp=EgQIAxAB"},
		{domain.UploadedThisMonth, "https://www.youtube.com/results?search_query=tin+c%C3%B4ng+ngh%E1%BB%87&sp=EgQIBBAB"},
		{domain.UploadedThisYear, "https://www.youtube.com/results?search_query=tin+c%C3%B4ng+ngh%E1%BB%87&sp=EgQIBRAB"},
	}
	for _, c := range cases {
		if got := searchTarget("tin công nghệ", 20, c.within); got != c.want {
			t.Errorf("within %d: got %s, want %s", c.within, got, c.want)
		}
	}
}

func TestAChannelIsSearchedByItsOwnSearchBox(t *testing.T) {
	want := "https://www.youtube.com/channel/UCrS7tv883mVqv07HKgVuwAA/search?query=T%C3%ACm+%26+th%E1%BA%A5y"
	if got := channelSearchTarget("UCrS7tv883mVqv07HKgVuwAA", "Tìm & thấy"); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestCommentArgsAskForTopLevelOnlyInTopOrder(t *testing.T) {
	if got := commentArgs("", 40); got != "youtube:max_comments=40,40,0;comment_sort=top" {
		t.Fatalf("commentArgs = %q", got)
	}
}

func TestCommentArgsKeepTheClientYouTubeIsAskedAs(t *testing.T) {
	if got := commentArgs("visionos", 40); !strings.HasSuffix(got, ";player_client=visionos") {
		t.Fatalf("commentArgs = %q, want the client kept", got)
	}
}
