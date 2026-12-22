package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/sync/singleflight"

	ingestv1 "github.com/lucnguyen/local-youtube/gen/go/ingest/v1"
)

// chart names one of YouTube's music charts the app offers.
//
// The charts are read from the playlists the "YouTube Music Global Charts"
// channel (UCrKZcyOJVWnJ60zM1XWllNw) publishes and refreshes. charts.youtube.com
// has an API of its own, but it answered 403 to every request made without the
// browser's session, and a playlist is a thing ingest already reads.
type chart string

const (
	chartTopVideos   chart = "top-videos"
	chartDailyVideos chart = "daily-videos"
	chartTopSongs    chart = "top-songs"
)

type chartRegion string

const (
	regionVietnam chartRegion = "vn"
	regionGlobal  chartRegion = "global"
	regionUS      chartRegion = "us"
)

type chartKey struct {
	chart  chart
	region chartRegion
}

func (k chartKey) fileName() string { return string(k.chart) + "-" + string(k.region) + ".json" }

// chartPlaylists is every chart this server answers for. A chart or region
// missing here is a 404, so adding one is a line here and nothing else.
var chartPlaylists = map[chartKey]string{
	{chartTopVideos, regionVietnam}:   "PL4fGSI1pDJn4FPCRZtojwqQro5GPY6cuV",
	{chartTopVideos, regionGlobal}:    "PL4fGSI1pDJn5kI81J1fYWK5eZRl1zJ5kM",
	{chartDailyVideos, regionVietnam}: "PL4fGSI1pDJn57DkisEwlIpcs9FAt5yudJ",
	{chartDailyVideos, regionGlobal}:  "PL4fGSI1pDJn6t3TXLGiiJdD-sZbrG3tG0",
	{chartTopSongs, regionVietnam}:    "PL4fGSI1pDJn4bRKr6tjRWaGlqRg_zY_is",
	{chartTopSongs, regionGlobal}:     "PL4fGSI1pDJn6puJdseH2Rt9sMvt9E2M4i",
	{chartTopVideos, regionUS}:        "PL4fGSI1pDJn69On1f-8NAvX_CYlx7QyZc",
	{chartDailyVideos, regionUS}:      "PL4fGSI1pDJn61unMfmrUSz68RT8IFFnks",
	{chartTopSongs, regionUS}:         "PL4fGSI1pDJn6O1LS0XSdF3RyO0Rq_LDeI",
}

const (
	// A weekly chart changes once a week and the daily one once a day; six
	// hours keeps the daily chart within a quarter of a day of YouTube's while
	// asking upstream at most four times a day per chart, and only when somebody
	// looks.
	chartTTL = 6 * time.Hour
	// The charts are a hundred long. The playlist reader pages; four pages is
	// far more than a hundred rows have ever needed and bounds a reader that
	// keeps handing back a token.
	chartMaxRows  = 100
	chartMaxPages = 4
)

// chartEdition is one order of the chart, as upstream gave it.
type chartEdition struct {
	// When upstream last confirmed this order.
	CheckedAt time.Time          `json:"checkedAt"`
	Title     string             `json:"title"`
	Videos    []externalVideoDTO `json:"videos"`
}

// chartRecord is what is kept of one chart: the order it has now, and the
// different order it had before, which is what a rank moved from.
//
// Previous is the last *different* order, not the last fetch: the cache is
// refreshed every few hours and a weekly chart changes once a week, so the
// last fetch is nearly always the same list and every row would read "no
// change".
type chartRecord struct {
	Current  chartEdition  `json:"current"`
	Previous *chartEdition `json:"previous,omitempty"`
}

// observe folds a fresh fetch into the record. Observing the same order twice
// only moves CheckedAt, so a refresh that finds nothing new keeps the movement
// the last change produced.
func (r chartRecord) observe(fetched chartEdition) chartRecord {
	if len(r.Current.Videos) == 0 {
		return chartRecord{Current: fetched}
	}
	if sameOrder(r.Current.Videos, fetched.Videos) {
		return chartRecord{Current: fetched, Previous: r.Previous}
	}
	previous := r.Current
	return chartRecord{Current: fetched, Previous: &previous}
}

func (r chartRecord) freshAt(now time.Time) bool {
	return now.Sub(r.Current.CheckedAt) < chartTTL
}

func sameOrder(a, b []externalVideoDTO) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID {
			return false
		}
	}
	return true
}

type chartEntryDTO struct {
	Rank int `json:"rank"`
	// The rank in the previous order, or zero when the video was not on it.
	// Meaningless when the chart has no previous order: see hasPrevious.
	PreviousRank int              `json:"previousRank"`
	Video        externalVideoDTO `json:"video"`
}

type chartDTO struct {
	Chart     string `json:"chart"`
	Region    string `json:"region"`
	Title     string `json:"title"`
	CheckedAt string `json:"checkedAt"`
	// False the first time a chart is seen: nothing to have moved from, so the
	// client draws no movement rather than calling every row new.
	HasPrevious bool            `json:"hasPrevious"`
	Entries     []chartEntryDTO `json:"entries"`
}

func chartToDTO(key chartKey, r chartRecord) chartDTO {
	before := map[string]int{}
	if r.Previous != nil {
		for i, v := range r.Previous.Videos {
			before[v.ID] = i + 1
		}
	}
	entries := make([]chartEntryDTO, 0, len(r.Current.Videos))
	for i, v := range r.Current.Videos {
		entries = append(entries, chartEntryDTO{Rank: i + 1, PreviousRank: before[v.ID], Video: v})
	}
	return chartDTO{
		Chart:       string(key.chart),
		Region:      string(key.region),
		Title:       r.Current.Title,
		CheckedAt:   r.Current.CheckedAt.UTC().Format(time.RFC3339),
		HasPrevious: r.Previous != nil,
		Entries:     entries,
	}
}

// chartStore keeps each chart's record on disk and refreshes it from upstream
// when it has gone stale.
type chartStore struct {
	dir    string
	now    func() time.Time
	logger *slog.Logger
	flight singleflight.Group
	// The refreshes running behind an answer, so a test can wait for them.
	behind sync.WaitGroup
}

func newChartStore(configDir string, logger *slog.Logger) *chartStore {
	return &chartStore{dir: filepath.Join(configDir, "charts"), now: time.Now, logger: logger}
}

type chartFetch func(ctx context.Context, playlistID string) (chartEdition, error)

// read returns the chart. A stale one is returned as it was kept and
// refreshed behind the answer: waiting for upstream was 1.9 s for whoever
// opened it first, and the chart moves daily at most. Only a chart never
// fetched waits, and its failure is returned.
func (s *chartStore) read(ctx context.Context, key chartKey, fetch chartFetch) (chartRecord, error) {
	kept := loadChartRecord(filepath.Join(s.dir, key.fileName()))
	if kept.freshAt(s.now()) {
		return kept, nil
	}
	if len(kept.Current.Videos) == 0 {
		return s.refresh(ctx, key, fetch)
	}
	s.behind.Add(1)
	go func() {
		defer s.behind.Done()
		if _, err := s.refresh(ctx, key, fetch); err != nil {
			s.logger.Warn("chart refresh failed, serving the kept one",
				"chart", key.chart, "region", key.region, "checkedAt", kept.Current.CheckedAt, "error", err)
		}
	}()
	return kept, nil
}

func (s *chartStore) refresh(ctx context.Context, key chartKey, fetch chartFetch) (chartRecord, error) {
	path := filepath.Join(s.dir, key.fileName())
	// One upstream request per chart however many viewers open it at once.
	// The refresh is detached from the caller's request: it outlives the
	// answer, and a caller leaving must not fail the others on the flight.
	got, err, _ := s.flight.Do(key.fileName(), func() (any, error) {
		edition, err := fetch(context.WithoutCancel(ctx), chartPlaylists[key])
		if err != nil {
			return chartRecord{}, err
		}
		edition.CheckedAt = s.now()
		var next chartRecord
		err = withFileLock(path, func() error {
			next = loadChartRecord(path).observe(edition)
			blob, err := json.Marshal(next)
			if err != nil {
				return err
			}
			return writeFileAtomic(path, blob)
		})
		return next, err
	})
	if err != nil {
		return chartRecord{}, err
	}
	return got.(chartRecord), nil
}

// loadChartRecord reads what was kept. A missing or unreadable file is an
// empty record: the chart is fetched again, which is the right answer to both.
func loadChartRecord(path string) chartRecord {
	raw, err := os.ReadFile(path)
	if err != nil {
		return chartRecord{}
	}
	var r chartRecord
	if json.Unmarshal(raw, &r) != nil {
		return chartRecord{}
	}
	return r
}

var errChartEmpty = errors.New("the chart's playlist came back empty")

// fetchChart reads a chart's playlist through ingest. The playlist reader
// degrades to an empty list when YouTube's answer stops parsing, and a chart
// is never really empty, so empty is a failure here rather than a chart.
func (g *Gateway) fetchChart(ctx context.Context, playlistID string) (chartEdition, error) {
	var edition chartEdition
	seen := map[string]bool{}
	token := ""
	for page := 0; page < chartMaxPages && len(edition.Videos) < chartMaxRows; page++ {
		resp, err := g.ingest.ListPlaylistVideos(ctx, connect.NewRequest(&ingestv1.ListPlaylistVideosRequest{
			PlaylistId: playlistID,
			PageToken:  token,
		}))
		if err != nil {
			return chartEdition{}, err
		}
		if page == 0 {
			edition.Title = resp.Msg.GetTitle()
		}
		// A playlist can list a video twice. A rank is a position of one video,
		// and the app keys its rows by id.
		for _, v := range externalVideosToDTOs(resp.Msg.GetVideos()) {
			if seen[v.ID] || len(edition.Videos) == chartMaxRows {
				continue
			}
			seen[v.ID] = true
			edition.Videos = append(edition.Videos, v)
		}
		token = resp.Msg.GetNextPageToken()
		if token == "" {
			break
		}
	}
	if len(edition.Videos) == 0 {
		return chartEdition{}, fmt.Errorf("%w: %s", errChartEmpty, playlistID)
	}
	return edition, nil
}

// handleChart answers GET /api/charts/{chart}?region=vn|global, one chart in
// rank order with where each row stood in the previous order. The region
// defaults to Vietnam, the household's.
func (g *Gateway) handleChart(w http.ResponseWriter, r *http.Request) {
	region := chartRegion(r.URL.Query().Get("region"))
	if region == "" {
		region = regionVietnam
	}
	key := chartKey{chart: chart(r.PathValue("chart")), region: region}
	if _, known := chartPlaylists[key]; !known {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such chart"})
		return
	}

	record, err := g.charts.read(r.Context(), key, g.fetchChart)
	if err != nil {
		if errors.Is(err, errChartEmpty) {
			g.logger.Error("chart unreadable", "chart", key.chart, "region", key.region, "error", err)
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		g.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, chartToDTO(key, record))
}
