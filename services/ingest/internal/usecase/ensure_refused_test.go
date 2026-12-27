package usecase

import (
	"context"
	"errors"
	"testing"

	"github.com/lucnguyen/local-youtube/services/ingest/internal/domain"
)

// What yt-dlp 2026.08.19 printed for a video that still played on YouTube,
// 2026-12-27. The app showed it as "gateway answered 500".
var errNotAvailable = errors.New(`preview "https://www.youtube.com/watch?v=FYbbOr8ytPI": exit code 1: exit status 1

ERROR: [youtube] FYbbOr8ytPI: This video is not available`)

type refusingPreview struct {
	deepenDownloader
	cause error
}

func (d *refusingPreview) Preview(context.Context, string) (domain.ExternalVideo, error) {
	return domain.ExternalVideo{}, d.cause
}

func TestAVideoRefusedAsItIsWrittenInSaysWhy(t *testing.T) {
	cases := []struct {
		name   string
		check  *stubExistence
		cause  error
		reason domain.UnavailableReason
	}{
		{"still on YouTube", &stubExistence{exists: true}, errNotAvailable, domain.ReasonUnavailable},
		{"YouTube did not say whether it exists", &stubExistence{err: errors.New("timeout")}, errNotAvailable, domain.ReasonUnavailable},
		{"gone", &stubExistence{exists: false}, errNotAvailable, domain.ReasonRemoved},
		{"members only", &stubExistence{}, errors.New(membersOnlyError), domain.ReasonMembersOnly},
		{"a rate limit is no refusal of the video", &stubExistence{}, errors.New("HTTP Error 429: Too Many Requests"), ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			store := newRefusalStore()
			i := New(&refusingPreview{cause: c.cause}, nil, store, &fakeLibrary{}, 1080, nil).WithExistenceChecker(c.check)

			_, err := i.EnsureVideo(context.Background(), "https://www.youtube.com/watch?v=FYbbOr8ytPI")

			if err == nil {
				t.Fatal("a refused video was written in")
			}
			if reason, _ := domain.ReasonOf(err); reason != c.reason {
				t.Fatalf("reason = %q, want %q (%v)", reason, c.reason, err)
			}
			if _, known := i.Refusal(context.Background(), "https://www.youtube.com/watch?v=FYbbOr8ytPI"); known {
				t.Fatal("the refusal was remembered: the next opening must ask again")
			}
		})
	}
}
