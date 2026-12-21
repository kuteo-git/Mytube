package api

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func getWith(t *testing.T, h http.Handler, path, encoding string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if encoding != "" {
		req.Header.Set("Accept-Encoding", encoding)
	}
	h.ServeHTTP(rec, req)
	return rec
}

// The bundle went out whole, 759 KB of script, to a browser that said it takes
// gzip: on a weak wifi link that was most of the first load.
func TestWebHandlerGzipsTheBundleForABrowserThatTakesIt(t *testing.T) {
	dir := webDir(t)
	script := []byte(strings.Repeat("export const answer = 42;\n", 400))
	if err := os.WriteFile(filepath.Join(dir, "assets", "index-big.js"), script, 0o600); err != nil {
		t.Fatal(err)
	}
	h := WebHandler(dir, apiEcho())

	rec := getWith(t, h, "/assets/index-big.js", "gzip, deflate, br")
	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding %q, want gzip", got)
	}
	if rec.Body.Len() >= len(script)/4 {
		t.Errorf("sent %d bytes for a %d byte script", rec.Body.Len(), len(script))
	}
	unzipped, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(unzipped)
	if !bytes.Equal(body, script) {
		t.Error("the unzipped body is not the script")
	}
	if got := rec.Header().Get("Content-Type"); !strings.Contains(got, "javascript") {
		t.Errorf("Content-Type %q, want javascript", got)
	}
	if got := rec.Header().Get("Vary"); got != "Accept-Encoding" {
		t.Errorf("Vary %q, want Accept-Encoding", got)
	}
	if got := rec.Header().Get("Cache-Control"); !strings.Contains(got, "immutable") {
		t.Errorf("Cache-Control %q, the asset is still kept for ever", got)
	}
}

func TestWebHandlerSendsTheBundleWholeToAClientThatDoesNotTakeGzip(t *testing.T) {
	h := WebHandler(webDir(t), apiEcho())
	for _, encoding := range []string{"", "br", "gzip;q=0", "gzip; q=0.000"} {
		rec := getWith(t, h, "/assets/main-abc123.js", encoding)
		if rec.Header().Get("Content-Encoding") != "" || rec.Body.String() != "console.log(1)" {
			t.Errorf("Accept-Encoding %q: got %q encoded %q, want the file as it is",
				encoding, rec.Body.String(), rec.Header().Get("Content-Encoding"))
		}
	}
}

// A font is compressed already: zipping it again is work for nothing.
func TestWebHandlerLeavesAFontAsItIs(t *testing.T) {
	dir := webDir(t)
	font := bytes.Repeat([]byte{0x77, 0x4f, 0x46, 0x32}, 512)
	if err := os.WriteFile(filepath.Join(dir, "assets", "inter.woff2"), font, 0o600); err != nil {
		t.Fatal(err)
	}
	rec := getWith(t, WebHandler(dir, apiEcho()), "/assets/inter.woff2", "gzip")
	if rec.Header().Get("Content-Encoding") != "" || !bytes.Equal(rec.Body.Bytes(), font) {
		t.Error("a woff2 was encoded again")
	}
}
