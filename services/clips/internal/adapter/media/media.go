// Package media keeps the clips as files, {id}.mp4 with its first frame
// {id}.jpg and its channel's avatar {id}-avatar.jpg beside it, and serves them.
// A clip's captions go to a folder of its own in the library, where the
// gateway translates and speaks them as it does a video's.
package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/lucnguyen/local-youtube/internal/mediaroot"
	"github.com/lucnguyen/local-youtube/services/clips/internal/adapter/ytdlp"
	"github.com/lucnguyen/local-youtube/services/clips/internal/domain"
)

type Downloader interface {
	// Download leaves the clip in dir, and its captions and its channel's
	// avatar when they are to be had, under ytdlp's names for them. It says
	// what language the captions are in, "" with none.
	Download(ctx context.Context, clip domain.Clip, dir string) (captions string, err error)
}

type Folder struct {
	root     string
	library  string
	download Downloader
}

// New keeps the clips in a folder of the library's.
func New(library string, download Downloader) *Folder {
	return &Folder{filepath.Join(library, mediaroot.ClipsFolder), library, download}
}

// There is whether the folder is, made if only it is missing. Never the
// library itself: a drive taken out would have its clips written to the
// startup disk in its place.
func (f *Folder) There() bool {
	if err := os.Mkdir(f.root, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return false
	}
	info, err := os.Stat(f.root)
	return err == nil && info.IsDir()
}

// A clip's files, by what follows its id.
const (
	video  = ".mp4"
	cover  = ".jpg"
	avatar = "-avatar.jpg"

	// A clip on its way, in a folder of its own.
	fetching = ".fetch-"
	// No fetch takes this long.
	cutShort = time.Hour
)

var name = regexp.MustCompile(`^([0-9]{1,24})(\.mp4|\.jpg|-avatar\.jpg)$`)

func (f *Folder) IDs() ([]string, error) {
	entries, err := os.ReadDir(f.root)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if m := name.FindStringSubmatch(e.Name()); m != nil && m[2] == video {
			ids = append(ids, m[1])
		}
	}
	return ids, nil
}

func (f *Folder) path(id, kind string) string { return filepath.Join(f.root, id+kind) }

func (f *Folder) texts(id string) string { return filepath.Join(f.library, mediaroot.ClipFolder(id)) }

// Remove takes the clip itself last: while it is there, a stop part way is
// found and gone on with.
func (f *Folder) Remove(id string) error {
	return errors.Join(os.RemoveAll(f.texts(id)), gone(f.path(id, avatar)), gone(f.path(id, cover)), gone(f.path(id, video)))
}

func gone(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Tidy removes what nothing else will: the captions' folders of clips no longer
// here, for a translation under way when its clip went writes the folder anew;
// and what a stop part way through a fetch left.
func (f *Folder) Tidy() error {
	if !f.There() {
		return nil
	}
	entries, err := os.ReadDir(f.library)
	if err != nil {
		return err
	}
	var failed []error
	for _, e := range entries {
		id, is := mediaroot.ClipID(e.Name())
		if !is || !e.IsDir() {
			continue
		}
		if _, err := os.Stat(f.path(id, video)); errors.Is(err, os.ErrNotExist) {
			failed = append(failed, os.RemoveAll(f.texts(id)))
		}
	}
	fetches, _ := filepath.Glob(filepath.Join(f.root, fetching+"*"))
	for _, work := range fetches {
		if at, err := os.Stat(work); err == nil && time.Since(at.ModTime()) > cutShort {
			failed = append(failed, os.RemoveAll(work))
		}
	}
	return errors.Join(failed...)
}

// Fetch brings a clip in, evens its loudness and cuts its cover. The
// files appear whole or not at all, and are on nobody's shelf until all have.
func (f *Folder) Fetch(ctx context.Context, clip domain.Clip) (domain.Clip, int64, error) {
	if !name.MatchString(clip.ID + video) {
		return clip, 0, fmt.Errorf("%q is no clip's id", clip.ID)
	}
	work, err := os.MkdirTemp(f.root, fetching)
	if err != nil {
		return clip, 0, err
	}
	defer func() { _ = os.RemoveAll(work) }()

	came, first := filepath.Join(work, ytdlp.VideoFile), filepath.Join(work, "cover.jpg")
	if clip.CaptionLanguage, err = f.download.Download(ctx, clip, work); err != nil {
		return clip, 0, err
	}
	if clip, err = probed(ctx, clip, came); err != nil {
		return clip, 0, err
	}
	if !domain.LongEnough(clip.DurationS) {
		return clip, 0, fmt.Errorf("%.0f seconds long", clip.DurationS)
	}
	if err := covered(ctx, came, first); err != nil {
		return clip, 0, err
	}
	// A clip that cannot be evened is played as it came.
	if even := filepath.Join(work, "even.mp4"); evened(ctx, came, even, evenWithin(clip.DurationS)) == nil {
		came = even
	}
	info, err := os.Stat(came)
	if err != nil {
		return clip, 0, err
	}
	if err := errors.Join(os.Rename(came, f.path(clip.ID, video)), os.Rename(first, f.path(clip.ID, cover))); err != nil {
		return clip, 0, err
	}
	if face := filepath.Join(work, ytdlp.AvatarFile); exists(face) {
		if err := os.Rename(face, f.path(clip.ID, avatar)); err != nil {
			return clip, 0, err
		}
	}
	return clip, info.Size(), f.keepCaptions(clip, filepath.Join(work, ytdlp.CaptionsFile))
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// keepCaptions puts them where a video's would be. Copied and not moved: the
// library may be another drive's. With no library there is no folder to make
// one in, and Mkdir says so.
func (f *Folder) keepCaptions(clip domain.Clip, from string) error {
	if clip.CaptionLanguage == "" {
		return nil
	}
	said, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.Mkdir(f.texts(clip.ID), 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return os.WriteFile(filepath.Join(f.texts(clip.ID), captionsName(clip.CaptionLanguage)), said, 0o644)
}

// captionsName is as the library's captions are named, the language last.
func captionsName(language string) string { return "clip." + language + ".vtt" }

func run(ctx context.Context, tool string, args ...string) (stdout, stderr []byte, err error) {
	return runWithin(ctx, time.Minute, tool, args...)
}

func runWithin(ctx context.Context, most time.Duration, tool string, args ...string) (stdout, stderr []byte, err error) {
	ctx, cancel := context.WithTimeout(ctx, most)
	defer cancel()
	cmd := exec.CommandContext(ctx, tool, args...)
	var out, problem bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &problem
	if err := cmd.Run(); err != nil {
		lines := strings.Split(strings.TrimSpace(problem.String()), "\n")
		return nil, nil, fmt.Errorf("%s: %w: %s", tool, err, lines[len(lines)-1])
	}
	return out.Bytes(), problem.Bytes(), nil
}

func ffmpeg(ctx context.Context, args ...string) (said []byte, err error) {
	return ffmpegWithin(ctx, time.Minute, args...)
}

func ffmpegWithin(ctx context.Context, most time.Duration, args ...string) (said []byte, err error) {
	_, said, err = runWithin(ctx, most, "ffmpeg", append([]string{"-nostdin", "-hide_banner", "-y"}, args...)...)
	return said, err
}

// covered cuts the clip's first frame, or, when that is black, the frame most
// like its first seconds. Not the first bright one: a clip that opens on black
// fades in, and that frame is a dim one half way.
func covered(ctx context.Context, clip, to string) error {
	const fit = "scale='min(720,iw)':-2"
	if _, err := ffmpeg(ctx, "-i", clip, "-frames:v", "1", "-vf", fit, "-q:v", "4", to); err != nil {
		return err
	}
	if !black(ctx, to) {
		return nil
	}
	_, err := ffmpeg(ctx, "-t", "4", "-i", clip, "-frames:v", "1", "-vf", "thumbnail=n=120,"+fit, "-q:v", "4", to)
	return err
}

var brightness = regexp.MustCompile(`signalstats\.YAVG=([0-9.]+)`)

// black is a picture of a mean brightness under 8 of 255: 49 of 970 first
// frames were, 2026-12-29.
func black(ctx context.Context, picture string) bool {
	said, err := ffmpeg(ctx, "-i", picture, "-vf", "signalstats,metadata=print", "-f", "null", "-")
	found := brightness.FindSubmatch(said)
	if err != nil || found == nil {
		return false
	}
	mean, err := strconv.ParseFloat(string(found[1]), 64)
	return err == nil && mean < 8
}

func probed(ctx context.Context, clip domain.Clip, path string) (domain.Clip, error) {
	out, _, err := run(ctx, "ffprobe", "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=width,height:format=duration", "-of", "json", path)
	if err != nil {
		return clip, err
	}
	var is struct {
		Streams []struct{ Width, Height int }
		Format  struct{ Duration string }
	}
	if err := json.Unmarshal(out, &is); err != nil {
		return clip, err
	}
	if len(is.Streams) == 0 {
		return clip, errors.New("no picture in it")
	}
	clip.Width, clip.Height = is.Streams[0].Width, is.Streams[0].Height
	clip.DurationS, err = strconv.ParseFloat(is.Format.Duration, 64)
	return clip, err
}

// What the clips are brought to. TikTok's come from -8 to -25 LUFS (nine
// measured 2026-12-28), and the difference is a hand on the volume buttons at
// every other swipe.
const loudness = "loudnorm=I=-16:TP=-1.5:LRA=11"

// evenWithin is the longest either pass may take. All of the sound is read: an
// hour of it took 77 seconds beside another clip, 2026-12-30.
func evenWithin(seconds float64) time.Duration {
	return time.Minute + time.Duration(seconds/10*float64(time.Second))
}

// evened measures the clip and then moves all of it by one amount. In one
// pass the filter guesses as it goes, and is heard doing so.
func evened(ctx context.Context, from, to string, most time.Duration) error {
	said, err := ffmpegWithin(ctx, most, "-i", from, "-vn", "-af", loudness+":print_format=json", "-f", "null", "-")
	if err != nil {
		return err
	}
	at := bytes.LastIndexByte(said, '{')
	if at < 0 {
		return errors.New("no loudness was measured")
	}
	var is struct {
		I      string `json:"input_i"`
		TP     string `json:"input_tp"`
		LRA    string `json:"input_lra"`
		Thresh string `json:"input_thresh"`
		Offset string `json:"target_offset"`
	}
	if err := json.NewDecoder(bytes.NewReader(said[at:])).Decode(&is); err != nil {
		return err
	}
	_, err = ffmpegWithin(ctx, most, "-i", from, "-map", "0:v:0", "-map", "0:a:0",
		"-af", fmt.Sprintf("%s:linear=true:measured_I=%s:measured_TP=%s:measured_LRA=%s:measured_thresh=%s:offset=%s",
			loudness, is.I, is.TP, is.LRA, is.Thresh, is.Offset),
		"-c:v", "copy", "-c:a", "aac", "-b:a", "128k", "-ar", "48000", "-movflags", "+faststart", to)
	return err
}

// ServeHTTP answers with a clip's files by their names, in ranges when asked.
func (f *Folder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	file := strings.TrimPrefix(r.URL.Path, "/")
	if !name.MatchString(file) {
		http.NotFound(w, r)
		return
	}
	// A clip's id is of one video for ever.
	w.Header().Set("Cache-Control", "private, max-age=604800")
	http.ServeFile(w, r, filepath.Join(f.root, file))
}
