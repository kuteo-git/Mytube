package usecase

import (
	"context"
	"errors"
	"testing"

	"github.com/lucnguyen/local-youtube/services/ingest/internal/domain"
)

const (
	goneID  = "4anPwPCP-WQ"
	goneURL = "https://www.youtube.com/watch?v=" + goneID
)

// What yt-dlp printed for the video opened on the television, 2026-12-26.
var errBareRefusal = errors.New(`resolve tracks "` + goneURL + `": exit code 1: exit status 1

ERROR: [youtube] 4anPwPCP-WQ: This video is unavailable`)

type stubExistence struct {
	exists bool
	err    error
	asked  []string
}

func (s *stubExistence) Exists(_ context.Context, videoID string) (bool, error) {
	s.asked = append(s.asked, videoID)
	return s.exists, s.err
}

func TestAnUnexplainedRefusalIsFinalOnlyWhenTheVideoIsGone(t *testing.T) {
	cases := []struct {
		name   string
		check  *stubExistence
		cause  error
		reason domain.UnavailableReason
		asked  int
	}{
		{"gone", &stubExistence{exists: false}, errBareRefusal, domain.ReasonRemoved, 1},
		{"blocked in this country", &stubExistence{exists: true}, errBareRefusal, "", 1},
		{"no answer", &stubExistence{err: errors.New("unexpected status 403")}, errBareRefusal, "", 1},
		{"a rate limit is not asked about", &stubExistence{}, errors.New("HTTP Error 429: Too Many Requests"), "", 0},
		{"a stated reason is not asked about", &stubExistence{}, errors.New(membersOnlyError), domain.ReasonMembersOnly, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			store, library := newRefusalStore(), &fakeLibrary{}
			i := New(&fakeDownloader{}, nil, store, library, 1080, nil).WithExistenceChecker(c.check)

			reason, final := domain.ReasonOf(i.NoteUpstreamFailure(context.Background(), goneURL, goneID, c.cause))

			if reason != c.reason || final != (c.reason != "") {
				t.Fatalf("judged %q (final %v), want %q", reason, final, c.reason)
			}
			if len(c.check.asked) != c.asked {
				t.Fatalf("asked YouTube %d times, want %d", len(c.check.asked), c.asked)
			}
			_, known := i.Refusal(context.Background(), goneURL)
			if known != final {
				t.Fatalf("remembered = %v, want %v", known, final)
			}
			if hidden := len(library.states) == 1 && library.states[0] == "UNAVAILABLE"; hidden != final {
				t.Fatalf("catalogue states = %v, want hidden %v", library.states, final)
			}
		})
	}
}
