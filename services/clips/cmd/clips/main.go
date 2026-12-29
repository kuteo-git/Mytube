// Command clips finds short TikTok videos, keeps the next ones on disk and
// serves them, and the choosing of them, to the gateway.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	"github.com/lucnguyen/local-youtube/gen/go/catalog/v1/catalogv1connect"
	"github.com/lucnguyen/local-youtube/gen/go/clips/v1/clipsv1connect"
	"github.com/lucnguyen/local-youtube/internal/mediaroot"
	"github.com/lucnguyen/local-youtube/internal/proxycfg"
	"github.com/lucnguyen/local-youtube/services/clips/internal/adapter/catalog"
	"github.com/lucnguyen/local-youtube/services/clips/internal/adapter/media"
	"github.com/lucnguyen/local-youtube/services/clips/internal/adapter/postgres"
	"github.com/lucnguyen/local-youtube/services/clips/internal/adapter/rpc"
	"github.com/lucnguyen/local-youtube/services/clips/internal/adapter/tiktok"
	"github.com/lucnguyen/local-youtube/services/clips/internal/adapter/ytdlp"
	"github.com/lucnguyen/local-youtube/services/clips/internal/domain"
	"github.com/lucnguyen/local-youtube/services/clips/internal/usecase"
)

// Read beside the explore pages asked for through the proxy, a few tabs each:
// the American one answers nothing under games, sport and news, and nothing at
// all on some days. Each channel gave its newest clips on 2026-12-29; a handle
// that is somebody else's gives one, years old.
var channels = map[domain.Region]map[domain.Genre][]string{
	domain.US: {
		domain.Music:         {"billboard", "rollingstone", "genius"},
		domain.Comedy:        {"comedycentral", "nbcsnl", "fallontonight"},
		domain.Tech:          {"openai", "wired", "mkbhd"},
		domain.Knowledge:     {"sciencechannel", "nasa", "natgeo"},
		domain.Games:         {"ign", "xbox", "playstation"},
		domain.News:          {"cnn", "nbcnews", "apnews"},
		domain.Sport:         {"espn", "nba", "nfl", "ufc"},
		domain.Food:          {"tasty", "foodnetwork"},
		domain.Entertainment: {"netflix", "vanityfair", "hbomax"},
		domain.Animals:       {"thedodo", "sandiegozoo"},
		domain.Cars:          {"topgear", "motortrend", "donutmedia"},
		domain.Life:          {"archdigest", "apartmenttherapy"},
		domain.Beauty:        {"allure", "sephora"},
		domain.Fashion:       {"voguemagazine"},
		domain.Animation:     {"crunchyroll"},
	},
	domain.KR: {
		domain.Music:         {"bts_official_bighit", "aespa_official", "weverseofficial"},
		domain.Entertainment: {"netflixkr", "disneypluskr", "tvn_joy", "sbsnow_official"},
		domain.Sport:         {"kbo.official", "kbl_official"},
		domain.Fashion:       {"wkorea", "harpersbazaarkorea", "marieclairekorea"},
		domain.Life:          {"visitseoul", "everland_official"},
	},
	domain.JP: {
		domain.Music:         {"yoasobi_ayase_ikura", "nogizaka46_official", "avex_official"},
		domain.Entertainment: {"netflixjapan", "fujitv_official", "ntv_official"},
		domain.News:          {"nhk_news", "tbsnewsdig", "mainichi_news"},
		domain.Sport:         {"jfa_samuraiblue", "dazn_jpn"},
		domain.Games:         {"playstation_jp"},
		domain.Tech:          {"gizmodojapan"},
		domain.Food:          {"kurashiru.com"},
		domain.Fashion:       {"ginza_magazine", "harpersbazaarjapan"},
		domain.Animation:     {"aniplex_official", "kadokawa_anime"},
	},
}

func channelSources() (out []usecase.ChannelSource) {
	for region, genres := range channels {
		for genre, handles := range genres {
			for _, handle := range handles {
				out = append(out, usecase.ChannelSource{Handle: handle, Region: region, Genre: genre})
			}
		}
	}
	return out
}

// tikTok is the explore page and yt-dlp's channels, as one listing.
type tikTok struct {
	*tiktok.Explorer
	ytdlp.YtDlp
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	var (
		addr        = env("CLIPS_ADDR", ":8189")
		databaseURL = env("CLIPS_DATABASE_URL",
			"postgres://clips_svc:clips_dev@localhost:5432/localyoutube?search_path=clips")
		catalogURL = env("CATALOG_URL", "http://localhost:8181")
		configDir  = env("CONFIG_DIR", "./data")
		root       = env("CLIPS_ROOT", "./clips")
		// Apart from the library's own limit, which counts YouTube's videos.
		maxBytes, err = strconv.ParseInt(env("CLIPS_MAX_BYTES", "4294967296"), 10, 64)
	)
	if err != nil || maxBytes <= 0 {
		logger.Error("CLIPS_MAX_BYTES is no size", "value", os.Getenv("CLIPS_MAX_BYTES"))
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		logger.Error("connect to postgres", "error", err)
		os.Exit(1)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		logger.Error("ping postgres", "error", err)
		os.Exit(1)
	}

	// h2c so this client speaks HTTP/2 to catalog without TLS on the LAN.
	catalogHTTP := &http.Client{
		Transport: &http2.Transport{
			AllowHTTP: true,
			DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, addr)
			},
		},
		Timeout: 10 * time.Second,
	}

	proxy := proxycfg.New(configDir)
	repo := postgres.New(pool)
	download := ytdlp.New(env("YTDLP_PATH", "yt-dlp"), logger)
	library, _ := mediaroot.Resolve(configDir, env("MEDIA_ROOT", "./media"))
	files := media.New(root, library, download)
	if !files.There() {
		logger.Warn("the clips' folder is not there: none are fetched until it is", "root", root)
	}
	keeper := usecase.NewKeeper(repo,
		tikTok{tiktok.New(func() string { return proxy.URLFor(proxycfg.Clips) }), download},
		files, channelSources(), maxBytes, time.Now, logger)
	clips := usecase.NewClips(repo, catalog.New(catalogv1connect.NewCatalogServiceClient(catalogHTTP, catalogURL)), keeper.Wake, logger)
	go keeper.Run(ctx)

	mux := http.NewServeMux()
	mux.Handle(clipsv1connect.NewClipsServiceHandler(rpc.NewServer(clips), connect.WithInterceptors(rpc.RequireProfile())))
	mux.Handle("GET /media/", http.StripPrefix("/media", files))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})

	httpServer := &http.Server{
		Addr:              addr,
		Handler:           h2c.NewHandler(mux, &http2.Server{}),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	go func() {
		logger.Info("clips service listening", "addr", addr, "root", root, "max_bytes", maxBytes)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("serve", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("shutdown", "error", err)
	}
}
