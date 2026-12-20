// Package embed asks the embedding service (services/embed_server.py) for
// vectors.
package embed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/lucnguyen/local-youtube/services/catalog/internal/domain"
)

type Client struct {
	baseURL string
	http    *http.Client
}

// New: the service loads its model on the first request, which can take a
// while, so a request may wait a minute; a query sets its own shorter
// deadline.
func New(baseURL string) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), http: &http.Client{Timeout: 2 * time.Minute}}
}

func (c *Client) Embed(ctx context.Context, texts []string, kind domain.EmbedKind) ([][]float32, error) {
	body, _ := json.Marshal(map[string]any{"texts": texts, "kind": string(kind)})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/embed", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out struct {
		Vectors [][]float32 `json:"vectors"`
		Error   string      `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("embed: %s: %w", resp.Status, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("embed: %s: %s", resp.Status, out.Error)
	}
	return out.Vectors, nil
}

func (c *Client) Model(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/health", nil)
	if err != nil {
		return "", err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct {
		Model string `json:"model"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.Model == "" {
		return "", fmt.Errorf("embed health: %s", resp.Status)
	}
	return out.Model, nil
}
