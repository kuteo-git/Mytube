// Package innertube reads YouTube's internal watch-next API.
//
// This exists because nothing else offers related videos: yt-dlp does not
// expose them and the .NET YoutubeExplode has no such call. Every library that
// does offer them reads the same endpoint this does.
//
// It is an undocumented API with no compatibility contract, so every function
// here is written to degrade to "no results" rather than to an error. A caller
// must be able to treat a total failure as an empty list — the feed has other
// ways to refill, and losing variety is a far better outcome than a broken page.
package innertube

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/lucnguyen/local-youtube/services/ingest/internal/domain"
)

const defaultEndpoint = "https://www.youtube.com/youtubei/v1/next"

// The web client identity YouTube's own page sends. Version drift here is the
// most likely cause of a sudden empty result, and is the first thing to check.
const (
	clientName    = "WEB"
	clientVersion = "2.20240101.00.00"
)

type Client struct {
	http *http.Client
	// Endpoints are fields rather than constants so tests can point them at a
	// local server.
	endpoint   string
	browseURL  string
	resolveURL string
}

func New(httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{
		http:       httpClient,
		endpoint:   defaultEndpoint,
		browseURL:  browseEndpoint,
		resolveURL: resolveEndpoint,
	}
}

// nextRequest asks for the first page by video, or a later page by the token
// the page before it ended with. YouTube takes one or the other.
type nextRequest struct {
	VideoID      string      `json:"videoId,omitempty"`
	Continuation string      `json:"continuation,omitempty"`
	Context      nextContext `json:"context"`
}

type nextContext struct {
	Client nextClient `json:"client"`
}

type nextClient struct {
	ClientName    string `json:"clientName"`
	ClientVersion string `json:"clientVersion"`
	Hl            string `json:"hl"`
	Gl            string `json:"gl"`
}

// The panel as the household's own browser would see it, signed out.
//
// The region is Vietnam's because that is where the household is: the same
// video's neighbours differ by country, and a Vietnamese drama's next episode
// is what a viewer in Vietnam is shown. The language stays English because
// parseLockup reads the metadata row's words ("views", "ago"), and those come
// in the interface language; titles are the uploader's whatever it is.
const (
	relatedLanguage = "en"
	relatedRegion   = "VN"
)

// Related returns one page of the videos YouTube would show beside the given
// one, in YouTube's order.
//
// Anonymous requests get a thinner list than a signed-in browser would, because
// this panel is heavily personalised. That is accepted: the alternative is
// handing a household member's session to every page view.
//
// Only what plays as one video is kept: a Mix or a playlist opens a list, a
// Short is a different player, and a broadcast (no length on its badge) would
// leave autoplay waiting on something that never ends.
func (c *Client) Related(ctx context.Context, videoID, pageToken string) (domain.RelatedPage, error) {
	request := nextRequest{Context: nextContext{Client: nextClient{
		ClientName:    clientName,
		ClientVersion: clientVersion,
		Hl:            relatedLanguage,
		Gl:            relatedRegion,
	}}}
	if pageToken == "" {
		request.VideoID = videoID
	} else {
		request.Continuation = pageToken
	}
	body, err := json.Marshal(request)
	if err != nil {
		return domain.RelatedPage{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return domain.RelatedPage{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Youtube-Client-Name", "1")
	req.Header.Set("X-Youtube-Client-Version", clientVersion)

	resp, err := c.http.Do(req)
	if err != nil {
		return domain.RelatedPage{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return domain.RelatedPage{}, fmt.Errorf("innertube next: status %d", resp.StatusCode)
	}

	var decoded map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		// A shape change is not an error the caller can act on, and treating it
		// as one would take the feed down with it.
		return domain.RelatedPage{}, nil
	}
	return parseRelated(decoded), nil
}

// parseRelated reads the panel's items wherever this page keeps them: the
// first page under the watch page's secondary results, a later page as the
// items a continuation appends.
func parseRelated(decoded map[string]any) domain.RelatedPage {
	var items []any
	if first, ok := valueAt(decoded, "contents", "twoColumnWatchNextResults",
		"secondaryResults", "secondaryResults", "results"); ok {
		items, _ = first.([]any)
	}
	if endpoints, ok := decoded["onResponseReceivedEndpoints"].([]any); ok {
		for _, endpoint := range endpoints {
			if appended, ok := valueAt(endpoint, "appendContinuationItemsAction", "continuationItems"); ok {
				list, _ := appended.([]any)
				items = append(items, list...)
			}
		}
	}

	var page domain.RelatedPage
	for _, item := range items {
		if token, ok := stringAt(item, "continuationItemRenderer",
			"continuationEndpoint", "continuationCommand", "token"); ok {
			page.NextPageToken = token
			continue
		}
		lockup, ok := valueAt(item, "lockupViewModel")
		if !ok {
			continue
		}
		fields, _ := lockup.(map[string]any)
		video, ok := parseLockup(fields)
		if !ok || !opensInWatchPage(fields) || video.DurationSeconds == 0 {
			continue
		}
		// Deliberately no Topics. Topics say "the curator chose this source";
		// a related video was chosen by YouTube.
		page.Videos = append(page.Videos, video)
	}
	return page
}

// opensInWatchPage says the card opens the ordinary player. A Short opens the
// Shorts player instead, and says so with a different endpoint on its tap.
func opensInWatchPage(lockup map[string]any) bool {
	_, ok := valueAt(lockup, "rendererContext", "commandContext", "onTap", "innertubeCommand", "watchEndpoint")
	return ok
}

// parseDuration reads "12:34" and "1:02:03". Live streams have no length and
// give an empty or non-numeric string, which becomes zero.
func parseDuration(text string) int32 {
	parts := strings.Split(strings.TrimSpace(text), ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0
	}
	total := 0
	for _, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil {
			return 0
		}
		total = total*60 + n
	}
	return int32(total)
}
