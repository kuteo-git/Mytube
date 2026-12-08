package remotetranscript

import (
	"errors"
	"testing"
)

// The helper's errors, copied from the ingest log of 2026-12-05 to 12-08.
func TestSettlesOnlyOnYouTubesOwnAnswer(t *testing.T) {
	cases := []struct {
		err  string
		want bool
	}{
		{"TranscriptsDisabled: \nCould not retrieve a transcript for the video https://www.youtube.com/watch?v=s8jwYhmjGI4! This is most likely caused by:\n\nSubtitles are disabled for this video", true},
		{"VideoUnplayable: \nCould not retrieve a transcript for the video https://www.youtube.com/watch?v=oOpG6Ddq_Hs! This is most likely caused by:\n\nThe video is unplayable for the following reason: This video is available to this channel's members", true},
		{"RequestBlocked: \nCould not retrieve a transcript for the video https://www.youtube.com/watch?v=V01kJ8uWa5o! This is most likely caused by:\n\nYouTube is blocking your requests, despite you using proxies", true},
		{"IpBlocked: \nCould not retrieve a transcript for the video https://www.youtube.com/watch?v=Cw4wlxkSGq0! This is most likely caused by:\n\nYouTube is blocking requests from your IP", true},
		{"ProxyError: HTTPSConnectionPool(host='www.youtube.com', port=443): Max retries exceeded with url: /watch?v=C1DAnT-LXtE (Caused by ProxyError('Unable to connect to proxy'))", false},
		{"nothing answered at http://127.0.0.1:8185/transcript — is something else holding that port?", false},
		{"answered with something that is not WebVTT", false},
	}
	for _, c := range cases {
		if got := settles(errors.New(c.err)); got != c.want {
			t.Errorf("settles(%.40q) = %v, want %v", c.err, got, c.want)
		}
	}
}
