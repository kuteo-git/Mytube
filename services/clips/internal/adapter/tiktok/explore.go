// Package tiktok reads the explore page of tiktok.com.
//
// Without an account and without a signature: the page's own listing answers
// any browser that has its cookies (measured 2026-12-28, 380 Vietnamese clips
// of 21 tabs). Which country's clips it lists goes by the address asking and
// nothing else, so those of other countries are asked for through the
// household's proxy, leaving it in the country meant.
package tiktok

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/lucnguyen/local-youtube/services/clips/internal/domain"
)

const (
	agent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36"
	home  = "https://www.tiktok.com/"
	tries = 3
)

// place is how a region's clips are asked for.
type place struct {
	// The proxy's own way of being told a country, after the user name; empty
	// for the household's own country, asked for from its own address.
	proxied           string
	country, language string
	// The others came back empty, or for Japan would spend more of the proxy
	// than its share: a tab is some 100 KB.
	tabs []int
}

var places = map[domain.Region]place{
	domain.VN: {"", "VN", "vi", []int{100, 101, 102, 103, 104, 105, 106, 107, 108, 109, 110, 111, 112, 113, 114, 115, 116, 117, 118, 119, 120}},
	domain.US: {"__cr.us", "US", "en", []int{105, 106, 107, 108, 110, 111, 113, 115, 116, 117, 118}},
	domain.KR: {"__cr.kr", "KR", "ko", []int{104, 105, 107, 111, 119}},
	domain.JP: {"__cr.jp", "JP", "ja", []int{100, 107, 110, 111, 113, 115, 116, 118}},
}

var (
	ErrNoProxy = errors.New("no proxy is set: another country's clips cannot be listed")
	errSpent   = errors.New("the proxy's share of the day is spent")
)

type Explorer struct {
	base string
	// The proxy at the moment of asking, "" for none.
	proxy func() string
	// Between two tabs, as a reader clicking through them.
	pause time.Duration
}

func New(proxy func() string) *Explorer {
	return &Explorer{base: home, proxy: proxy, pause: 600 * time.Millisecond}
}

func (e *Explorer) Explore(ctx context.Context, region domain.Region, mostProxyBytes int64) ([]domain.Found, int64, error) {
	var used atomic.Int64
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			return &metered{conn, &used}, nil
		},
		TLSHandshakeTimeout: 15 * time.Second,
	}
	defer transport.CloseIdleConnections()
	at := places[region]
	if at.proxied != "" {
		through, err := leavingIn(at.proxied, e.proxy())
		if err != nil {
			return nil, 0, err
		}
		transport.Proxy = http.ProxyURL(through)
		// A connection each is another address each, and one that
		// TikTok refuses is not the one that asks next.
		transport.DisableKeepAlives = true
	}
	spent := func() int64 {
		if at.proxied != "" {
			return used.Load()
		}
		return 0
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Transport: transport, Jar: jar, Timeout: 30 * time.Second}

	// For its cookies: the listing answers nothing to a stranger.
	if _, err := e.get(ctx, client, "explore"); err != nil {
		return nil, spent(), err
	}
	var found []domain.Found
	var failed []error
	for _, tab := range at.tabs {
		clips, err := e.tab(ctx, client, region, tab)
		if ctx.Err() != nil {
			return found, spent(), ctx.Err()
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("tab %d: %w", tab, err))
		}
		found = append(found, clips...)
		if at.proxied != "" && spent() >= mostProxyBytes {
			failed = append(failed, errSpent)
			break
		}
	}
	return found, spent(), errors.Join(failed...)
}

// tab is one tab's clips, asked for again when TikTok refuses.
func (e *Explorer) tab(ctx context.Context, client *http.Client, region domain.Region, tab int) (found []domain.Found, err error) {
	for range tries {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(e.pause):
		}
		var body []byte
		if body, err = e.get(ctx, client, "api/explore/item_list/?"+places[region].query(tab)); err != nil {
			continue
		}
		if found, err = parse(body, region, domain.Categories[tab]); err == nil {
			return found, nil
		}
	}
	return nil, err
}

func leavingIn(country, proxy string) (*url.URL, error) {
	if proxy == "" {
		return nil, ErrNoProxy
	}
	u, err := url.Parse(proxy)
	if err != nil {
		// Not the error itself, which quotes the address and its password.
		return nil, errors.New("the proxy's address cannot be read")
	}
	if u.User != nil {
		password, _ := u.User.Password()
		u.User = url.UserPassword(u.User.Username()+country, password)
	}
	return u, nil
}

func (p place) query(tab int) string {
	return url.Values{
		"aid": {"1988"}, "app_name": {"tiktok_web"}, "device_platform": {"web_pc"}, "os": {"mac"},
		"count": {"20"}, "categoryType": {strconv.Itoa(tab)},
		"region": {p.country}, "language": {p.language}, "browser_language": {p.language + "-" + p.country},
	}.Encode()
}

func (e *Explorer) get(ctx context.Context, client *http.Client, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.base+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Referer", home)
	res, err := client.Do(req)
	if err != nil {
		return nil, withoutAddress(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tiktok answered %s", res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 16<<20))
}

// withoutAddress is the cause alone: a url.Error quotes what was asked for,
// and one from a proxy may quote the proxy.
func withoutAddress(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}

type metered struct {
	net.Conn
	used *atomic.Int64
}

func (m *metered) Read(b []byte) (int, error) {
	n, err := m.Conn.Read(b)
	m.used.Add(int64(n))
	return n, err
}

func (m *metered) Write(b []byte) (int, error) {
	n, err := m.Conn.Write(b)
	m.used.Add(int64(n))
	return n, err
}

type listing struct {
	Items []struct {
		ID     string          `json:"id"`
		Desc   string          `json:"desc"`
		Made   json.Number     `json:"createTime"`
		Ad     bool            `json:"isAd"`
		Photos json.RawMessage `json:"imagePost"`
		Author struct {
			Handle string `json:"uniqueId"`
			Name   string `json:"nickname"`
		} `json:"author"`
		Stats struct {
			Saves  json.Number `json:"collectCount"`
			Likes  json.Number `json:"diggCount"`
			Plays  json.Number `json:"playCount"`
			Shares json.Number `json:"shareCount"`
		} `json:"stats"`
		Video struct {
			Duration float64 `json:"duration"`
			Width    int     `json:"width"`
			Height   int     `json:"height"`
		} `json:"video"`
	} `json:"itemList"`
}

func parse(body []byte, region domain.Region, under domain.Genre) ([]domain.Found, error) {
	if len(body) == 0 {
		return nil, errors.New("an empty answer: tiktok refused")
	}
	var l listing
	if err := json.Unmarshal(body, &l); err != nil {
		return nil, fmt.Errorf("read the listing: %w", err)
	}
	// To some addresses it lists nothing, though the tab has clips.
	if len(l.Items) == 0 {
		return nil, errors.New("nothing listed")
	}
	out := make([]domain.Found, 0, len(l.Items))
	for _, i := range l.Items {
		found := domain.Found{
			Clip: domain.Clip{
				ID: i.ID, Handle: i.Author.Handle, ChannelName: i.Author.Name, Caption: i.Desc,
				Genre: domain.GenreOf(under, i.Desc), Region: region,
				Width: i.Video.Width, Height: i.Video.Height, DurationS: i.Video.Duration,
				Plays: number(i.Stats.Plays), Likes: number(i.Stats.Likes), Shares: number(i.Stats.Shares), Saves: number(i.Stats.Saves),
			},
			Ad:     i.Ad,
			Photos: len(i.Photos) > 0 && string(i.Photos) != "null",
		}
		if made := number(i.Made); made > 0 {
			found.PublishedAt = time.Unix(made, 0)
		}
		out = append(out, found)
	}
	return out, nil
}

// A count TikTok did not send is none.
func number(n json.Number) int64 {
	v, _ := n.Int64()
	return v
}
