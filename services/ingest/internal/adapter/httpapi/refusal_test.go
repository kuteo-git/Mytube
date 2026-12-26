package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/lucnguyen/local-youtube/services/ingest/internal/domain"
)

type unresolvable struct{ hlsRemuxer }

func (*unresolvable) ResolveTracks(context.Context, string, int32) (domain.MediaTracks, error) {
	return domain.MediaTracks{}, errors.New("ERROR: [youtube] abc: This video is unavailable")
}

func (u *unresolvable) FindTracks(ctx context.Context, url string, height int32) (domain.MediaTracks, error) {
	return u.ResolveTracks(ctx, url, height)
}

type judging struct{ gone bool }

func (j judging) NoteUpstreamFailure(_ context.Context, _, _ string, cause error) error {
	if j.gone {
		return domain.AsRemoved(cause)
	}
	return cause
}

func (judging) Refusal(context.Context, string) (domain.UnavailableSource, bool) {
	return domain.UnavailableSource{}, false
}

// The words of the refusal are the same in both; what was judged decides.
func TestAPlayerIsToldTheVideoIsGoneOnlyWhenItIs(t *testing.T) {
	for _, c := range []struct {
		gone bool
		code int
		body string
	}{
		{true, http.StatusConflict, `"reason":"removed"`},
		{false, http.StatusBadGateway, "cannot resolve media"},
	} {
		h := NewHandler(&unresolvable{}, fixedSource{url: "https://youtu.be/abc"}, judging{c.gone}, 720, discardLogger())

		rec := serve(t, h, "/hls/abc/master.m3u8", "")

		if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.body) {
			t.Errorf("gone=%v: %d %q, want %d with %q", c.gone, rec.Code, rec.Body.String(), c.code, c.body)
		}
	}
}
