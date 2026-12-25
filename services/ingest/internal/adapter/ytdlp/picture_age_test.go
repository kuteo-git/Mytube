package ytdlp

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type pictureHost struct{}

func (pictureHost) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader("new picture")),
		Request:    r,
	}, nil
}

// Every scan writes the pictures of every video it lists. Dated by that, they
// were always the newest files in the cache and videos went in their place.
func TestAScanRefreshesAPictureWithoutMakingItLookUsed(t *testing.T) {
	real := http.DefaultTransport
	http.DefaultTransport = pictureHost{}
	t.Cleanup(func() { http.DefaultTransport = real })

	saves := map[string]func(*Downloader) string{
		"thumbnail": func(d *Downloader) string {
			return d.saveThumbnail(context.Background(), "", "KIvToUOc2Tc")
		},
		"avatar": func(d *Downloader) string {
			return d.saveChannelImage(context.Background(), "https://yt3.example/a", "UC1", "avatar")
		},
	}
	for name, save := range saves {
		t.Run(name, func(t *testing.T) {
			d := &Downloader{mediaRoot: t.TempDir()}
			began := time.Now().Add(-time.Minute)
			path := filepath.Join(d.mediaRoot, save(d))
			if info, err := os.Stat(path); err != nil || info.ModTime().Before(began) {
				t.Fatalf("a first copy should carry today's date: %v %v", info, err)
			}

			old := time.Now().Add(-30 * 24 * time.Hour).Truncate(time.Second)
			if err := os.WriteFile(path, []byte("old picture"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
			save(d)

			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if !info.ModTime().Equal(old) {
				t.Errorf("dated %v after a scan, want %v", info.ModTime(), old)
			}
			if got, _ := os.ReadFile(path); string(got) != "new picture" {
				t.Errorf("holds %q, want the refreshed picture", got)
			}
		})
	}
}
