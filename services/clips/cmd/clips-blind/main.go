// Command clips-blind sets up a blind comparison of feeds for a profile: today's
// choosing, a new one, and TikTok's own where the profile has an account there.
//
//	clips-blind deal PROFILE COUNT          prints what today's choosing gives; writes nothing
//	clips-blind load PROFILE TURNS FILE     fetches TikTok's clips and has the profile dealt one of each a turn
//
// FILE is {"tiktok": [clip…], "today": [id…], "new": [id…]}, each in the order
// its feed gave them.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lucnguyen/local-youtube/internal/mediaroot"
	"github.com/lucnguyen/local-youtube/services/clips/internal/adapter/media"
	"github.com/lucnguyen/local-youtube/services/clips/internal/adapter/postgres"
	"github.com/lucnguyen/local-youtube/services/clips/internal/adapter/ytdlp"
	"github.com/lucnguyen/local-youtube/services/clips/internal/domain"
)

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		slog.Error("clips-blind", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) < 3 {
		return errors.New("deal PROFILE COUNT | load PROFILE TURNS FILE")
	}
	count, err := strconv.Atoi(args[2])
	if err != nil {
		return err
	}
	config, err := pgxpool.ParseConfig(cmp.Or(os.Getenv("CLIPS_DATABASE_URL"), "postgres://clips_svc:clips_dev@localhost:5432/localyoutube?search_path=clips"))
	if err != nil {
		return err
	}
	if args[0] == "deal" {
		config.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	}
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return err
	}
	defer db.Close()
	switch {
	case args[0] == "deal":
		return deal(ctx, postgres.New(db), args[1], count)
	case args[0] == "load" && len(args) == 4:
		return load(ctx, db, args[1], count, args[3])
	}
	return fmt.Errorf("no such command: %q", args)
}

func deal(ctx context.Context, shelf *postgres.Repo, profile string, count int) error {
	taste, err := shelf.Taste(ctx, profile)
	if err != nil {
		return err
	}
	ready, err := shelf.ReadyFor(ctx, profile)
	if err != nil {
		return err
	}
	seen, err := shelf.LastSeen(ctx, profile, domain.LooksBack)
	if err != nil {
		return err
	}
	pool := slices.DeleteFunc(slices.Clone(ready), taste.Hides)
	return json.NewEncoder(os.Stdout).Encode(map[string][]domain.Clip{
		"Pool": pool,
		"Next": domain.Clips(domain.Choose(ready, taste, seen, count, rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())))),
	})
}

type feeds struct {
	TikTok []domain.Clip `json:"tiktok"`
	Today  []string      `json:"today"`
	New    []string      `json:"new"`
}

func load(ctx context.Context, db *pgxpool.Pool, profile string, most int, file string) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var from feeds
	if err := json.Unmarshal(raw, &from); err != nil {
		return err
	}
	shelf := postgres.New(db)
	if left, err := shelf.Blind(ctx, profile); err != nil || len(left) > 0 {
		return errors.Join(err, fmt.Errorf("%d clips of a comparison are still to be watched", len(left)))
	}
	ready, err := shelf.ReadyFor(ctx, profile)
	if err != nil {
		return err
	}
	here := map[string]bool{}
	for _, clip := range ready {
		here[clip.ID] = true
	}
	rows, err := db.Query(ctx, `SELECT clip_id FROM views WHERE user_id = $1`, profile)
	if err != nil {
		return err
	}
	seen, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	if from.TikTok, err = placed(ctx, shelf, from.TikTok); err != nil {
		return err
	}
	// One seen here before is not seen for the first time in the comparison.
	from.TikTok = slices.DeleteFunc(from.TikTok, func(clip domain.Clip) bool {
		return clip.ForChildren() || !domain.LongEnough(clip.DurationS) || slices.Contains(seen, clip.ID)
	})
	unready := func(id string) bool { return !here[id] }
	queues := map[string][]string{"today": slices.DeleteFunc(from.Today, unready), "new": slices.DeleteFunc(from.New, unready)}

	came := fetched(ctx, from.TikTok, here, most)
	for _, clip := range from.TikTok {
		if _, ok := came[clip.ID]; ok || here[clip.ID] {
			queues["tiktok"] = append(queues["tiktok"], clip.ID)
		}
	}
	if len(from.TikTok) > 0 && len(queues["tiktok"]) == 0 {
		return errors.New("none of TikTok's clips could be fetched")
	}
	ids, sources := turns(queues, most, rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())))

	// All at once, or a clip TikTok chose would be dealt to somebody as ours.
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	inTx := postgres.New(tx)
	for _, id := range ids {
		if got, ok := came[id]; ok {
			if _, err := inTx.Add(ctx, []domain.Clip{got.Clip}); err != nil {
				return err
			}
			if err := inTx.Fetched(ctx, got.Clip, got.bytes); err != nil {
				return err
			}
		}
	}
	if err := inTx.Compare(ctx, profile, ids, sources); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	slog.Info("dealt blind", "profile", profile, "clips", len(ids), "each", len(ids)/len(queues), "fetched", len(came))
	return nil
}

// placed gives each clip the country and genre its channel is known for, else
// what its own words say.
func placed(ctx context.Context, shelf *postgres.Repo, clips []domain.Clip) ([]domain.Clip, error) {
	var handles []string
	for _, clip := range clips {
		handles = append(handles, clip.Handle)
	}
	channels, err := shelf.Channels(ctx, handles)
	if err != nil {
		return nil, err
	}
	for i, clip := range clips {
		clips[i].Genre = domain.GenreOf(domain.Trending, clip.Caption)
		for _, channel := range channels {
			if channel.Handle == clip.Handle {
				clips[i].Region, clips[i].Genre = channel.Region, channel.Genre
			}
		}
	}
	return clips, nil
}

type arrival struct {
	domain.Clip
	bytes int64
}

// fetched brings clips as the keeper does, two at a time, until there are
// enough with those already here.
func fetched(ctx context.Context, clips []domain.Clip, here map[string]bool, enough int) map[string]arrival {
	library, _ := mediaroot.Resolve(cmp.Or(os.Getenv("CONFIG_DIR"), "./data"), cmp.Or(os.Getenv("MEDIA_ROOT"), "./media"))
	files := media.New(library, ytdlp.New(cmp.Or(os.Getenv("YTDLP_PATH"), "yt-dlp"), slog.Default()))
	out := map[string]arrival{}
	var mu sync.Mutex
	has := 0
	next := make(chan domain.Clip)
	var workers sync.WaitGroup
	for range 2 {
		workers.Go(func() {
			for clip := range next {
				got, bytes, err := files.Fetch(ctx, clip)
				mu.Lock()
				if err != nil {
					slog.Warn("fetch", "clip", clip.ID, "error", err)
				} else {
					out[clip.ID] = arrival{got, bytes}
					has++
				}
				mu.Unlock()
			}
		})
	}
	for _, clip := range clips {
		mu.Lock()
		full := has >= enough
		if here[clip.ID] {
			has++
		}
		mu.Unlock()
		if full {
			break
		}
		if !here[clip.ID] {
			next <- clip
		}
	}
	close(next)
	workers.Wait()
	return out
}

// turns is one clip of each queue at a time, the queues in a fresh order every
// turn. A clip in several goes to one of them by lot, so that it is seen once.
func turns(queues map[string][]string, most int, random *rand.Rand) (ids, sources []string) {
	names := slices.Sorted(maps.Keys(queues))
	wanting := map[string][]string{}
	for _, name := range names {
		for _, id := range queues[name] {
			if !slices.Contains(wanting[id], name) {
				wanting[id] = append(wanting[id], name)
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(wanting)) {
		wanting[id] = []string{wanting[id][random.IntN(len(wanting[id]))]}
	}
	own := map[string][]string{}
	for _, name := range names {
		for _, id := range queues[name] {
			if wanting[id][0] == name && !slices.Contains(own[name], id) {
				own[name] = append(own[name], id)
			}
		}
		most = min(most, len(own[name]))
	}
	for turn := range most {
		random.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
		for _, name := range names {
			ids, sources = append(ids, own[name][turn]), append(sources, name)
		}
	}
	return ids, sources
}
