package remotetranscript

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lucnguyen/local-youtube/services/ingest/internal/adapter/proxycfg"
)

type oneProxy struct{}

func (oneProxy) URLFor(proxycfg.Use) string { return "http://proxy.invalid:1" }

// The helper's answers, its errors copied from the ingest log of 2026-12-05 to
// 12-08. Only YouTube answering for the video settles it; a proxy that carries
// nothing reports the library's IpBlocked too, with kind "proxy"
// (docs/transcript-server/transcript_server.py, pick_and_fetch).
func TestSettledOnlyByYouTubesOwnAnswer(t *testing.T) {
	cases := []struct {
		name, kind, err string
		want            bool
	}{
		{"disabled", "upstream", "TranscriptsDisabled: \nCould not retrieve a transcript for the video https://www.youtube.com/watch?v=s8jwYhmjGI4! This is most likely caused by:\n\nSubtitles are disabled for this video", true},
		{"unplayable", "upstream", "VideoUnplayable: \nCould not retrieve a transcript for the video https://www.youtube.com/watch?v=oOpG6Ddq_Hs! This is most likely caused by:\n\nThe video is unplayable for the following reason: This video is available to this channel's members", true},
		{"request blocked", "upstream", "RequestBlocked: \nCould not retrieve a transcript for the video https://www.youtube.com/watch?v=V01kJ8uWa5o! This is most likely caused by:\n\nYouTube is blocking your requests, despite you using proxies", true},
		{"ip blocked", "upstream", "IpBlocked: \nCould not retrieve a transcript for the video https://www.youtube.com/watch?v=Cw4wlxkSGq0! This is most likely caused by:\n\nYouTube is blocking requests from your IP", true},
		{"dead proxy", "proxy", "IpBlocked: \nCould not retrieve a transcript for the video https://www.youtube.com/watch?v=Cw4wlxkSGq0! This is most likely caused by:\n\nYouTube is blocking requests from your IP", false},
		{"proxy error", "upstream", "ProxyError: HTTPSConnectionPool(host='www.youtube.com', port=443): Max retries exceeded with url: /watch?v=C1DAnT-LXtE (Caused by ProxyError('Unable to connect to proxy'))", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]string{"error": c.err, "kind": c.kind})
			}))
			defer srv.Close()
			client := New(t.TempDir(), oneProxy{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
			client.server = srv.URL

			tracks, settled := client.Transcript(context.Background(), "v", 1080)

			if len(tracks) != 0 || settled != c.want {
				t.Errorf("tracks=%d settled=%v, want 0 and %v", len(tracks), settled, c.want)
			}
		})
	}
}
