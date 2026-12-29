package ytdlp

import (
	"testing"

	"github.com/lucnguyen/local-youtube/services/clips/internal/domain"
	"github.com/lucnguyen/local-youtube/services/clips/internal/usecase"
)

func TestAChannelsClipsAreOfItsGenreAndRegion(t *testing.T) {
	raw := `{"entries": [
		{"id": "77", "title": "short", "description": "whole #music text", "channel": "NASA", "duration": 40,
		 "view_count": 900, "like_count": 80, "repost_count": 7, "save_count": 6, "timestamp": 1797978234},
		{"id": "78", "title": "only a title"}]}`
	got, err := parse([]byte(raw), usecase.ChannelSource{Handle: "nasa", Region: domain.US, Genre: domain.Knowledge})
	if err != nil || len(got) != 2 {
		t.Fatalf("%v, %v", got, err)
	}
	a, b := got[0], got[1]
	if a.ID != "77" || a.Handle != "nasa" || a.ChannelName != "NASA" || a.Caption != "whole #music text" || a.Genre != domain.Knowledge ||
		a.Region != domain.US || a.DurationS != 40 || a.Plays != 900 || a.Likes != 80 || a.Shares != 7 || a.Saves != 6 || a.PublishedAt.Unix() != 1797978234 {
		t.Fatalf("%+v", a)
	}
	if b.Caption != "only a title" || b.ChannelName != "nasa" || !b.PublishedAt.IsZero() || !b.Wanted() {
		t.Fatalf("%+v", b)
	}
	if _, err := parse([]byte("<html>"), usecase.ChannelSource{}); err == nil {
		t.Fatal("a page is not a listing")
	}
}
