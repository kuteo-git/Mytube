package rpc

import (
	"testing"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/services/catalog/internal/domain"
)

// A film that crossed the wire as a YouTube video would be ranked into Home,
// searched, checked for Shorts and offered for eviction. Every kind has to
// survive the crossing in both directions.
func TestEveryKindCrossesTheWire(t *testing.T) {
	for _, kind := range []domain.VideoKind{domain.KindYouTube, domain.KindMovie, domain.KindEpisode} {
		sent := videoToProto(domain.Video{ID: "plex-868", Kind: kind}).GetKind()
		if sent == catalogv1.VideoKind_VIDEO_KIND_UNSPECIFIED {
			t.Fatalf("%q left the catalog as UNSPECIFIED", kind)
		}
		if back := kindFromProto[sent]; back != kind {
			t.Fatalf("%q came back as %q", kind, back)
		}
	}
}

// Every upsert written before films existed sends no kind, and means YouTube.
func TestAnUnsetKindIsNotAFilm(t *testing.T) {
	if got := kindFromProto[catalogv1.VideoKind_VIDEO_KIND_UNSPECIFIED]; got.IsFilm() {
		t.Fatalf("UNSPECIFIED read as %q", got)
	}
}
