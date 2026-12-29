package ytdlp

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/lucnguyen/local-youtube/services/clips/internal/domain"
)

// As a clip's page had it on 2026-12-29, less all that is not read.
func pageOf(host, original, captions string) string {
	return fmt.Sprintf(`<html><script id="other">{}</script><script id="__UNIVERSAL_DATA_FOR_REHYDRATION__" type="application/json">
{"__DEFAULT_SCOPE__":{"webapp.video-detail":{"itemInfo":{"itemStruct":{"author":{"avatarMedium":"%s/avatar"},
"video":{"claInfo":{"originalLanguageInfo":{"language":"%s","languageCode":"en"}},"subtitleInfos":[%s]}}}}}}</script></html>`, host, original, captions)
}

func caption(host, language, source string) string {
	return fmt.Sprintf(`{"LanguageCodeName":"%s","Format":"webvtt","Source":"%s","Url":"%s/%s"}`, language, source, host, language)
}

func TestTheCaptionsAreOfTheLanguageSpoken(t *testing.T) {
	for _, c := range []struct{ original, captions, language, url string }{
		{"eng-US", caption("h", "vie-VN", "MT") + "," + caption("h", "eng-US", "MT"), "en", "h/eng-US"},
		{"vie-VN", caption("h", "vie-VN", "ASR"), "vi", "h/vie-VN"},
		{"cmn-Hans-CN", caption("h", "cmn-Hans-CN", "ASR"), "cmn", "h/cmn-Hans-CN"},
		{"", caption("h", "vie-VN", "MT") + "," + caption("h", "eng-US", "ASR"), "en", "h/eng-US"},
		{"jpn-JP", caption("h", "eng-US", "MT"), "", ""},
		{"eng-US", "", "", ""},
	} {
		got, err := parsePage([]byte(pageOf("h", c.original, c.captions)))
		if err != nil || got.language != c.language || got.captionsURL != c.url || got.avatarURL != "h/avatar" {
			t.Errorf("speaking %q: %+v, %v", c.original, got, err)
		}
	}
	if _, err := parsePage([]byte("<html>Please wait...</html>")); err == nil {
		t.Error("a test for robots is not a clip's page")
	}
}

// fakeYtDlp leaves in its folder what yt-dlp does: the clip and the page.
func fakeYtDlp(t *testing.T, html string) YtDlp {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "page"), []byte(html), 0o600); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "yt-dlp")
	script := "#!/bin/sh\necho video > clip.mp4\necho nothing > a.dump\ncp '" + filepath.Join(dir, "page") + "' b.dump\n"
	if err := os.WriteFile(binary, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return New(binary, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestAClipComesWithItsCaptionsAndAvatarAndWithoutThemAllTheSame(t *testing.T) {
	var refuses bool
	tiktok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case refuses || r.Header.Get("Referer") == "":
			w.WriteHeader(http.StatusForbidden)
		case r.URL.Path == "/avatar":
			_, _ = w.Write([]byte{0xff, 0xd8, 1})
		default:
			_, _ = io.WriteString(w, "WEBVTT\n\n00:00:00.100 --> 00:00:02.000\nhello\n")
		}
	}))
	defer tiktok.Close()
	html := pageOf(tiktok.URL, "eng-US", caption(tiktok.URL, "eng-US", "ASR"))

	for name, c := range map[string]struct {
		html     string
		refuses  bool
		language string
		files    int
	}{
		"all of it":     {html, false, "en", 3},
		"files refused": {html, true, "", 1},
		"no clip page":  {"<html></html>", false, "", 1},
	} {
		refuses = c.refuses
		dir := t.TempDir()
		language, err := fakeYtDlp(t, c.html).Download(context.Background(), domain.Clip{ID: "7", Handle: "a"}, dir)
		there := 0
		for _, file := range []string{VideoFile, CaptionsFile, AvatarFile} {
			if _, err := os.Stat(filepath.Join(dir, file)); err == nil {
				there++
			}
		}
		if err != nil || language != c.language || there != c.files {
			t.Errorf("%s: %q, %d files, %v", name, language, there, err)
		}
	}
}
