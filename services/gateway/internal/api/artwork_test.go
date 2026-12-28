package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	ingestv1 "github.com/lucnguyen/local-youtube/gen/go/ingest/v1"
	"github.com/lucnguyen/local-youtube/gen/go/ingest/v1/ingestv1connect"
)

const (
	artVideo   = "g_jDj4fZoJ0"
	artChannel = "UCD09NCZlzMj4yGvGkLbuBpw"
	jpegBytes  = "\xff\xd8\xff\xe0 a picture"
)

type artIngest struct {
	ingestv1connect.IngestServiceClient
	listed   atomic.Int32
	resolved atomic.Int32
	err      error
}

func (i *artIngest) ListChannelUploads(
	_ context.Context, req *connect.Request[ingestv1.ListChannelUploadsRequest],
) (*connect.Response[ingestv1.ListChannelUploadsResponse], error) {
	i.listed.Add(1)
	if i.err != nil {
		return nil, i.err
	}
	return connect.NewResponse(&ingestv1.ListChannelUploadsResponse{
		AvatarUrl: "https://yt3.example/avatar/" + req.Msg.GetChannel(),
	}), nil
}

func (i *artIngest) ResolveChannel(
	_ context.Context, req *connect.Request[ingestv1.ResolveChannelRequest],
) (*connect.Response[ingestv1.ResolveChannelResponse], error) {
	i.resolved.Add(1)
	return connect.NewResponse(&ingestv1.ResolveChannelResponse{
		BannerUrl: "https://yt3.example/banner/" + req.Msg.GetChannel(),
	}), nil
}

// upstream answers the URLs it is given and 404s the rest, as YouTube does.
type upstream struct {
	mu    sync.Mutex
	asked []string
	serve map[string]string
	delay time.Duration
}

func (u *upstream) RoundTrip(r *http.Request) (*http.Response, error) {
	u.mu.Lock()
	u.asked = append(u.asked, r.URL.String())
	body, ok := u.serve[r.URL.String()]
	u.mu.Unlock()
	time.Sleep(u.delay)
	status := http.StatusOK
	if !ok {
		status = http.StatusNotFound
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Request: r,
		Body: io.NopCloser(strings.NewReader(body))}, nil
}

func (u *upstream) count() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.asked)
}

func artGateway(t *testing.T, up *upstream, ingest *artIngest) (*Gateway, string) {
	t.Helper()
	root := t.TempDir()
	g := NewGateway(nil, nil, ingest, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)),
		"u", "", "", root, t.TempDir())
	g.artwork.client = &http.Client{Transport: up}
	return g, root
}

func getMedia(g *Gateway, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	http.StripPrefix("/media/", g.MediaHandler()).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/media/"+path, nil))
	return rec
}

func wantPicture(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusOK || rec.Body.String() != jpegBytes {
		t.Fatalf("got %d %q, want the picture", rec.Code, rec.Body.String())
	}
}

func TestADeletedPictureIsFetchedAgainAndKept(t *testing.T) {
	for path, url := range map[string]string{
		"thumbnails/" + artVideo + ".jpg":        "https://i.ytimg.com/vi/" + artVideo + "/hq720.jpg",
		"channels/" + artChannel + "/avatar.jpg": "https://yt3.example/avatar/" + artChannel,
		"channels/" + artChannel + "/banner.jpg": "https://yt3.example/banner/" + artChannel,
	} {
		t.Run(path, func(t *testing.T) {
			up := &upstream{serve: map[string]string{url: jpegBytes}}
			g, root := artGateway(t, up, &artIngest{})

			wantPicture(t, getMedia(g, path))
			wantPicture(t, getMedia(g, path))
			if up.count() != 1 {
				t.Errorf("asked upstream %d times, want 1: the second is on disk", up.count())
			}
			if got, _ := os.ReadFile(filepath.Join(root, path)); string(got) != jpegBytes {
				t.Errorf("on disk %q, want the picture", got)
			}
		})
	}
}

func TestAPictureThatIsNotOneIsReplaced(t *testing.T) {
	for name, bad := range map[string]string{"empty": "", "a web page": "<html>sorry</html>"} {
		t.Run(name, func(t *testing.T) {
			up := &upstream{serve: map[string]string{
				"https://i.ytimg.com/vi/" + artVideo + "/hq720.jpg": jpegBytes}}
			g, root := artGateway(t, up, &artIngest{})
			path := filepath.Join(root, "thumbnails", artVideo+".jpg")
			if err := writeFileAtomic(path, []byte(bad)); err != nil {
				t.Fatal(err)
			}
			wantPicture(t, getMedia(g, "thumbnails/"+artVideo+".jpg"))
		})
	}
}

func TestAPictureOnDiskAsksNothingUpstream(t *testing.T) {
	up := &upstream{}
	g, root := artGateway(t, up, &artIngest{})
	if err := writeFileAtomic(filepath.Join(root, "thumbnails", artVideo+".jpg"), []byte(jpegBytes)); err != nil {
		t.Fatal(err)
	}
	wantPicture(t, getMedia(g, "thumbnails/"+artVideo+".jpg"))
	if up.count() != 0 {
		t.Errorf("asked upstream %d times, want 0", up.count())
	}
}

func TestAnotherSizeStandsInForAMissingThumbnail(t *testing.T) {
	// Some videos answer 404 at every size but the largest.
	for _, size := range []string{"maxresdefault", "sddefault", "hqdefault"} {
		t.Run(size, func(t *testing.T) {
			up := &upstream{serve: map[string]string{
				"https://i.ytimg.com/vi/" + artVideo + "/" + size + ".jpg": jpegBytes}}
			g, _ := artGateway(t, up, &artIngest{})
			wantPicture(t, getMedia(g, "thumbnails/"+artVideo+".jpg"))
		})
	}
}

func TestAnUpstreamPageIsNeverKeptAsAPicture(t *testing.T) {
	up := &upstream{serve: map[string]string{}}
	for _, size := range []string{"hq720", "maxresdefault", "sddefault", "hqdefault"} {
		up.serve["https://i.ytimg.com/vi/"+artVideo+"/"+size+".jpg"] = "<html>consent</html>"
	}
	g, root := artGateway(t, up, &artIngest{})
	if rec := getMedia(g, "thumbnails/"+artVideo+".jpg"); rec.Code != http.StatusNotFound {
		t.Errorf("got %d, want 404", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(root, "thumbnails", artVideo+".jpg")); err == nil {
		t.Error("the page was written to disk")
	}
}

func TestARefusalIsNotAskedAgainAtOnce(t *testing.T) {
	ingest := &artIngest{err: connect.NewError(connect.CodeUnavailable, errors.New("refused"))}
	g, _ := artGateway(t, &upstream{}, ingest)
	for range 3 {
		if rec := getMedia(g, "channels/"+artChannel+"/avatar.jpg"); rec.Code != http.StatusNotFound {
			t.Fatalf("got %d, want 404", rec.Code)
		}
	}
	if n := ingest.listed.Load(); n != 1 {
		t.Errorf("asked %d times, want 1", n)
	}
}

func TestOnePictureWantedByManyIsFetchedOnce(t *testing.T) {
	up := &upstream{delay: 50 * time.Millisecond, serve: map[string]string{
		"https://i.ytimg.com/vi/" + artVideo + "/hq720.jpg": jpegBytes}}
	g, _ := artGateway(t, up, &artIngest{})
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if rec := getMedia(g, "thumbnails/"+artVideo+".jpg"); rec.Code != http.StatusOK {
				t.Errorf("got %d, want 200", rec.Code)
			}
		})
	}
	wg.Wait()
	if up.count() != 1 {
		t.Errorf("asked upstream %d times, want 1", up.count())
	}
}

// A browser opens six connections to a host. Six slow pictures would hold all
// of them and the page's own requests would wait behind.
func TestASlowPictureLetsThePageGoAndArrivesLater(t *testing.T) {
	up := &upstream{delay: 200 * time.Millisecond, serve: map[string]string{
		"https://i.ytimg.com/vi/" + artVideo + "/hq720.jpg": jpegBytes}}
	g, root := artGateway(t, up, &artIngest{})
	g.artwork.patience = 10 * time.Millisecond
	if rec := getMedia(g, "thumbnails/"+artVideo+".jpg"); rec.Code != http.StatusNotFound {
		t.Fatalf("got %d, want 404 while it is on its way", rec.Code)
	}
	path := filepath.Join(root, "thumbnails", artVideo+".jpg")
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(path); err == nil {
			wantPicture(t, getMedia(g, "thumbnails/"+artVideo+".jpg"))
			return
		}
	}
	t.Fatal("the picture never arrived")
}

func TestAnUnpluggedDriveIsNotFilledFromUpstream(t *testing.T) {
	up := &upstream{}
	g, root := artGateway(t, up, &artIngest{})
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	if rec := getMedia(g, "thumbnails/"+artVideo+".jpg"); rec.Code != http.StatusNotFound {
		t.Errorf("got %d, want 404", rec.Code)
	}
	if _, err := os.Stat(root); err == nil || up.count() != 0 {
		t.Errorf("root made again (%v) or upstream asked (%d)", err == nil, up.count())
	}
}

func TestOnlyArtworkIsEverFetched(t *testing.T) {
	up, ingest := &upstream{}, &artIngest{}
	g, _ := artGateway(t, up, ingest)
	for _, path := range []string{
		"thumbnails/short.jpg", "thumbnails/" + artVideo + ".png",
		"channels/" + artChannel + "/other.jpg", "channels/plex-show-1/avatar.jpg",
		artVideo + "/1080p.mp4", "thumbnails/..%2Fsecret0000.jpg",
	} {
		if rec := getMedia(g, path); rec.Code != http.StatusNotFound {
			t.Errorf("%s: got %d, want 404", path, rec.Code)
		}
	}
	if up.count() != 0 || ingest.listed.Load() != 0 || ingest.resolved.Load() != 0 {
		t.Error("asked upstream for something that is not artwork")
	}
}
