package postgres

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lucnguyen/local-youtube/services/clips/internal/domain"
)

// Against the clips schema, inside a transaction that is rolled back. In a
// database of its own: the TRUNCATE below would hold up the service's. Skipped
// unless CLIPS_TEST_DATABASE_URL is set:
//
//	CLIPS_TEST_DATABASE_URL='postgres://clips_svc:clips_dev@localhost:5432/clips_test?search_path=clips' \
//	  go test ./services/clips/internal/adapter/postgres/
func inTx(t *testing.T) (*Repo, context.Context) {
	t.Helper()
	url := os.Getenv("CLIPS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("CLIPS_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() {
		_ = tx.Rollback(ctx)
		_ = conn.Close(ctx)
	})
	// What the service has gathered is not this test's.
	if _, err := tx.Exec(ctx, `TRUNCATE blind, clips, views, offers, reactions, saved, follows, tastes, sweeps, channel_reads`); err != nil {
		t.Fatal(err)
	}
	return New(tx), ctx
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func lean(genres ...domain.Genre) domain.Lean {
	l := domain.Lean{Genres: map[domain.Genre]int{}}
	for _, g := range genres {
		l.Genres[g] = 1
	}
	return l
}

func clip(id string) domain.Clip {
	return domain.Clip{ID: id, Handle: "h" + id, ChannelName: "Kênh " + id, Caption: "chữ", Genre: domain.Tech, Region: domain.VN, DurationS: 30, Likes: 5}
}

// stocked has the clips on disk, a hundred bytes each.
func stocked(t *testing.T, ids ...string) (*Repo, context.Context) {
	r, ctx := inTx(t)
	for _, id := range ids {
		_, err := r.Add(ctx, []domain.Clip{clip(id)})
		must(t, err)
		must(t, r.Fetched(ctx, clip(id), 100))
	}
	return r, ctx
}

func picks(ids ...string) (out []domain.Pick) {
	for _, id := range ids {
		out = append(out, domain.Pick{Clip: clip(id), Odds: map[domain.Way]float64{domain.ByFeeling: 0.25, domain.BySeconds: 0.5}})
	}
	return out
}

func ids(clips []domain.Clip) []string {
	out := []string{}
	for _, c := range clips {
		out = append(out, c.ID)
	}
	slices.Sort(out)
	return out
}

func TestAClipFoundAgainKeepsItsPlaceAndBringsItsCounts(t *testing.T) {
	r, ctx := stocked(t, "1")
	spoken := clip("1")
	spoken.CaptionLanguage = "en"
	must(t, r.Fetched(ctx, spoken, 100))
	again := clip("1")
	again.Likes, again.Genre = 99, domain.News
	added, err := r.Add(ctx, []domain.Clip{again, clip("2")})
	must(t, err)
	got, err := r.ByID(ctx, []string{"2", "1"})
	must(t, err)
	if added != 1 || len(got) != 2 || got[0].ID != "2" || got[0].Ready || !got[1].Ready || got[1].Likes != 99 || got[1].Genre != domain.Tech ||
		got[0].CaptionLanguage != "" || got[1].CaptionLanguage != "en" {
		t.Fatalf("added %d, got %+v", added, got)
	}
	if !got[0].PublishedAt.IsZero() {
		t.Fatal("a date nobody gave was made up")
	}
}

func TestAViewTakesAClipFromItsProfileOnly(t *testing.T) {
	r, ctx := stocked(t, "1", "2")
	must(t, r.RecordView(ctx, domain.View{UserID: "a", ClipID: "1", WatchedS: 9, Loops: 2}))
	// Reported again, late and shorter.
	must(t, r.RecordView(ctx, domain.View{UserID: "a", ClipID: "1", WatchedS: 3}))
	for user, want := range map[string][]string{"a": {"2"}, "b": {"1", "2"}, "": {"2"}} {
		got, err := r.ReadyFor(ctx, user)
		must(t, err)
		if !slices.Equal(ids(got), want) {
			t.Errorf("%q may be shown %v, want %v", user, ids(got), want)
		}
	}
	var watched float64
	must(t, r.db.QueryRow(ctx, `SELECT watched_s FROM views`).Scan(&watched))
	if watched != 9 {
		t.Fatalf("the watch became %v", watched)
	}
}

func TestMarksAreTheProfilesOwnAndATasteIsLearnedFromThem(t *testing.T) {
	r, ctx := stocked(t, "1", "2")
	must(t, r.SetReaction(ctx, "a", "1", domain.Dislike))
	must(t, r.SetReaction(ctx, "a", "1", domain.Like))
	must(t, r.SetSaved(ctx, "a", "2", true))
	must(t, r.SetFollowed(ctx, "a", "h2", true))
	clips, _ := r.ByID(ctx, []string{"1", "2"})
	mine, err := r.Mark(ctx, "a", clips)
	must(t, err)
	if mine[0].Mark != (domain.Mark{Reaction: domain.Like}) || mine[1].Mark != (domain.Mark{Saved: true, Followed: true}) {
		t.Fatalf("%+v", mine)
	}
	theirs, _ := r.Mark(ctx, "b", clips)
	if theirs[0].Mark != (domain.Mark{}) || theirs[1].Mark != (domain.Mark{}) {
		t.Fatalf("another profile's: %+v", theirs)
	}

	must(t, r.SetReaction(ctx, "a", "1", domain.NoReaction))
	must(t, r.KeepLean(ctx, "a", lean(domain.Music)))
	must(t, r.ChooseGenres(ctx, "a", []domain.Genre{domain.Tech}))
	must(t, r.KeepLean(ctx, "a", lean(domain.Games)))
	must(t, r.RecordView(ctx, domain.View{UserID: "a", ClipID: "1"}))
	taste, err := r.Taste(ctx, "a")
	must(t, err)
	if !taste.Wants(domain.Tech) || taste.Wants(domain.Music) || !taste.Followed["h2"] {
		t.Fatalf("%+v", taste)
	}
	if taste.Lean.Genres[domain.Games] != 1 || time.Since(taste.Lean.ReadAt) > time.Minute {
		t.Fatalf("the lean read last is not kept: %+v", taste.Lean)
	}
	if taste, err := r.Taste(ctx, "b"); err != nil || !taste.Lean.ReadAt.IsZero() {
		t.Fatalf("a profile that never came: %+v, %v", taste.Lean, err)
	}
}

func TestAViewKeepsTheOddsItsClipWasChosenWithAfterTheOfferIsForgotten(t *testing.T) {
	r, ctx := stocked(t, "chosen", "opened by a link")
	must(t, r.Offered(ctx, "a", picks("chosen")))
	must(t, r.RecordView(ctx, domain.View{UserID: "a", ClipID: "chosen", WatchedS: 2}))
	must(t, r.RecordView(ctx, domain.View{UserID: "a", ClipID: "opened by a link", WatchedS: 2}))
	_, err := r.db.Exec(ctx, `UPDATE offers SET at = now() - interval '2 days'`)
	must(t, err)
	must(t, r.Forget(ctx))
	must(t, r.RecordView(ctx, domain.View{UserID: "a", ClipID: "chosen", WatchedS: 9}))
	var feeling, seconds, watched float64
	must(t, r.db.QueryRow(ctx, `SELECT odds_feeling, odds_seconds, watched_s FROM views WHERE clip_id = 'chosen'`).Scan(&feeling, &seconds, &watched))
	if feeling != 0.25 || seconds != 0.5 || watched != 9 {
		t.Fatalf("odds %v and %v, watched %v", feeling, seconds, watched)
	}
	var without int
	must(t, r.db.QueryRow(ctx, `SELECT count(*) FROM views WHERE odds_feeling IS NULL AND odds_seconds IS NULL`).Scan(&without))
	if without != 1 {
		t.Fatalf("%d views without odds, want the one never offered", without)
	}
}

func TestAClipPickedByItsCoverIsKeptWithoutOdds(t *testing.T) {
	r, ctx := stocked(t, "picked", "offered")
	must(t, r.Offered(ctx, "a", picks("picked", "offered")))
	must(t, r.RecordView(ctx, domain.View{UserID: "a", ClipID: "picked", Picked: true}))
	must(t, r.RecordView(ctx, domain.View{UserID: "a", ClipID: "picked", WatchedS: 8, Picked: true}))
	must(t, r.RecordView(ctx, domain.View{UserID: "a", ClipID: "offered", WatchedS: 8}))
	var with []string
	must(t, r.db.QueryRow(ctx, `SELECT array_agg(clip_id) FROM views WHERE odds_feeling IS NOT NULL OR odds_seconds IS NOT NULL`).Scan(&with))
	if !slices.Equal(with, []string{"offered"}) {
		t.Fatalf("kept with odds: %v", with)
	}
}

func TestAMarkOnAClipThatIsNotHere(t *testing.T) {
	for name, mark := range map[string]func(*Repo, context.Context) error{
		"view": func(r *Repo, ctx context.Context) error {
			return r.RecordView(ctx, domain.View{UserID: "a", ClipID: "x"})
		},
		"save":   func(r *Repo, ctx context.Context) error { return r.SetSaved(ctx, "a", "x", true) },
		"follow": func(r *Repo, ctx context.Context) error { return r.SetFollowed(ctx, "a", "x", true) },
	} {
		t.Run(name, func(t *testing.T) {
			if err := mark(inTx(t)); !errors.Is(err, domain.ErrNotFound) {
				t.Fatalf("answered %v", err)
			}
		})
	}
}

func TestWhatMayBeDeleted(t *testing.T) {
	r, ctx := stocked(t, "fresh", "seen", "just seen", "just fetched", "saved", "queued by another", "stale", "stale but queued")
	_, err := r.db.Exec(ctx, `UPDATE clips SET ready_at = now() - interval '7 hours' WHERE id <> 'just fetched'`)
	must(t, err)
	_, err = r.db.Exec(ctx, `UPDATE clips SET ready_at = now() - interval '3 days' WHERE id LIKE 'stale%'`)
	must(t, err)
	must(t, r.Offered(ctx, "a", picks("seen", "just seen", "just fetched")))
	must(t, r.Offered(ctx, "b", picks("queued by another", "stale but queued")))
	for _, id := range []string{"seen", "just seen", "just fetched", "saved", "queued by another"} {
		must(t, r.RecordView(ctx, domain.View{UserID: "a", ClipID: id}))
	}
	must(t, r.SetSaved(ctx, "a", "saved", true))
	_, err = r.db.Exec(ctx, `UPDATE views SET last_at = now() - interval '2 hours' WHERE clip_id <> 'just seen'`)
	must(t, err)
	_, err = r.db.Exec(ctx, `UPDATE offers SET at = now() - interval '3 hours'`)
	must(t, err)
	spare, err := r.Spare(ctx)
	must(t, err)
	slices.SortFunc(spare, func(a, b domain.Spare) int { return strings.Compare(a.ID, b.ID) })
	if len(spare) != 2 || spare[0].ID != "seen" || !spare[0].Seen || spare[1].ID != "stale" || spare[1].Seen {
		t.Fatalf("may be deleted: %+v", spare)
	}
	// Watched two hours ago, and fetched three days ago.
	for i, want := range []time.Duration{2 * time.Hour, 72 * time.Hour} {
		if ago := time.Since(spare[i].UsedAt); spare[i].Bytes != 100 || ago < want-time.Minute || ago > want+time.Minute {
			t.Fatalf("%+v", spare[i])
		}
	}

	must(t, r.Gone(ctx, "seen"))
	disk, _ := r.OnDisk(ctx)
	if disk["seen"] || !disk["fresh"] {
		t.Fatalf("on disk %v", disk)
	}
	// Gone from the disk, and still never shown to who saw it.
	_, err = r.db.Exec(ctx, `UPDATE clips SET found_at = now() - interval '40 days'`)
	must(t, err)
	must(t, r.Forget(ctx))
	if left, _ := r.ByID(ctx, []string{"seen"}); len(left) != 1 {
		t.Fatal("a clip somebody saw was forgotten, and would come again")
	}
}

func TestAClipRefusedThreeTimesIsLeftAlone(t *testing.T) {
	r, ctx := inTx(t)
	_, err := r.Add(ctx, []domain.Clip{clip("1")})
	must(t, err)
	for want := 3; want > 0; want-- {
		if got, _ := r.Unseen(ctx, "a"); len(got) != 1 {
			t.Fatalf("given up with %d tries left", want)
		}
		must(t, r.Refused(ctx, "1"))
	}
	if got, _ := r.Unseen(ctx, "a"); len(got) != 0 {
		t.Fatal("still tried")
	}
}

func TestBlindClipsAreOneProfilesInTheirOrderAndKeptUntilItHasSeenThem(t *testing.T) {
	r, ctx := stocked(t, "ordinary", "theirs", "ours", "not here", "watched")
	must(t, r.Gone(ctx, "not here"))
	_, err := r.db.Exec(ctx, `INSERT INTO blind (user_id, clip_id, at, source) VALUES
		('a', 'theirs', 3, 'tiktok'), ('a', 'ours', 2, 'today'), ('a', 'not here', 1, 'tiktok'), ('a', 'watched', 0, 'new')`)
	must(t, err)
	must(t, r.Offered(ctx, "a", []domain.Pick{{Clip: clip("watched")}}))
	must(t, r.RecordView(ctx, domain.View{UserID: "a", ClipID: "watched", WatchedS: 4}))
	var counted int
	must(t, r.db.QueryRow(ctx, `SELECT count(*) FROM views WHERE odds_feeling IS NOT NULL`).Scan(&counted))
	if counted != 0 {
		t.Fatal("a blind view was counted in the trial of the two ways")
	}

	blind, err := r.Blind(ctx, "a")
	must(t, err)
	if len(blind) != 2 || blind[0].ID != "ours" || blind[1].ID != "theirs" {
		t.Fatalf("blind: %v", blind)
	}
	if other, err := r.Blind(ctx, "b"); err != nil || len(other) != 0 {
		t.Fatalf("another profile's: %v, %v", other, err)
	}
	for user, want := range map[string][]string{"a": {"ordinary"}, "b": {"ordinary", "ours", "watched"}} {
		if ready, err := r.ReadyFor(ctx, user); err != nil || !slices.Equal(ids(ready), want) {
			t.Fatalf("%s is dealt %v from, %v", user, ids(ready), err)
		}
	}

	_, err = r.db.Exec(ctx, `UPDATE clips SET ready_at = now() - interval '9 days' WHERE id <> 'not here'`)
	must(t, err)
	_, err = r.db.Exec(ctx, `UPDATE views SET last_at = now() - interval '2 hours'`)
	must(t, err)
	_, err = r.db.Exec(ctx, `UPDATE offers SET at = now() - interval '3 hours'`)
	must(t, err)
	spare, err := r.Spare(ctx)
	must(t, err)
	slices.SortFunc(spare, func(a, b domain.Spare) int { return strings.Compare(a.ID, b.ID) })
	if len(spare) != 2 || spare[0].ID != "ordinary" || spare[1].ID != "watched" {
		t.Fatalf("may be deleted: %+v", spare)
	}
	must(t, r.DeleteUserData(ctx, "a"))
	var left int
	must(t, r.db.QueryRow(ctx, `SELECT count(*) FROM blind`).Scan(&left))
	if left != 0 {
		t.Fatalf("%d left of a profile forgotten", left)
	}
}

func TestSavedNewestFirstAndAProfileForgotten(t *testing.T) {
	r, ctx := stocked(t, "1", "2", "3")
	for i, id := range []string{"1", "2", "3"} {
		must(t, r.SetSaved(ctx, "a", id, true))
		_, err := r.db.Exec(ctx, `UPDATE saved SET at = now() + make_interval(secs => $1) WHERE clip_id = $2`, i, id)
		must(t, err)
	}
	must(t, r.SetSaved(ctx, "b", "1", true))
	page, err := r.Saved(ctx, "a", 2, 1)
	must(t, err)
	if len(page) != 2 || page[0].ID != "2" || page[1].ID != "1" {
		t.Fatalf("second page: %v", page)
	}
	must(t, r.DeleteUserData(ctx, "a"))
	mine, _ := r.Saved(ctx, "a", 9, 0)
	theirs, _ := r.Saved(ctx, "b", 9, 0)
	if len(mine) != 0 || len(theirs) != 1 {
		t.Fatalf("%d of the forgotten profile's, %d of the other's", len(mine), len(theirs))
	}
}

func TestWhatTheKeeperAsks(t *testing.T) {
	r, ctx := stocked(t, "1")
	must(t, r.KeepLean(ctx, "a", lean()))
	sources, err := r.Channels(ctx, []string{"h1", "nobody"})
	must(t, err)
	if len(sources) != 1 || sources[0].Handle != "h1" || sources[0].Region != domain.VN || sources[0].Genre != domain.Tech {
		t.Fatalf("%+v", sources)
	}
	all, err := r.AllChannels(ctx)
	must(t, err)
	if len(all) != 1 || all[0] != sources[0] {
		t.Fatalf("%+v", all)
	}
	watchers, err := r.Watchers(ctx)
	must(t, err)
	if len(watchers) != 1 || watchers[0].SeenAt.IsZero() {
		t.Fatalf("%+v", watchers)
	}
	if at, err := r.LastSweep(ctx, domain.US); err != nil || at.Unix() != 0 {
		t.Fatalf("never swept, and yet %v, %v", at, err)
	}
	early := time.Now().Add(-time.Hour)
	must(t, r.NoteAsked(ctx, "h1", early))
	must(t, r.NoteAsked(ctx, "h1", early.Add(time.Minute)))
	if asked, err := r.Asked(ctx); err != nil || len(asked) != 1 || asked["h1"].Sub(early).Round(time.Second) != time.Minute {
		t.Fatalf("%v, %v", asked, err)
	}
	must(t, r.Swept(ctx, domain.US, 700))
	must(t, r.Swept(ctx, domain.US, 300))
	must(t, r.Swept(ctx, domain.KR, 50))
	if n, err := r.ProxyBytesToday(ctx, domain.US); err != nil || n != 1000 {
		t.Fatalf("%d bytes, %v", n, err)
	}
}

func TestClipsOfEveryRegionAreKept(t *testing.T) {
	r, ctx := inTx(t)
	for _, region := range domain.Regions {
		c := clip(string(region))
		c.Region = region
		_, err := r.Add(ctx, []domain.Clip{c})
		must(t, err)
		must(t, r.Swept(ctx, region, 0))
	}
}

func TestTheRegionsChosenAndTheGenresDoNotUndoEachOther(t *testing.T) {
	r, ctx := inTx(t)
	must(t, r.KeepLean(ctx, "a", lean(domain.Tech)))
	taste, err := r.Taste(ctx, "a")
	must(t, err)
	if !slices.Equal(taste.Regions(), domain.Taste{}.Regions()) {
		t.Fatalf("a new profile has %v", taste.Regions())
	}
	must(t, r.ChooseRegions(ctx, "a", []domain.Region{domain.KR}))
	must(t, r.ChooseGenres(ctx, "a", []domain.Genre{domain.Music}))
	taste, err = r.Taste(ctx, "a")
	must(t, err)
	if !slices.Equal(taste.Regions(), []domain.Region{domain.KR}) || !taste.Chosen[domain.Music] || len(taste.Chosen) != 1 {
		t.Fatalf("%v of %v", taste.Chosen, taste.Regions())
	}
}

func TestARegionChosenBeforeTheFirstLeanLeavesTheGenresToBeGuessed(t *testing.T) {
	r, ctx := inTx(t)
	must(t, r.ChooseRegions(ctx, "a", []domain.Region{domain.KR}))
	must(t, r.KeepLean(ctx, "a", lean(domain.Tech)))
	must(t, r.ChooseGenres(ctx, "none", nil))
	must(t, r.KeepLean(ctx, "none", lean(domain.Tech)))
	a, err := r.Taste(ctx, "a")
	must(t, err)
	none, err := r.Taste(ctx, "none")
	must(t, err)
	if !a.Chosen[domain.Tech] || !slices.Equal(a.Regions(), []domain.Region{domain.KR}) || len(none.Chosen) != 0 {
		t.Fatalf("guessed %v of %v; for one that unticked all, %v", a.Chosen, a.Regions(), none.Chosen)
	}
}

func TestTheMostViewedAreATenthOfARegionSeenOrNot(t *testing.T) {
	r, ctx := inTx(t)
	for i := range 20 {
		for _, region := range []domain.Region{domain.VN, domain.JP} {
			c := clip(fmt.Sprint(region, i))
			c.Region, c.Plays = region, int64(100+i)
			if region == domain.VN {
				c.Plays *= 1000
			}
			_, err := r.Add(ctx, []domain.Clip{c})
			must(t, err)
			// On disk or not, all those found count.
			if i >= 10 {
				must(t, r.Fetched(ctx, c, 1))
			}
		}
	}
	most := func() (out []string) {
		ready, err := r.ReadyFor(ctx, "a")
		must(t, err)
		for _, c := range ready {
			if c.MostViewed {
				out = append(out, c.ID)
			}
		}
		slices.Sort(out)
		return out
	}
	if got := most(); !slices.Equal(got, []string{"jp17", "jp18", "jp19", "vn17", "vn18", "vn19"}) {
		t.Fatalf("most viewed: %v", got)
	}
	must(t, r.RecordView(ctx, domain.View{UserID: "a", ClipID: "jp19"}))
	must(t, r.RecordView(ctx, domain.View{UserID: "a", ClipID: "jp18"}))
	if got := most(); !slices.Equal(got, []string{"jp17", "vn17", "vn18", "vn19"}) {
		t.Fatalf("with the first two seen: %v", got)
	}
}
