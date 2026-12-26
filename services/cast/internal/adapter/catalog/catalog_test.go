package catalog

import (
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
)

func TestAVideoIsDescribedForTheQueue(t *testing.T) {
	got := toCatalogVideo(&catalogv1.Video{
		Id: "abc", Title: "Bài", DurationSeconds: 245,
		Channel:       &catalogv1.Channel{Name: "Kênh"},
		ThumbnailPath: "https://i.ytimg.com/vi/abc/hqdefault.jpg",
		MediaState:    catalogv1.MediaState_MEDIA_STATE_READY,
		ViewCount:     66_000,
		PublishedAt:   timestamppb.New(time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)),
	})
	if got.Item.ViewCount != 66_000 || !got.Item.PublishedAt.Equal(time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("views %d, published %v: a queued song's row says what any video's row says", got.Item.ViewCount, got.Item.PublishedAt)
	}
	if !toCatalogVideo(&catalogv1.Video{}).Item.PublishedAt.IsZero() {
		t.Fatal("an unknown upload date is not made up")
	}
	if got.Item.Title != "Bài" || got.Item.Channel != "Kênh" || got.Item.DurationS != 245 ||
		got.Item.ThumbnailURL != "https://i.ytimg.com/vi/abc/hqdefault.jpg" || got.Live || got.Unavailable {
		t.Fatalf("got %+v", got)
	}
}

func TestARelativeThumbnailIsUnderMedia(t *testing.T) {
	if got := toCatalogVideo(&catalogv1.Video{ThumbnailPath: "abc/thumb.jpg"}); got.Item.ThumbnailURL != "/media/abc/thumb.jpg" {
		t.Fatalf("thumbnail = %q", got.Item.ThumbnailURL)
	}
}

func TestBroadcastsAndRefusedVideosAreMarked(t *testing.T) {
	for _, v := range []*catalogv1.Video{
		{LiveStatus: "is_live"}, {LiveStatus: "is_upcoming"}, {IsLiveNow: true},
	} {
		if !toCatalogVideo(v).Live {
			t.Errorf("%+v not marked live", v)
		}
	}
	if toCatalogVideo(&catalogv1.Video{LiveStatus: "was_live"}).Live {
		t.Error("a finished broadcast is a recording and can be cast")
	}
	if !toCatalogVideo(&catalogv1.Video{MediaState: catalogv1.MediaState_MEDIA_STATE_UNAVAILABLE}).Unavailable {
		t.Error("an unavailable video was not marked")
	}
}

// A playlist or the Saved shelf holds films beside songs; the speaker plays the songs.
func TestAFilmIsLeftOutOfASpeakersQueue(t *testing.T) {
	for _, kind := range []catalogv1.VideoKind{catalogv1.VideoKind_VIDEO_KIND_MOVIE, catalogv1.VideoKind_VIDEO_KIND_EPISODE} {
		if !toCatalogVideo(&catalogv1.Video{Id: "plex-1", Kind: kind}).Unavailable {
			t.Errorf("%v would be queued on a speaker", kind)
		}
	}
	if toCatalogVideo(&catalogv1.Video{Id: "song", Kind: catalogv1.VideoKind_VIDEO_KIND_YOUTUBE}).Unavailable {
		t.Error("a song was left out")
	}
}
