package api

import "testing"

func TestASilentCaptionSegmentIsStillAWebVTTFile(t *testing.T) {
	if got := string(liveCaptions(nil)); got != "WEBVTT\n\n" {
		t.Fatalf("a segment with no words was sent as %q", got)
	}
	spoken := "WEBVTT\nX-TIMESTAMP-MAP=LOCAL:00:00:00.000,MPEGTS:0\n\n00:01.000 --> 00:02.000\nhello\n"
	if got := string(liveCaptions([]byte(spoken))); got != spoken {
		t.Fatalf("a segment with words was changed to %q", got)
	}
}
