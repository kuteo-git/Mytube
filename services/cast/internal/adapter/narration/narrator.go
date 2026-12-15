// Package narration asks the gateway for a song's narrated sound: the song
// with its narration mixed in as it is fetched, sought like the sound as it
// is.
package narration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/lucnguyen/local-youtube/services/cast/internal/domain"
)

type Narrator struct {
	gateway string
	client  *http.Client
}

// New takes the gateway's address; the one the speakers use will do, it is
// the same server.
func New(gateway string, client *http.Client) *Narrator {
	return &Narrator{gateway: strings.TrimRight(gateway, "/"), client: client}
}

// Prepare is POST /api/videos/{id}/audio/narrated, which starts the
// narration pass in voice when none runs and answers at once whether the
// stream can be offered.
func (n *Narrator) Prepare(ctx context.Context, videoID, voice string, fromS int) (domain.Narrated, error) {
	q := url.Values{"from": {strconv.Itoa(max(fromS, 0))}}
	if voice != "" {
		q.Set("voice", voice)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		n.gateway+"/api/videos/"+url.PathEscape(videoID)+"/audio/narrated?"+q.Encode(), nil)
	if err != nil {
		return domain.NarratedPreparing, err
	}
	resp, err := n.client.Do(req)
	if err != nil {
		return domain.NarratedPreparing, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusUnprocessableEntity {
		// A broadcast: never narrated on a speaker, it is never cast at all.
		return domain.NarratedNone, nil
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return domain.NarratedPreparing, fmt.Errorf("gateway answered %d for narrated sound of %s", resp.StatusCode, videoID)
	}
	var body struct {
		Stream string `json:"stream"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return domain.NarratedPreparing, err
	}
	return narrated(body.Stream), nil
}

// SpokenLanguage is GET /api/videos/{id}/spoken-language: the language
// spoken in the song, or empty when the gateway does not know.
func (n *Narrator) SpokenLanguage(ctx context.Context, videoID string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		n.gateway+"/api/videos/"+url.PathEscape(videoID)+"/spoken-language", nil)
	if err != nil {
		return "", err
	}
	resp, err := n.client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= http.StatusBadRequest {
		return "", fmt.Errorf("gateway answered %d for the language of %s", resp.StatusCode, videoID)
	}
	var body struct {
		Language string `json:"language"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", err
	}
	return body.Language, nil
}

func narrated(word string) domain.Narrated {
	switch word {
	case "ready":
		return domain.NarratedReady
	case "none", "failed":
		return domain.NarratedNone
	default:
		return domain.NarratedPreparing
	}
}
