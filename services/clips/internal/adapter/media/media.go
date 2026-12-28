// Package media keeps the clips as files, {id}.mp4 with its first frame
// {id}.jpg beside it, and serves them.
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

	"github.com/lucnguyen/local-youtube/services/clips/internal/domain"
)

type Downloader interface {
	Download(ctx context.Context, clip domain.Clip, path string) error
}

type Folder struct {
	root     string
	download Downloader
}

func New(root string, download Downloader) *Folder { return &Folder{root, download} }

// There is whether the folder is: it is made by whoever sets the server up,
// never here, or a drive taken out would have its clips written to the
// startup disk in its place.
func (f *Folder) There() bool {
	info, err := os.Stat(f.root)
	return err == nil && info.IsDir()
}

var name = regexp.MustCompile(`^([0-9]{1,24})\.(mp4|jpg)$`)

func (f *Folder) IDs() ([]string, error) {
	entries, err := os.ReadDir(f.root)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if m := name.FindStringSubmatch(e.Name()); m != nil && m[2] == "mp4" {
			ids = append(ids, m[1])
		}
	}
	return ids, nil
}

func (f *Folder) path(id, kind string) string { return filepath.Join(f.root, id+"."+kind) }

func (f *Folder) Remove(id string) error {
	return errors.Join(gone(f.path(id, "mp4")), gone(f.path(id, "jpg")))
}

func gone(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Fetch brings a clip in, evens its loudness and cuts its first frame. The
// files appear whole or not at all, the picture first: a clip on the shelf
// always has both.
func (f *Folder) Fetch(ctx context.Context, clip domain.Clip) (domain.Clip, int64, error) {
	if !name.MatchString(clip.ID + ".mp4") {
		return clip, 0, fmt.Errorf("%q is no clip's id", clip.ID)
	}
	work, err := os.MkdirTemp(f.root, ".fetch-")
	if err != nil {
		return clip, 0, err
	}
	defer func() { _ = os.RemoveAll(work) }()

	video, cover := filepath.Join(work, "clip.mp4"), filepath.Join(work, "cover.jpg")
	if err := f.download.Download(ctx, clip, video); err != nil {
		return clip, 0, err
	}
	if clip, err = probed(ctx, clip, video); err != nil {
		return clip, 0, err
	}
	if !domain.GoodLength(clip.DurationS) {
		return clip, 0, fmt.Errorf("%.0f seconds long", clip.DurationS)
	}
	if _, err := ffmpeg(ctx, "-i", video, "-frames:v", "1", "-vf", "scale='min(720,iw)':-2", "-q:v", "4", cover); err != nil {
		return clip, 0, err
	}
	// A clip that cannot be evened is played as it came.
	if even := filepath.Join(work, "even.mp4"); evened(ctx, video, even) == nil {
		video = even
	}
	info, err := os.Stat(video)
	if err != nil {
		return clip, 0, err
	}
	if err := os.Rename(cover, f.path(clip.ID, "jpg")); err != nil {
		return clip, 0, err
	}
	return clip, info.Size(), os.Rename(video, f.path(clip.ID, "mp4"))
}

func run(ctx context.Context, tool string, args ...string) (stdout, stderr []byte, err error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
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
	_, said, err = run(ctx, "ffmpeg", append([]string{"-nostdin", "-hide_banner", "-y"}, args...)...)
	return said, err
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

// evened measures the clip and then moves all of it by one amount. In one
// pass the filter guesses as it goes, and is heard doing so.
func evened(ctx context.Context, from, to string) error {
	said, err := ffmpeg(ctx, "-i", from, "-vn", "-af", loudness+":print_format=json", "-f", "null", "-")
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
	_, err = ffmpeg(ctx, "-i", from, "-map", "0:v:0", "-map", "0:a:0",
		"-af", fmt.Sprintf("%s:linear=true:measured_I=%s:measured_TP=%s:measured_LRA=%s:measured_thresh=%s:offset=%s",
			loudness, is.I, is.TP, is.LRA, is.Thresh, is.Offset),
		"-c:v", "copy", "-c:a", "aac", "-b:a", "128k", "-ar", "48000", "-movflags", "+faststart", to)
	return err
}

// ServeHTTP answers /{id}.mp4 and /{id}.jpg, in ranges when asked.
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
