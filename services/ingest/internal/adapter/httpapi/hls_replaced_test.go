package httpapi

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/lucnguyen/local-youtube/services/ingest/internal/domain"
)

// replacedRig is a video whose first resolve names files stamped firstLMT and
// whose second names files stamped secondLMT, as googlevideo's URLs do.
func replacedRig(t *testing.T, firstLMT, secondLMT string) (*Handler, *upstream, *twoPaths) {
	t.Helper()
	h, u, r := headsRig(t)
	stamp := func(tracks *domain.MediaTracks, lmt string) {
		tracks.Videos[0].URL += "?itag=136&lmt=" + lmt
		tracks.Audio.URL += "?itag=140&lmt=" + lmt
	}
	stamp(&r.first, firstLMT)
	stamp(&r.verified, secondLMT)
	return h, u, r
}

var segmentLine = regexp.MustCompile(`(?m)^video-720\?\S+$`)

// lastSegment is the URL of a playlist's last segment. The probe's head is
// dropped, so asking for it goes upstream.
func lastSegment(t *testing.T, h *Handler) string {
	t.Helper()
	body := serve(t, h, "/hls/abc/video-720.m3u8", "").Body.String()
	lines := segmentLine.FindAllString(body, -1)
	if len(lines) == 0 {
		t.Fatalf("no segments in:\n%s", body)
	}
	h.heads.mu.Lock()
	h.heads.probes = nil
	h.heads.mu.Unlock()
	return "/hls/abc/" + lines[len(lines)-1]
}

// ZAR4DpkabIg, 2026-12-24: 38 segments answered 404 for forty minutes, every
// one from the same cached resolve, because 404 did not count as a refusal.
func TestASegmentNotFoundIsAskedAgainOnAFreshURLOfTheSameFile(t *testing.T) {
	h, u, r := replacedRig(t, "1", "1")
	segment := lastSegment(t, h)
	u.refuseWith("/v1", http.StatusNotFound)

	rec := serve(t, h, segment, "")

	if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
		t.Fatalf("status = %d with %d bytes, want the segment from the fresh URL", rec.Code, rec.Body.Len())
	}
	if _, resolved := r.counts(); resolved != 1 {
		t.Errorf("resolved again %d times, want 1", resolved)
	}
}

// A playlist's byte ranges belong to the file it was indexed from. YouTube
// writes a young upload's files again, and those ranges cut the new file in
// the wrong places.
func TestASegmentOfAReplacedFileIsGoneRatherThanCutFromTheNewOne(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusForbidden} {
		h, u, _ := replacedRig(t, "1", "2")
		old := lastSegment(t, h)
		u.refuseWith("/v1", status)

		if rec := serve(t, h, old, ""); rec.Code != http.StatusGone {
			t.Fatalf("after %d: status = %d, want 410", status, rec.Code)
		}
		// Asked again, now that the cache holds the new file.
		if rec := serve(t, h, old, ""); rec.Code != http.StatusGone {
			t.Fatalf("after %d, asked again: status = %d, want 410", status, rec.Code)
		}
		if got := u.requests("/v2"); len(got) != 0 {
			t.Fatalf("the old ranges were asked of the new file: %v", got)
		}
		// The playlist asked for again is the new file's, and plays.
		if rec := serve(t, h, lastSegment(t, h), ""); rec.Code != http.StatusOK {
			t.Fatalf("a segment of the new playlist = %d, want 200", rec.Code)
		}
	}
}

func TestASegmentOfARungThatIsGoneSaysThePlaylistIsOld(t *testing.T) {
	h, u, r := replacedRig(t, "1", "2")
	r.verified.Videos[0].Height = 1080
	old := lastSegment(t, h)
	u.refuseWith("/v1", http.StatusNotFound)

	if rec := serve(t, h, old, ""); rec.Code != http.StatusGone {
		t.Fatalf("status = %d, want 410", rec.Code)
	}
}

func TestFileVersionNamesTheFileNotTheSignature(t *testing.T) {
	a := fileVersion("https://a.example/videoplayback?itag=136&lmt=17&expire=1&sig=x")
	b := fileVersion("https://b.example/videoplayback?expire=2&sig=y&lmt=17&itag=136")
	if a == "" || a != b {
		t.Errorf("two URLs of one file are %q and %q", a, b)
	}
	if c := fileVersion("https://a.example/videoplayback?itag=136&lmt=18"); c == a {
		t.Errorf("a rewritten file kept the version %q", c)
	}
	if v := fileVersion("https://a.example/file.mp4"); v != "" || strings.Contains(v, "-") {
		t.Errorf("a URL that names no version answered %q", v)
	}
}
