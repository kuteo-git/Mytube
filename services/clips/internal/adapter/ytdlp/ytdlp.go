// Package ytdlp lists TikTok channels and downloads clips with yt-dlp, never
// through the proxy: TikTok gives both to any address.
package ytdlp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/lucnguyen/local-youtube/services/clips/internal/domain"
	"github.com/lucnguyen/local-youtube/services/clips/internal/usecase"
)

const newest = 15

// What Download leaves in the folder it is given.
const (
	VideoFile    = "clip.mp4"
	CaptionsFile = "captions.vtt"
	AvatarFile   = "avatar.jpg"
)

type YtDlp struct {
	binary string
	files  *http.Client
	logger *slog.Logger
}

func New(binary string, logger *slog.Logger) YtDlp {
	return YtDlp{binary, &http.Client{Timeout: 20 * time.Second}, logger}
}

// run has yt-dlp work in dir, "" for wherever this runs.
func (y YtDlp) run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, y.binary, append([]string{"--ignore-config", "--no-warnings", "--no-progress"}, args...)...)
	cmd.Dir = dir
	var problem bytes.Buffer
	cmd.Stderr = &problem
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("yt-dlp: %w: %s", err, lastLine(problem.String()))
	}
	return out, nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

// Channel is a channel's newest clips.
func (y YtDlp) Channel(ctx context.Context, source usecase.ChannelSource) ([]domain.Found, error) {
	out, err := y.run(ctx, "", "--flat-playlist", "--playlist-end", strconv.Itoa(newest), "-J", "https://www.tiktok.com/@"+source.Handle)
	if err != nil {
		return nil, err
	}
	return parse(out, source)
}

func parse(raw []byte, source usecase.ChannelSource) ([]domain.Found, error) {
	var list struct {
		Entries []struct {
			ID       string  `json:"id"`
			Title    string  `json:"title"`
			Text     string  `json:"description"`
			Channel  string  `json:"channel"`
			Duration float64 `json:"duration"`
			Views    int64   `json:"view_count"`
			Likes    int64   `json:"like_count"`
			Reposts  int64   `json:"repost_count"`
			Saves    int64   `json:"save_count"`
			Made     int64   `json:"timestamp"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("read the channel: %w", err)
	}
	var found []domain.Found
	for _, e := range list.Entries {
		text := e.Text
		if text == "" {
			text = e.Title
		}
		name := e.Channel
		if name == "" {
			name = source.Handle
		}
		clip := domain.Clip{
			ID: e.ID, Handle: source.Handle, ChannelName: name, Caption: text,
			// The channel is known for its genre, whatever a hashtag says.
			Genre: source.Genre, Region: source.Region, DurationS: e.Duration,
			Plays: e.Views, Likes: e.Likes, Shares: e.Reposts, Saves: e.Saves,
		}
		if e.Made > 0 {
			clip.PublishedAt = time.Unix(e.Made, 0)
		}
		found = append(found, domain.Found{Clip: clip})
	}
	return found, nil
}

// Download brings the clip into dir, in the H.264 that every phone decodes in
// hardware, and with it the captions and the channel's avatar when TikTok has
// them: from the page yt-dlp reads for the clip anyway, a page asked for by
// anything else being answered with a test for robots at times. It says the
// captions' language. A clip without them is still a clip.
func (y YtDlp) Download(ctx context.Context, clip domain.Clip, dir string) (captions string, err error) {
	if _, err := y.run(ctx, dir, "--no-playlist", "--write-pages", "-f", "b[vcodec=h264]/b[vcodec^=avc]", "--max-filesize", "60M",
		"-o", VideoFile, clip.SourceURL()); err != nil {
		return "", err
	}
	captions, err = y.keepPage(ctx, dir)
	if err != nil && ctx.Err() == nil {
		y.logger.Warn("a clip's captions or avatar", "clip", clip.ID, "error", err)
	}
	return captions, nil
}
