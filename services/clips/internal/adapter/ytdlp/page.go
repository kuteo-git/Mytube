package ytdlp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"

	"golang.org/x/text/language"
)

// page is what a clip's own page on TikTok says beside where its file is.
type page struct {
	// Of what is said in it, in the language it is said in.
	captionsURL string
	language    string
	avatarURL   string
}

var state = regexp.MustCompile(`(?s)<script[^>]*id="__UNIVERSAL_DATA_FOR_REHYDRATION__"[^>]*>(.*?)</script>`)

func parsePage(html []byte) (page, error) {
	found := state.FindSubmatch(html)
	if found == nil {
		return page{}, errors.New("no state in the clip's page")
	}
	var is struct {
		Scope struct {
			Detail struct {
				Info struct {
					Item struct {
						Author struct {
							Avatar string `json:"avatarMedium"`
						} `json:"author"`
						Video struct {
							Captions []struct {
								Language string `json:"LanguageCodeName"`
								Format   string `json:"Format"`
								// ASR is heard from the clip, MT translated.
								Source string `json:"Source"`
								URL    string `json:"Url"`
							} `json:"subtitleInfos"`
							Speech struct {
								Original struct {
									Language string `json:"language"`
								} `json:"originalLanguageInfo"`
							} `json:"claInfo"`
						} `json:"video"`
					} `json:"itemStruct"`
				} `json:"itemInfo"`
			} `json:"webapp.video-detail"`
		} `json:"__DEFAULT_SCOPE__"`
	}
	if err := json.Unmarshal(found[1], &is); err != nil {
		return page{}, fmt.Errorf("read the clip's page: %w", err)
	}
	item := is.Scope.Detail.Info.Item
	out := page{avatarURL: item.Author.Avatar}
	for _, c := range item.Video.Captions {
		// By the language, for a clip's own captions are marked MT at times.
		original := c.Language == item.Video.Speech.Original.Language ||
			item.Video.Speech.Original.Language == "" && c.Source == "ASR"
		tag, err := language.Parse(c.Language)
		if original && err == nil && c.Format == "webvtt" {
			base, _ := tag.Base()
			out.captionsURL, out.language = c.URL, base.String()
			break
		}
	}
	return out, nil
}

// keepPage reads the pages yt-dlp left in dir and brings the captions and the
// avatar they name beside the clip. It says the captions' language, "" with
// none.
func (y YtDlp) keepPage(ctx context.Context, dir string) (string, error) {
	dumps, err := filepath.Glob(filepath.Join(dir, "*.dump"))
	if err != nil {
		return "", err
	}
	problem := errors.New("yt-dlp left no page")
	for _, dump := range dumps {
		html, err := os.ReadFile(dump)
		if err != nil {
			return "", err
		}
		var p page
		if p, problem = parsePage(html); problem != nil {
			continue
		}
		if p.avatarURL != "" {
			problem = y.bring(ctx, p.avatarURL, filepath.Join(dir, AvatarFile), []byte{0xff, 0xd8})
		}
		if p.captionsURL == "" {
			return "", problem
		}
		if err := y.bring(ctx, p.captionsURL, filepath.Join(dir, CaptionsFile), []byte("WEBVTT")); err != nil {
			return "", errors.Join(problem, err)
		}
		return p.language, problem
	}
	return "", problem
}

// bring writes what is at a url to path, if it begins as it should.
func (y YtDlp) bring(ctx context.Context, url, path string, begins []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Referer", "https://www.tiktok.com/")
	res, err := y.files.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK || !bytes.HasPrefix(body, begins) {
		return fmt.Errorf("%s of %d bytes in place of %s", res.Status, len(body), filepath.Base(path))
	}
	return os.WriteFile(path, body, 0o644)
}
