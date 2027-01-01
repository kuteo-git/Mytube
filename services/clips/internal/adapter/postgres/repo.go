// Package postgres keeps the clips, and what each profile did with them, in
// the clips schema.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/lucnguyen/local-youtube/services/clips/internal/domain"
	"github.com/lucnguyen/local-youtube/services/clips/internal/usecase"
)

// DB is what both a pool and a transaction offer, so the integration test can
// run inside a transaction it rolls back.
type DB interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type Repo struct{ db DB }

func New(db DB) *Repo { return &Repo{db: db} }

const columns = `c.id, c.handle, c.channel_name, c.caption, c.genre, c.region, c.width, c.height, c.duration_s,
	c.plays, c.likes, c.shares, c.saves, coalesce(c.published_at, 'epoch'), c.ready_at IS NOT NULL, c.caption_language, c.plays >= most.plays`

// The views from which a clip is among the most viewed tenth of its region,
// seen or not.
const mostViewed = `(SELECT region, percentile_disc(0.9) WITHIN GROUP (ORDER BY plays) AS plays FROM clips GROUP BY region) most`

func scan(row pgx.CollectableRow) (c domain.Clip, err error) {
	err = row.Scan(&c.ID, &c.Handle, &c.ChannelName, &c.Caption, &c.Genre, &c.Region, &c.Width, &c.Height, &c.DurationS,
		&c.Plays, &c.Likes, &c.Shares, &c.Saves, &c.PublishedAt, &c.Ready, &c.CaptionLanguage, &c.MostViewed)
	if c.PublishedAt.Unix() == 0 {
		c.PublishedAt = time.Time{}
	}
	return c, err
}

func (r *Repo) clips(ctx context.Context, what, rest string, args ...any) ([]domain.Clip, error) {
	return list(ctx, r.db, what, scan, `SELECT `+columns+` FROM clips c JOIN `+mostViewed+` ON most.region = c.region `+rest, args...)
}

func list[T any](ctx context.Context, db DB, what string, scan pgx.RowToFunc[T], sql string, args ...any) ([]T, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err == nil {
		var out []T
		if out, err = pgx.CollectRows(rows, scan); err == nil {
			return out, nil
		}
	}
	return nil, fmt.Errorf("%s: %w", what, err)
}

func (r *Repo) exec(ctx context.Context, what, sql string, args ...any) error {
	if _, err := r.db.Exec(ctx, sql, args...); err != nil {
		// A mark left on a clip that is not here.
		if broken := (*pgconn.PgError)(nil); errors.As(err, &broken) && broken.Code == "23503" {
			return domain.ErrNotFound
		}
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

// ----- what a profile is shown

// A clip in a blind comparison is dealt by it alone, and one that TikTok chose
// for a profile is no other's.
const unseen = `NOT EXISTS (SELECT FROM views v WHERE v.clip_id = c.id AND (v.user_id = $1 OR $1 = ''))
	AND NOT EXISTS (SELECT FROM blind b WHERE b.clip_id = c.id AND (b.user_id = $1 OR b.source = 'tiktok'))`

func (r *Repo) ReadyFor(ctx context.Context, userID string) ([]domain.Clip, error) {
	return r.clips(ctx, "clips ready", `WHERE c.ready_at IS NOT NULL AND `+unseen, userID)
}

func (r *Repo) Blind(ctx context.Context, userID string) ([]domain.Clip, error) {
	return r.clips(ctx, "clips compared blind", `JOIN blind b ON b.clip_id = c.id AND b.user_id = $1
		WHERE c.ready_at IS NOT NULL AND NOT EXISTS (SELECT FROM views v WHERE v.clip_id = c.id AND v.user_id = $1) ORDER BY b.at`, userID)
}

// Compare has a profile dealt the clips blind, from each source's in turn.
func (r *Repo) Compare(ctx context.Context, userID string, ids, sources []string) error {
	return r.exec(ctx, "keep a blind comparison", `INSERT INTO blind (user_id, clip_id, at, source)
		SELECT $1, clip_id, at, source FROM unnest($2::text[], $3::text[]) WITH ORDINALITY AS dealt (clip_id, source, at)`, userID, ids, sources)
}

func (r *Repo) Unseen(ctx context.Context, userID string) ([]domain.Clip, error) {
	return r.clips(ctx, "clips unseen", `WHERE `+unseen+` AND (c.ready_at IS NOT NULL
		OR c.refusals < 3 AND c.found_at > now() - interval '14 days')`, userID)
}

func (r *Repo) LastSeen(ctx context.Context, userID string, n int) ([]domain.Clip, error) {
	return r.clips(ctx, "clips last seen", `JOIN (
			SELECT clip_id, last_at FROM views WHERE user_id = $1 ORDER BY last_at DESC LIMIT $2
		) v ON v.clip_id = c.id ORDER BY v.last_at`, userID, n)
}

func (r *Repo) ByID(ctx context.Context, ids []string) ([]domain.Clip, error) {
	return r.clips(ctx, "clips by id", `JOIN unnest($1::text[]) WITH ORDINALITY AS asked (id, at) USING (id) ORDER BY asked.at`, ids)
}

func (r *Repo) Offered(ctx context.Context, userID string, picks []domain.Pick) error {
	ids := make([]string, len(picks))
	feeling, seconds := make([]*float64, len(picks)), make([]*float64, len(picks))
	for i, p := range picks {
		ids[i] = p.ID
		// Neither way chose a clip without them, and none is to be judged by it.
		if p.Odds != nil {
			byFeeling, bySeconds := p.Odds[domain.ByFeeling], p.Odds[domain.BySeconds]
			feeling[i], seconds[i] = &byFeeling, &bySeconds
		}
	}
	return r.exec(ctx, "mark clips offered", `INSERT INTO offers (user_id, clip_id, odds_feeling, odds_seconds)
		SELECT $1, * FROM unnest($2::text[], $3::float8[], $4::float8[])
		ON CONFLICT (user_id, clip_id) DO UPDATE SET at = now(), odds_feeling = excluded.odds_feeling, odds_seconds = excluded.odds_seconds`,
		userID, ids, feeling, seconds)
}

func (r *Repo) Mark(ctx context.Context, userID string, clips []domain.Clip) ([]domain.MarkedClip, error) {
	out := make([]domain.MarkedClip, len(clips))
	at := map[string]int{}
	ids := make([]string, len(clips))
	for i, c := range clips {
		out[i].Clip, at[c.ID], ids[i] = c, i, c.ID
	}
	_, err := list(ctx, r.db, "marks on clips", func(row pgx.CollectableRow) (struct{}, error) {
		var id string
		var liked *bool
		var saved, followed bool
		if err := row.Scan(&id, &liked, &saved, &followed); err != nil {
			return struct{}{}, err
		}
		out[at[id]].Mark = domain.Mark{Reaction: reaction(liked), Saved: saved, Followed: followed}
		return struct{}{}, nil
	}, `SELECT c.id, r.liked, s.clip_id IS NOT NULL, f.handle IS NOT NULL
		FROM clips c
		LEFT JOIN reactions r ON r.clip_id = c.id AND r.user_id = $1
		LEFT JOIN saved s ON s.clip_id = c.id AND s.user_id = $1
		LEFT JOIN follows f ON f.handle = c.handle AND f.user_id = $1
		WHERE c.id = ANY ($2)`, userID, ids)
	return out, err
}

func reaction(liked *bool) domain.Reaction {
	switch {
	case liked == nil:
		return domain.NoReaction
	case *liked:
		return domain.Like
	default:
		return domain.Dislike
	}
}

// ----- what a profile likes

// remembered is how many of the last clips a taste is learned from: likings
// change, and what was skipped in spring says little in winter.
const remembered = 500

// leanColumn is a domain.Lean as tastes.lean holds it, and the weekly report
// reads it.
type leanColumn struct {
	Regions map[domain.Region]int `json:"regions"`
	Genres  map[domain.Genre]int  `json:"genres"`
}

func (r *Repo) Taste(ctx context.Context, userID string) (domain.Taste, error) {
	var genres []domain.Genre
	var regions []domain.Region
	var lean leanColumn
	var readAt time.Time
	err := r.db.QueryRow(ctx, `SELECT genres, regions, coalesce(lean, '{}'), coalesce(lean_at, 'epoch') FROM tastes WHERE user_id = $1`, userID).
		Scan(&genres, &regions, &lean, &readAt)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return domain.Taste{}, fmt.Errorf("a profile's genres, regions and lean: %w", err)
	}
	followed, err := list(ctx, r.db, "channels followed", pgx.RowTo[string], `SELECT handle FROM follows WHERE user_id = $1`, userID)
	if err != nil {
		return domain.Taste{}, err
	}
	disliked, err := list(ctx, r.db, "channels disliked", pgx.RowTo[string],
		`SELECT DISTINCT c.handle FROM reactions r JOIN clips c ON c.id = r.clip_id WHERE r.user_id = $1 AND NOT r.liked`, userID)
	if err != nil {
		return domain.Taste{}, err
	}
	seen, err := list(ctx, r.db, "clips watched", func(row pgx.CollectableRow) (w domain.Watched, err error) {
		var liked *bool
		err = row.Scan(&w.Region, &w.Genre, &w.Handle, &w.WatchedS, &w.DurationS, &liked, &w.Saved)
		w.Reaction = reaction(liked)
		return w, err
	}, `SELECT c.region, c.genre, c.handle, v.watched_s, c.duration_s, r.liked, s.clip_id IS NOT NULL
		FROM views v
		JOIN clips c ON c.id = v.clip_id
		LEFT JOIN reactions r USING (user_id, clip_id)
		LEFT JOIN saved s USING (user_id, clip_id)
		WHERE v.user_id = $1 ORDER BY v.last_at DESC LIMIT $2`, userID, remembered)
	if err != nil {
		return domain.Taste{}, err
	}
	return domain.NewTaste(genres, regions, followed, disliked, seen, domain.Lean{Regions: lean.Regions, Genres: lean.Genres, ReadAt: readAt}), nil
}

// KeepLean guesses the genres with the first lean, and never replaces those
// there are: a guess made late must not undo a choice.
func (r *Repo) KeepLean(ctx context.Context, userID string, lean domain.Lean) error {
	return r.exec(ctx, "keep a lean", `INSERT INTO tastes (user_id, genres, lean, lean_at) VALUES ($1, $2, $3, now())
		ON CONFLICT (user_id) DO UPDATE SET lean = excluded.lean, lean_at = excluded.lean_at,
			genres = CASE WHEN tastes.lean_at IS NULL AND NOT tastes.chosen AND tastes.genres = '{}' THEN excluded.genres ELSE tastes.genres END`,
		userID, keys(lean.Guess()), leanColumn{lean.Regions, lean.Genres})
}

func (r *Repo) ChooseGenres(ctx context.Context, userID string, genres []domain.Genre) error {
	return r.exec(ctx, "choose genres", `INSERT INTO tastes (user_id, genres, chosen) VALUES ($1, $2, true)
		ON CONFLICT (user_id) DO UPDATE SET genres = excluded.genres, chosen = true`, userID, keys(genres))
}

func (r *Repo) ChooseRegions(ctx context.Context, userID string, regions []domain.Region) error {
	return r.exec(ctx, "choose regions", `INSERT INTO tastes (user_id, genres, regions) VALUES ($1, '{}', $2)
		ON CONFLICT (user_id) DO UPDATE SET regions = excluded.regions`, userID, keys(regions))
}

func keys[K ~string](of []K) []string {
	out := make([]string, len(of))
	for i, k := range of {
		out[i] = string(k)
	}
	return out
}

// ----- what a profile did

func (r *Repo) RecordView(ctx context.Context, v domain.View) error {
	return r.exec(ctx, "record a view", `INSERT INTO views (user_id, clip_id, watched_s, loops, odds_feeling, odds_seconds)
		SELECT $1, $2, $3, $4, o.odds_feeling, o.odds_seconds
		FROM (SELECT) one LEFT JOIN offers o ON o.user_id = $1 AND o.clip_id = $2 AND NOT $5
		ON CONFLICT (user_id, clip_id) DO UPDATE SET watched_s = greatest(views.watched_s, excluded.watched_s),
			loops = greatest(views.loops, excluded.loops), last_at = now()`, v.UserID, v.ClipID, v.WatchedS, v.Loops, v.Picked)
}

func (r *Repo) SetReaction(ctx context.Context, userID, clipID string, to domain.Reaction) error {
	if to == domain.NoReaction {
		return r.exec(ctx, "take a reaction back", `DELETE FROM reactions WHERE user_id = $1 AND clip_id = $2`, userID, clipID)
	}
	return r.exec(ctx, "react to a clip", `INSERT INTO reactions (user_id, clip_id, liked) VALUES ($1, $2, $3)
		ON CONFLICT (user_id, clip_id) DO UPDATE SET liked = excluded.liked, at = now()`, userID, clipID, to == domain.Like)
}

func (r *Repo) SetSaved(ctx context.Context, userID, clipID string, saved bool) error {
	if !saved {
		return r.exec(ctx, "unsave a clip", `DELETE FROM saved WHERE user_id = $1 AND clip_id = $2`, userID, clipID)
	}
	return r.exec(ctx, "save a clip", `INSERT INTO saved (user_id, clip_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, userID, clipID)
}

func (r *Repo) Saved(ctx context.Context, userID string, limit, offset int) ([]domain.Clip, error) {
	return r.clips(ctx, "clips saved", `JOIN saved s ON s.clip_id = c.id
		WHERE s.user_id = $1 AND c.ready_at IS NOT NULL ORDER BY s.at DESC, c.id LIMIT $2 OFFSET $3`, userID, limit, offset)
}

// SetFollowed takes only a channel some clip here is from: its clips say what
// it is called, where it is and what it makes.
func (r *Repo) SetFollowed(ctx context.Context, userID, handle string, followed bool) error {
	if !followed {
		return r.exec(ctx, "unfollow a channel", `DELETE FROM follows WHERE user_id = $1 AND handle = $2`, userID, handle)
	}
	done, err := r.db.Exec(ctx, `INSERT INTO follows (user_id, handle, name)
		SELECT $1, handle, channel_name FROM clips WHERE handle = $2 ORDER BY found_at DESC LIMIT 1
		ON CONFLICT (user_id, handle) DO UPDATE SET name = excluded.name`, userID, handle)
	if err != nil {
		return fmt.Errorf("follow a channel: %w", err)
	}
	if done.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *Repo) Followed(ctx context.Context, userID string) ([]domain.Channel, error) {
	return list(ctx, r.db, "channels followed", pgx.RowToStructByPos[domain.Channel],
		`SELECT handle, name FROM follows WHERE user_id = $1 ORDER BY at DESC`, userID)
}

func (r *Repo) DeleteUserData(ctx context.Context, userID string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, table := range []string{"blind", "views", "offers", "reactions", "saved", "follows", "tastes"} {
		if _, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE user_id = $1`, userID); err != nil {
			return fmt.Errorf("forget a profile's %s: %w", table, err)
		}
	}
	return tx.Commit(ctx)
}

// ----- the stock

func (r *Repo) Watchers(ctx context.Context) ([]usecase.Watcher, error) {
	return list(ctx, r.db, "who watches clips", pgx.RowToStructByPos[usecase.Watcher],
		`SELECT t.user_id, coalesce(max(v.last_at), t.opened_at) FROM tastes t LEFT JOIN views v USING (user_id)
		GROUP BY t.user_id ORDER BY 2 DESC`)
}

// Add keeps what is new and brings the counts of the rest up to date.
func (r *Repo) Add(ctx context.Context, clips []domain.Clip) (int, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	added := 0
	for _, c := range clips {
		var published *time.Time
		if !c.PublishedAt.IsZero() {
			published = &c.PublishedAt
		}
		var isNew bool
		if err := tx.QueryRow(ctx, `INSERT INTO clips
				(id, handle, channel_name, caption, genre, region, width, height, duration_s, plays, likes, shares, saves, published_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
			ON CONFLICT (id) DO UPDATE SET plays = excluded.plays, likes = excluded.likes, shares = excluded.shares, saves = excluded.saves
			RETURNING xmax = 0`,
			c.ID, c.Handle, c.ChannelName, c.Caption, string(c.Genre), string(c.Region), c.Width, c.Height, c.DurationS,
			c.Plays, c.Likes, c.Shares, c.Saves, published).Scan(&isNew); err != nil {
			return 0, fmt.Errorf("add clip %s: %w", c.ID, err)
		}
		if isNew {
			added++
		}
	}
	return added, tx.Commit(ctx)
}

func (r *Repo) Fetched(ctx context.Context, c domain.Clip, bytes int64) error {
	return r.exec(ctx, "shelve a clip", `UPDATE clips SET ready_at = now(), bytes = $2, width = $3, height = $4, duration_s = $5,
		caption_language = $6, refusals = 0 WHERE id = $1`, c.ID, bytes, c.Width, c.Height, c.DurationS, c.CaptionLanguage)
}

func (r *Repo) Refused(ctx context.Context, id string) error {
	return r.exec(ctx, "count a refusal", `UPDATE clips SET refusals = refusals + 1 WHERE id = $1`, id)
}

func (r *Repo) OnDisk(ctx context.Context) (map[string]bool, error) {
	ids, err := list(ctx, r.db, "clips on disk", pgx.RowTo[string], `SELECT id FROM clips WHERE ready_at IS NOT NULL`)
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}

// Spare is what may go: seen by somebody, or two days unseen, and in nobody's
// queue. Six hours on disk at least, for a clip one profile has seen may be
// fetched again for another, and would be the first to go again.
func (r *Repo) Spare(ctx context.Context) ([]domain.Spare, error) {
	return list(ctx, r.db, "clips to spare", pgx.RowToStructByPos[domain.Spare], `SELECT id, bytes, coalesce(seen_at, ready_at), seen_at IS NOT NULL FROM (
			SELECT c.id, c.bytes, c.ready_at, (SELECT max(last_at) FROM views WHERE clip_id = c.id) AS seen_at
			FROM clips c
			WHERE c.ready_at < now() - interval '6 hours'
				AND NOT EXISTS (SELECT FROM saved WHERE clip_id = c.id)
				AND NOT EXISTS (SELECT FROM blind b WHERE b.clip_id = c.id AND NOT EXISTS (
					SELECT FROM views v WHERE v.clip_id = b.clip_id AND v.user_id = b.user_id))
				AND NOT EXISTS (
					SELECT FROM offers o WHERE o.clip_id = c.id AND o.at > now() - interval '1 day' AND NOT EXISTS (
						SELECT FROM views v WHERE v.clip_id = o.clip_id AND v.user_id = o.user_id AND v.last_at >= o.at))
		) c
		WHERE seen_at < now() - interval '1 hour' OR seen_at IS NULL AND ready_at < now() - interval '2 days'`)
}

func (r *Repo) Gone(ctx context.Context, id string) error {
	return r.exec(ctx, "take a clip off the shelf", `UPDATE clips SET ready_at = NULL, bytes = 0 WHERE id = $1`, id)
}

func (r *Repo) Forget(ctx context.Context) error {
	if err := r.exec(ctx, "forget old clips", `DELETE FROM clips c
		WHERE ready_at IS NULL AND found_at < now() - interval '30 days'
			AND NOT EXISTS (SELECT FROM views WHERE clip_id = c.id)
			AND NOT EXISTS (SELECT FROM reactions WHERE clip_id = c.id)
			AND NOT EXISTS (SELECT FROM saved WHERE clip_id = c.id)`); err != nil {
		return err
	}
	if err := r.exec(ctx, "forget old offers", `DELETE FROM offers WHERE at < now() - interval '1 day'`); err != nil {
		return err
	}
	return r.exec(ctx, "forget old sweeps", `DELETE FROM sweeps WHERE at < now() - interval '30 days'`)
}

func (r *Repo) Channels(ctx context.Context, handles []string) ([]usecase.ChannelSource, error) {
	return list(ctx, r.db, "channels to read", pgx.RowToStructByPos[usecase.ChannelSource],
		`SELECT handle, mode() WITHIN GROUP (ORDER BY region), mode() WITHIN GROUP (ORDER BY genre)
		FROM clips WHERE handle = ANY ($1) GROUP BY handle ORDER BY handle`, handles)
}

func (r *Repo) AllChannels(ctx context.Context) ([]usecase.ChannelSource, error) {
	return list(ctx, r.db, "channels known", pgx.RowToStructByPos[usecase.ChannelSource],
		`SELECT handle, mode() WITHIN GROUP (ORDER BY region), mode() WITHIN GROUP (ORDER BY genre)
		FROM clips GROUP BY handle ORDER BY handle`)
}

func (r *Repo) Asked(ctx context.Context) (map[string]time.Time, error) {
	type read struct {
		handle string
		at     time.Time
	}
	reads, err := list(ctx, r.db, "channels asked", func(row pgx.CollectableRow) (x read, err error) {
		return x, row.Scan(&x.handle, &x.at)
	}, `SELECT handle, at FROM channel_reads`)
	out := make(map[string]time.Time, len(reads))
	for _, x := range reads {
		out[x.handle] = x.at
	}
	return out, err
}

func (r *Repo) NoteAsked(ctx context.Context, handle string, at time.Time) error {
	return r.exec(ctx, "note a channel asked", `INSERT INTO channel_reads (handle, at) VALUES ($1, $2)
		ON CONFLICT (handle) DO UPDATE SET at = excluded.at`, handle, at)
}

func (r *Repo) Swept(ctx context.Context, region domain.Region, proxyBytes int64) error {
	return r.exec(ctx, "note a sweep", `INSERT INTO sweeps (region, proxy_bytes) VALUES ($1, $2)`, string(region), proxyBytes)
}

func (r *Repo) LastSweep(ctx context.Context, region domain.Region) (at time.Time, err error) {
	err = r.db.QueryRow(ctx, `SELECT coalesce(max(at), 'epoch') FROM sweeps WHERE region = $1`, string(region)).Scan(&at)
	return at, err
}

func (r *Repo) ProxyBytesToday(ctx context.Context, region domain.Region) (total int64, err error) {
	err = r.db.QueryRow(ctx, `SELECT coalesce(sum(proxy_bytes), 0)::bigint FROM sweeps
		WHERE region = $1 AND at > now() - interval '1 day'`, string(region)).Scan(&total)
	return total, err
}
