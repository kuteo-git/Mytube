package media

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/lucnguyen/local-youtube/services/clips/internal/adapter/ytdlp"
	"github.com/lucnguyen/local-youtube/services/clips/internal/domain"
)

// made is a downloader of clips ffmpeg makes up.
type made []string

func (m made) Download(_ context.Context, clip domain.Clip, dir string) (string, error) {
	if len(m) == 0 {
		return "", errors.New("refused")
	}
	path := filepath.Join(dir, ytdlp.VideoFile)
	out, err := exec.Command("ffmpeg", append(append([]string{"-nostdin", "-y"}, m...), "-shortest", "-pix_fmt", "yuv420p", path)...).CombinedOutput()
	if err != nil {
		return "", errors.New(string(out))
	}
	if clip.Handle != "talker" {
		return "", nil
	}
	return "en", errors.Join(os.WriteFile(filepath.Join(dir, ytdlp.CaptionsFile), []byte("WEBVTT"), 0o600),
		os.WriteFile(filepath.Join(dir, ytdlp.AvatarFile), []byte("face"), 0o600))
}

func picture(seconds string) []string {
	return []string{"-f", "lavfi", "-i", "testsrc=size=90x160:rate=10:duration=" + seconds}
}

// folder is one in a library that is there.
func folder(t *testing.T, from Downloader) *Folder {
	t.Helper()
	f := New(t.TempDir(), from)
	if !f.There() {
		t.Fatal("no folder was made in a library that is there")
	}
	return f
}

func fetch(t *testing.T, from made) (*Folder, domain.Clip, int64, error) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	f := folder(t, from)
	clip, size, err := f.Fetch(context.Background(), domain.Clip{ID: "7", Handle: "a"})
	return f, clip, size, err
}

func TestAClipComesWithItsPictureAndAtOneLoudness(t *testing.T) {
	loud := append(picture("6"), "-f", "lavfi", "-i", "sine=frequency=440:duration=6", "-af", "volume=20dB")
	f, clip, size, err := fetch(t, loud)
	if err != nil {
		t.Fatal(err)
	}
	if clip.Width != 90 || clip.Height != 160 || clip.DurationS < 5.9 || clip.DurationS > 6.2 {
		t.Fatalf("%+v", clip)
	}
	info, err := os.Stat(f.path("7", video))
	if err != nil || info.Size() != size {
		t.Fatalf("%v, %d bytes said", err, size)
	}
	if _, err := os.Stat(f.path("7", cover)); err != nil {
		t.Fatal(err)
	}
	said, _ := exec.Command("ffmpeg", "-nostdin", "-i", f.path("7", video), "-af", "ebur128", "-f", "null", "-").CombinedOutput()
	all := regexp.MustCompile(`I:\s+(-[0-9.]+) LUFS`).FindAllSubmatch(said, -1)
	if len(all) == 0 {
		t.Fatalf("no loudness in %s", said)
	}
	if at, _ := strconv.ParseFloat(string(all[len(all)-1][1]), 64); at < -17.5 || at > -14.5 {
		t.Fatalf("%.1f LUFS, want about -16", at)
	}
	if left, _ := filepath.Glob(filepath.Join(f.root, ".*")); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

// The colour in the middle of a cover, red, green and blue.
func middle(t *testing.T, path string) (at [3]byte) {
	t.Helper()
	out, err := exec.Command("ffmpeg", "-nostdin", "-i", path, "-vf", "crop=2:2,scale=1:1", "-f", "rawvideo", "-pix_fmt", "rgb24", "-").Output()
	if err != nil || len(out) != 3 {
		t.Fatalf("%v, %d bytes", err, len(out))
	}
	copy(at[:], out)
	return at
}

// inTurn is a clip of whole colours, [seconds] of the first and then the second.
func inTurn(first, seconds, second string) []string {
	colour := func(name, long string) []string {
		return []string{"-f", "lavfi", "-i", "color=" + name + ":size=90x160:rate=10:duration=" + long}
	}
	return append(append(colour(first, seconds), colour(second, "6")...), "-filter_complex", "concat=n=2")
}

func TestAClipThatOpensOnBlackIsShownByWhatFollows(t *testing.T) {
	f, _, _, err := fetch(t, inTurn("black", "1", "red"))
	if err != nil {
		t.Fatal(err)
	}
	if at := middle(t, f.path("7", cover)); at[0] < 200 {
		t.Fatalf("the cover is %v, want red", at)
	}
}

func TestAnyOtherClipIsShownByItsFirstFrame(t *testing.T) {
	f, _, _, err := fetch(t, inTurn("blue", "0.5", "red"))
	if err != nil {
		t.Fatal(err)
	}
	if at := middle(t, f.path("7", cover)); at[2] < 200 {
		t.Fatalf("the cover is %v, want blue", at)
	}
}

// An hour measured beside another took 77 seconds, 2026-12-30.
func TestAnHourHasTheTimeToBeEvened(t *testing.T) {
	if long, short := evenWithin(3600), evenWithin(30); long < 4*time.Minute || short > 2*time.Minute {
		t.Fatalf("%v for an hour, %v for half a minute", long, short)
	}
}

func TestAClipOfAnyLengthIsKept(t *testing.T) {
	if _, clip, _, err := fetch(t, made(picture("400"))); err != nil || clip.DurationS < 399 {
		t.Fatalf("%.0f seconds: %v", clip.DurationS, err)
	}
}

func TestAClipBlackForLongIsStillKept(t *testing.T) {
	f, _, _, err := fetch(t, inTurn("black", "5", "red"))
	if err != nil || !exists(f.path("7", cover)) {
		t.Fatal(err)
	}
}

func TestAClipWithNoSoundIsKeptAsItCame(t *testing.T) {
	f, _, _, err := fetch(t, picture("6"))
	if err != nil {
		t.Fatal(err)
	}
	if ids, err := f.IDs(); err != nil || len(ids) != 1 || ids[0] != "7" {
		t.Fatalf("%v, %v", ids, err)
	}
}

func TestAClipsWordsLiveInTheLibraryForAsLongAsTheClip(t *testing.T) {
	f, _, _, err := fetch(t, picture("6"))
	if err != nil {
		t.Fatal(err)
	}
	clip, _, err := f.Fetch(context.Background(), domain.Clip{ID: "8", Handle: "talker"})
	if err != nil || clip.CaptionLanguage != "en" {
		t.Fatalf("%+v, %v", clip, err)
	}
	words := filepath.Join(f.library, "clip-8", "clip.en.vtt")
	if !exists(words) || !exists(f.path("8", avatar)) || exists(filepath.Join(f.library, "clip-7")) {
		t.Fatal("the captions and the avatar are not where they belong")
	}

	// A film's, a video's, and one of a clip that went as it was translated.
	for _, folder := range []string{"plex-9", "dQw4w9WgXcQ", "clip-9"} {
		if err := os.Mkdir(filepath.Join(f.library, folder), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Tidy(); err != nil {
		t.Fatal(err)
	}
	left, _ := filepath.Glob(filepath.Join(f.library, "*"))
	if exists(filepath.Join(f.library, "clip-9")) || !exists(filepath.Join(f.library, "dQw4w9WgXcQ")) || !exists(words) {
		t.Fatalf("tidied down to %v", left)
	}

	if err := f.Remove("8"); err != nil || exists(filepath.Dir(words)) || exists(f.path("8", avatar)) || exists(f.path("8", video)) {
		t.Fatalf("something of the clip is left, %v", err)
	}
	if !exists(f.path("7", video)) || !exists(filepath.Join(f.library, "plex-9")) {
		t.Fatal("something else's was removed")
	}
}

func TestAFetchCutShortIsClearedAndOneUnderWayIsNot(t *testing.T) {
	f := folder(t, nil)
	short, under := filepath.Join(f.root, ".fetch-1"), filepath.Join(f.root, ".fetch-2")
	for _, folder := range []string{short, under} {
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	then := time.Now().Add(-2 * time.Hour)
	if err := errors.Join(os.Chtimes(short, then, then), f.Tidy()); err != nil {
		t.Fatal(err)
	}
	if exists(short) || !exists(under) {
		t.Fatalf("cut short: still there %v; under way: still there %v", exists(short), exists(under))
	}
}

func TestAClipRefusedOrTooShortLeavesNothing(t *testing.T) {
	for name, from := range map[string]made{"refused": nil, "a blink": picture("2")} {
		f, _, _, err := fetch(t, from)
		if err == nil {
			t.Errorf("%s was kept", name)
		}
		if left, _ := os.ReadDir(f.root); len(left) != 0 {
			t.Errorf("%s left %v", name, left)
		}
	}
}

func TestTheLibraryIsNeverMade(t *testing.T) {
	f := New(filepath.Join(t.TempDir(), "drive"), nil)
	if f.There() {
		t.Fatal("a folder that is not there is")
	}
	if _, _, err := f.Fetch(context.Background(), domain.Clip{ID: "7"}); err == nil {
		t.Fatal("a clip was kept with no folder")
	}
}

func TestFilesAreServedInRangesAndNothingElseIs(t *testing.T) {
	f := folder(t, nil)
	_ = os.WriteFile(f.path("7", video), []byte("0123456789"), 0o600)
	_ = os.WriteFile(filepath.Join(f.root, "secret.txt"), []byte("no"), 0o600)
	get := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Range", "bytes=2-4")
		w := httptest.NewRecorder()
		f.ServeHTTP(w, r)
		return w
	}
	if w := get("/7.mp4"); w.Code != http.StatusPartialContent || w.Body.String() != "234" || w.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("%d %q %s", w.Code, w.Body, w.Header().Get("Content-Type"))
	}
	for _, path := range []string{"/secret.txt", "/../7.mp4", "/8.mp4", "/"} {
		if w := get(path); w.Code != http.StatusNotFound {
			t.Errorf("%s = %d", path, w.Code)
		}
	}
	if f.Remove("7") != nil || f.Remove("7") != nil {
		t.Fatal("removing what is gone is an error")
	}
}
