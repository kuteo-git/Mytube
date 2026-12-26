package youtube

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// ExistenceChecker asks YouTube's oEmbed address whether a video still exists.
//
// Measured 2026-12-26, on what the player refused with the same bare words:
//
//	4anPwPCP-WQ  404  gone ("This video is unavailable")
//	1lORoW-kirs  404  gone ("Video unavailable")
//	4H857SWaTHQ  200  blocked in this country ("Video unavailable")
//	Q21pz-V3lyM  403  not known: private videos answer this too
//
// Forty videos that play answered 200, every one. So 404 is the only "no".
type ExistenceChecker struct {
	client  *http.Client
	baseURL string
}

func NewExistenceChecker(timeout time.Duration) *ExistenceChecker {
	return &ExistenceChecker{
		client:  &http.Client{Timeout: timeout},
		baseURL: "https://www.youtube.com/oembed",
	}
}

func (c *ExistenceChecker) Exists(ctx context.Context, videoID string) (bool, error) {
	query := url.Values{
		"url":    {"https://www.youtube.com/watch?v=" + videoID},
		"format": {"json"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"?"+query.Encode(), nil)
	if err != nil {
		return false, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return false, err
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	default:
		return false, fmt.Errorf("oembed %s: unexpected status %d", videoID, resp.StatusCode)
	}
}
