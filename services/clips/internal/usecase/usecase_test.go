package usecase

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/lucnguyen/local-youtube/services/clips/internal/domain"
)

var (
	ctx   = context.Background()
	quiet = slog.New(slog.NewTextHandler(io.Discard, nil))
	start = time.Date(2026, 12, 29, 1, 0, 0, 0, time.UTC)
)

// shelf is both halves of the store, in memory.
type shelf struct {
	mu       sync.Mutex
	clips    []domain.Clip
	refusals map[string]int
	views    map[string][]string
	seenAt   map[string]time.Time
	genres   map[string][]domain.Genre
	leans    map[string]domain.Lean
	regions  map[string][]domain.Region
	offered  []string
	swept    map[domain.Region]time.Time
	asked    map[string]time.Time
	proxy    map[domain.Region]int64
	// The region whose sweep cannot be noted.
	broken   domain.Region
	spare    []string
	disliked []string
	followed []string
	watched  []domain.Watched
}

func newShelf(clips ...domain.Clip) *shelf {
	return &shelf{clips: clips, refusals: map[string]int{}, views: map[string][]string{},
		seenAt: map[string]time.Time{}, genres: map[string][]domain.Genre{}, leans: map[string]domain.Lean{}, swept: map[domain.Region]time.Time{},
		regions: map[string][]domain.Region{}, proxy: map[domain.Region]int64{}, asked: map[string]time.Time{}}
}

func (s *shelf) find(id string) *domain.Clip {
	for i := range s.clips {
		if s.clips[i].ID == id {
			return &s.clips[i]
		}
	}
	return nil
}

func (s *shelf) Unseen(_ context.Context, user string) ([]domain.Clip, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	for who, ids := range s.views {
		if who == user || user == "" {
			for _, id := range ids {
				seen[id] = true
			}
		}
	}
	var out []domain.Clip
	for _, c := range s.clips {
		if !seen[c.ID] && s.refusals[c.ID] < 3 {
			out = append(out, c)
		}
	}
	return out, nil
}

func (s *shelf) ReadyFor(ctx context.Context, user string) ([]domain.Clip, error) {
	all, _ := s.Unseen(ctx, user)
	var out []domain.Clip
	for _, c := range all {
		if c.Ready {
			out = append(out, c)
		}
	}
	return out, nil
}

func (s *shelf) JustOffered(_ context.Context, user string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range s.offered {
		out[id] = true
	}
	return out, nil
}

func (s *shelf) ByID(_ context.Context, ids []string) (out []domain.Clip, _ error) {
	for _, id := range ids {
		if c := s.find(id); c != nil {
			out = append(out, *c)
		}
	}
	return out, nil
}

func (s *shelf) LastSeen(ctx context.Context, user string, n int) ([]domain.Clip, error) {
	ids := s.views[user]
	return s.ByID(ctx, ids[max(0, len(ids)-n):])
}

func (s *shelf) Mark(_ context.Context, _ string, clips []domain.Clip) ([]domain.MarkedClip, error) {
	out := make([]domain.MarkedClip, len(clips))
	for i, c := range clips {
		out[i].Clip = c
	}
	return out, nil
}

func (s *shelf) Taste(_ context.Context, user string) (domain.Taste, error) {
	if _, known := s.genres[user]; !known {
		return domain.NewTaste(nil, nil, nil, nil, nil, s.leans[user]), nil
	}
	regions := s.regions[user]
	if regions == nil {
		// Most rules only show with two.
		regions = []domain.Region{domain.VN, domain.US}
	}
	return domain.NewTaste(s.genres[user], regions, s.followed, s.disliked, s.watched, s.leans[user]), nil
}

func (s *shelf) KeepLean(_ context.Context, user string, lean domain.Lean) error {
	if len(s.genres[user]) == 0 && s.leans[user].ReadAt.IsZero() {
		s.genres[user] = lean.Guess()
	}
	lean.ReadAt = time.Now()
	s.leans[user] = lean
	return nil
}
func (s *shelf) ChooseGenres(_ context.Context, user string, g []domain.Genre) error {
	s.genres[user] = g
	return nil
}
func (s *shelf) ChooseRegions(_ context.Context, user string, r []domain.Region) error {
	s.regions[user], s.genres[user] = r, s.genres[user]
	return nil
}
func (s *shelf) RecordView(_ context.Context, v domain.View) error {
	s.views[v.UserID] = append(s.views[v.UserID], v.ClipID)
	return nil
}
func (s *shelf) Offered(_ context.Context, _ string, clips []domain.Clip) error {
	for _, c := range clips {
		s.offered = append(s.offered, c.ID)
	}
	return nil
}
func (s *shelf) SetReaction(context.Context, string, string, domain.Reaction) error { return nil }
func (s *shelf) SetSaved(context.Context, string, string, bool) error               { return nil }
func (s *shelf) SetFollowed(context.Context, string, string, bool) error            { return nil }
func (s *shelf) DeleteUserData(context.Context, string) error                       { return nil }
func (s *shelf) Saved(context.Context, string, int, int) ([]domain.Clip, error)     { return nil, nil }
func (s *shelf) Followed(context.Context, string) ([]domain.Channel, error)         { return nil, nil }

func (s *shelf) Watchers(context.Context) (out []Watcher, _ error) {
	for user := range s.genres {
		out = append(out, Watcher{user, s.seenAt[user]})
	}
	return out, nil
}
func (s *shelf) Add(_ context.Context, clips []domain.Clip) (int, error) {
	s.clips = append(s.clips, clips...)
	return len(clips), nil
}
func (s *shelf) Fetched(_ context.Context, c domain.Clip, _ int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.find(c.ID).Ready = true
	return nil
}
func (s *shelf) Refused(_ context.Context, id string) error { s.refusals[id]++; return nil }
func (s *shelf) OnDisk(context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	for _, c := range s.clips {
		if c.Ready {
			out[c.ID] = true
		}
	}
	return out, nil
}
func (s *shelf) Spare(context.Context) (out []domain.Spare, _ error) {
	for _, id := range s.spare {
		out = append(out, domain.Spare{ID: id})
	}
	return out, nil
}
func (s *shelf) Gone(_ context.Context, id string) error { s.find(id).Ready = false; return nil }
func (s *shelf) Forget(context.Context) error            { return nil }
func (s *shelf) Channels(_ context.Context, handles []string) (out []ChannelSource, _ error) {
	for _, h := range handles {
		out = append(out, ChannelSource{Handle: h, Region: domain.VN, Genre: domain.Beauty})
	}
	return out, nil
}
func (s *shelf) AllChannels(context.Context) (out []ChannelSource, _ error) {
	met := map[string]bool{}
	for _, c := range s.clips {
		if !met[c.Handle] {
			met[c.Handle] = true
			out = append(out, ChannelSource{Handle: c.Handle, Region: c.Region, Genre: c.Genre})
		}
	}
	return out, nil
}
func (s *shelf) Asked(context.Context) (map[string]time.Time, error) { return maps.Clone(s.asked), nil }
func (s *shelf) NoteAsked(_ context.Context, handle string, at time.Time) error {
	s.asked[handle] = at
	return nil
}
func (s *shelf) LastSweep(_ context.Context, r domain.Region) (time.Time, error) {
	return s.swept[r], nil
}
func (s *shelf) ProxyBytesToday(_ context.Context, r domain.Region) (int64, error) {
	return s.proxy[r], nil
}
func (s *shelf) Swept(ctx context.Context, r domain.Region, bytes int64) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if r == s.broken {
		return errors.New("the database will not have it")
	}
	s.swept[r] = start
	s.proxy[r] += bytes
	return nil
}

type topics []string

func (t topics) Lean(context.Context, string) (domain.Lean, error) {
	if t == nil {
		return domain.Lean{}, errors.New("the catalogue is down")
	}
	var videos []domain.Video
	for _, topic := range t {
		videos = append(videos, domain.Video{Topics: []string{topic}})
	}
	return domain.LeanOf(videos), nil
}

type drive struct {
	mu      sync.Mutex
	away    bool
	ids     []string
	refuses func(id string) bool
	fetched []string
	removed []string
}

func (d *drive) There() bool            { return !d.away }
func (d *drive) IDs() ([]string, error) { return d.ids, nil }
func (d *drive) Tidy() error            { return nil }
func (d *drive) Remove(id string) error { d.removed = append(d.removed, id); return nil }
func (d *drive) Fetch(_ context.Context, c domain.Clip) (domain.Clip, int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.refuses != nil && d.refuses(c.ID) {
		return c, 0, errors.New("refused")
	}
	d.fetched = append(d.fetched, c.ID)
	return c, 10, nil
}

type tiktok struct {
	asked []domain.Region
	most  int64
	fails bool
	// Called in the middle of a listing.
	during func()
	read   []string
	// The channel it will not list.
	refuses string
}

func (t *tiktok) Explore(_ context.Context, r domain.Region, most int64) ([]domain.Found, int64, error) {
	t.asked, t.most = append(t.asked, r), most
	if t.during != nil {
		t.during()
	}
	if t.fails {
		return nil, 500, errors.New("no answer")
	}
	return clipsFound(r, 100), 1000, nil
}
func (t *tiktok) Channel(_ context.Context, from ChannelSource) (out []domain.Found, _ error) {
	t.read = append(t.read, from.Handle)
	if t.during != nil {
		t.during()
	}
	if t.fails || from.Handle == t.refuses {
		return nil, errors.New("refused")
	}
	for i := range 15 {
		out = append(out, domain.Found{Clip: domain.Clip{ID: fmt.Sprint(from.Handle, "-", i), Handle: from.Handle, Region: from.Region, Genre: from.Genre, DurationS: 30}})
	}
	return out, nil
}

func clipsFound(r domain.Region, n int) (out []domain.Found) {
	for _, c := range listed(r, n, false) {
		out = append(out, domain.Found{Clip: c})
	}
	return out
}

func listed(r domain.Region, n int, ready bool) (out []domain.Clip) {
	for i := range n {
		g := domain.Genres[i%len(domain.Genres)]
		out = append(out, domain.Clip{ID: fmt.Sprintf("%s%d", r, i), Handle: fmt.Sprint(r, i), Genre: g, Region: r, DurationS: 30, Ready: ready})
	}
	return out
}

func keeper(s *shelf, d *drive, t *tiktok) *Keeper {
	return NewKeeper(s, t, d, nil, func() time.Time { return start }, quiet)
}

func TestAClipSeenIsNeverGivenAgainNorOneThePhoneHolds(t *testing.T) {
	s := newShelf(append(listed(domain.VN, 60, true), listed(domain.US, 60, true)...)...)
	clips := NewClips(s, topics{"Tech"}, func() {}, quiet)
	given := map[string]bool{}
	var unreported []string
	for {
		got, err := clips.Next(ctx, "u", 10, unreported)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) == 0 {
			break
		}
		for i, c := range got {
			if given[c.ID] {
				t.Fatalf("%s came twice", c.ID)
			}
			given[c.ID] = true
			// Half the views arrive; the phone names the others.
			if i%2 == 0 {
				_ = clips.RecordView(ctx, domain.View{UserID: "u", ClipID: c.ID})
			} else {
				unreported = append(unreported, c.ID)
			}
		}
	}
	if len(given) != 120 {
		t.Fatalf("%d clips given of 120", len(given))
	}
	if len(s.offered) != 120 {
		t.Fatalf("%d marked as offered", len(s.offered))
	}
}

func TestTwoDevicesAreNotDealtTheSameUntilNothingElseIsLeft(t *testing.T) {
	s := newShelf(listed(domain.VN, 30, true)...)
	clips := NewClips(s, topics{}, func() {}, quiet)
	given := map[string]int{}
	for range 6 {
		got, err := clips.Next(ctx, "u", 5, nil)
		if err != nil || len(got) != 5 {
			t.Fatalf("%d clips, %v", len(got), err)
		}
		for _, c := range got {
			given[c.ID]++
		}
	}
	if len(given) != 30 {
		t.Fatalf("%d clips of 30 came", len(given))
	}
	if got, _ := clips.Next(ctx, "u", 5, nil); len(got) != 5 {
		t.Fatalf("%d clips once all had been offered", len(got))
	}
}

func TestTheNewsOfAChannelFollowedIsFetchedThoughItsOldIsReady(t *testing.T) {
	news := func(id string, age time.Duration, ready bool) domain.Clip {
		return domain.Clip{ID: id, Handle: "paper", Genre: domain.News, Region: domain.VN, PublishedAt: start.Add(-age), Ready: ready}
	}
	old := []domain.Clip{news("old0", 90*time.Hour, true), news("old1", 91*time.Hour, true), news("old2", 92*time.Hour, true), news("old3", 93*time.Hour, false)}
	for name, c := range map[string]struct {
		clips []domain.Clip
		want  []string
	}{
		"nothing new":      {old, nil},
		"new":              {append(slices.Clone(old), news("new5", 5*time.Hour, false), news("new1", time.Hour, false), news("new9", 9*time.Hour, false), news("new2", 2*time.Hour, false)), []string{"new1", "new2", "new5"}},
		"some of it there": {append(slices.Clone(old), news("new5", 5*time.Hour, true), news("new1", time.Hour, true), news("new9", 9*time.Hour, true), news("new2", 2*time.Hour, false)), nil},
	} {
		picked, _, _ := missing(c.clips, domain.NewTaste(nil, nil, []string{"paper"}, nil, nil, domain.Lean{}), idleStock, start)
		var got []string
		for _, clip := range picked {
			got = append(got, clip.ID)
		}
		if slices.Sort(got); !slices.Equal(got, c.want) {
			t.Errorf("%s: fetched %v, want %v", name, got, c.want)
		}
	}
}

func TestCoversAreUnseenAndOfferNothing(t *testing.T) {
	s := newShelf(append(listed(domain.VN, 20, true), listed(domain.VN, 25, false)[20:]...)...)
	clips := NewClips(s, topics{"Tech"}, func() {}, quiet)
	for _, id := range []string{"vn0", "vn1", "vn2"} {
		_ = clips.RecordView(ctx, domain.View{UserID: "u", ClipID: id})
	}
	got, err := clips.Covers(ctx, "u", 30, nil)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, c := range got {
		ids[c.ID] = true
	}
	if len(got) != 17 || len(ids) != 17 || ids["vn0"] || ids["vn20"] {
		t.Fatalf("%d covers, %d of them different, of 17 unseen on disk", len(got), len(ids))
	}
	if len(s.offered) != 0 {
		t.Fatalf("%d offered by looking at covers", len(s.offered))
	}
	if _, known := s.genres["u"]; known || !s.leans["u"].ReadAt.IsZero() {
		t.Fatal("looking at covers made the profile one that watches clips")
	}
}

func TestCoversKeepTheirPlaceUntilSeenHiddenOrGone(t *testing.T) {
	s := newShelf(listed(domain.VN, 40, true)...)
	s.genres["u"] = nil
	s.disliked = []string{"vn4"}
	s.find("vn5").Ready = false
	clips := NewClips(s, topics{}, func() {}, quiet)
	_ = clips.RecordView(ctx, domain.View{UserID: "u", ClipID: "vn7"})
	got, err := clips.Covers(ctx, "u", 6, []string{"vn9", "vn7", "vn2", "vn4", "nowhere", "vn5", "vn1", "vn9"})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, c := range got {
		ids = append(ids, c.ID)
	}
	if len(ids) != 6 || !slices.Equal(ids[:3], []string{"vn9", "vn2", "vn1"}) {
		t.Fatalf("covers %v", ids)
	}
	slices.Sort(ids)
	if len(slices.Compact(ids)) != 6 {
		t.Fatalf("one came twice: %v", ids)
	}
	if got, _ := clips.Covers(ctx, "u", 2, []string{"vn9", "vn2", "vn1"}); len(got) != 2 {
		t.Fatalf("%d of the 2 asked", len(got))
	}
}

func TestAChannelSeenFourClipsAgoIsNotNextAgain(t *testing.T) {
	clip := func(id, handle string) domain.Clip {
		return domain.Clip{ID: id, Handle: handle, Genre: domain.Music, Region: domain.VN, Ready: true}
	}
	s := newShelf(clip("1", "liked"), clip("2", "a"), clip("3", "b"), clip("4", "c"), clip("5", "liked"), clip("6", "d"))
	s.genres["u"] = nil
	s.watched = []domain.Watched{{Handle: "liked", Genre: domain.Music, WatchedS: 20, DurationS: 60, Reaction: domain.Like}}
	clips := NewClips(s, topics{}, func() {}, quiet)
	for _, id := range []string{"1", "2", "3", "4"} {
		_ = clips.RecordView(ctx, domain.View{UserID: "u", ClipID: id})
	}
	for range 20 {
		s.offered = nil
		if got, _ := clips.Next(ctx, "u", 1, nil); got[0].Handle == "liked" {
			t.Fatal("a channel came twice in five clips")
		}
	}
}

func TestAClipSeenAndStillOnThePhoneCountsOnce(t *testing.T) {
	clip := func(id string, genre domain.Genre) domain.Clip {
		return domain.Clip{ID: id, Handle: id, Genre: genre, Region: domain.VN, Ready: true}
	}
	s := newShelf(clip("held", domain.Music), clip("next", domain.Music), clip("other", domain.Tech))
	clips := NewClips(s, topics{}, func() {}, quiet)
	_ = clips.RecordView(ctx, domain.View{UserID: "u", ClipID: "held"})
	music := 0
	for range 40 {
		if got, _ := clips.Next(ctx, "u", 1, []string{"held"}); got[0].Genre == domain.Music {
			music++
		}
	}
	// Counted twice, it would be two of a genre on end, and a third is barred.
	if music == 0 {
		t.Fatal("after one clip of music no other came in 40 tries")
	}
}

func TestOneProfilesViewsAreNotAnothers(t *testing.T) {
	s := newShelf(listed(domain.VN, 5, true)...)
	clips := NewClips(s, topics{}, func() {}, quiet)
	for _, c := range s.clips {
		_ = clips.RecordView(ctx, domain.View{UserID: "a", ClipID: c.ID})
	}
	if got, _ := clips.Next(ctx, "a", 10, nil); len(got) != 0 {
		t.Fatalf("a was given %d it had seen", len(got))
	}
	if got, _ := clips.Next(ctx, "b", 10, nil); len(got) != 5 {
		t.Fatalf("b was given %d of 5", len(got))
	}
}

func TestTheFirstTasteIsGuessedOnceAndNotWhenTheHistoryIsAway(t *testing.T) {
	s := newShelf(listed(domain.VN, 5, true)...)
	if got, err := NewClips(s, topics(nil), func() {}, quiet).Next(ctx, "u", 2, nil); err != nil || len(got) != 2 {
		t.Fatalf("%d clips, %v: the history being away must not empty the tab", len(got), err)
	}
	if _, known := s.genres["u"]; known {
		t.Fatal("a guess was kept that was never made")
	}
	chosen, _ := NewClips(s, topics{"Gaming"}, func() {}, quiet).Genres(ctx, "u")
	if !chosen[domain.Games] || len(chosen) != 1 {
		t.Fatalf("guessed %v", chosen)
	}
}

func TestTheStockIsHalfOfEachRegionAndToTheTaste(t *testing.T) {
	s := newShelf(append(listed(domain.VN, 400, false), listed(domain.US, 400, false)...)...)
	s.genres["u"] = []domain.Genre{domain.Tech, domain.Music}
	d := &drive{}
	if err := keeper(s, d, &tiktok{}).Fill(ctx); err != nil {
		t.Fatal(err)
	}
	n := map[domain.Region]int{}
	for _, c := range s.clips {
		if c.Ready && (c.Genre == domain.Tech || c.Genre == domain.Music) {
			n[c.Region]++
		}
	}
	if n[domain.VN] < idleStock/2 || n[domain.US] < idleStock/2 {
		t.Fatalf("ready of the taste: %v", n)
	}
	if len(d.fetched) > 3*idleStock {
		t.Fatalf("%d fetched for a stock of %d and a few for a newcomer", len(d.fetched), idleStock)
	}
}

func TestARareTasteDoesNotFetchTheRestWithoutEnd(t *testing.T) {
	var clips []domain.Clip
	for _, c := range append(listed(domain.VN, 900, false), listed(domain.US, 900, false)...) {
		if c.Genre != domain.Animation {
			clips = append(clips, c)
		}
	}
	s := newShelf(clips...)
	s.genres["u"] = []domain.Genre{domain.Animation}
	d := &drive{}
	if err := keeper(s, d, &tiktok{}).Fill(ctx); err != nil {
		t.Fatal(err)
	}
	if len(d.fetched) < idleStock || len(d.fetched) > 2*idleStock {
		t.Fatalf("%d fetched", len(d.fetched))
	}
}

func TestSomebodySwipingHasMoreReadyAndIsReadFor(t *testing.T) {
	s := newShelf(append(listed(domain.VN, 45, true), listed(domain.US, 45, true)...)...)
	s.genres["u"], s.seenAt["u"] = nil, start.Add(-time.Minute)
	s.swept[domain.VN], s.swept[domain.US] = start.Add(-time.Hour), start.Add(-5*time.Hour)
	tk := &tiktok{}
	k := keeper(s, &drive{}, tk)
	if err := k.Gather(ctx); err != nil || len(tk.asked) != 0 {
		t.Fatalf("read %v before anybody was short", tk.asked)
	}
	_ = k.Fill(ctx)
	if err := k.Gather(ctx); err != nil || len(tk.asked) != 2 {
		t.Fatalf("read %v once a profile ran short", tk.asked)
	}
}

func TestTheProxyIsLeftAloneOnceTheDaysShareIsSpent(t *testing.T) {
	s := newShelf()
	s.proxy[domain.US] = proxyBytesADay
	tk := &tiktok{}
	if err := keeper(s, &drive{}, tk).Gather(ctx); err != nil {
		t.Fatal(err)
	}
	if len(tk.asked) != 1 || tk.asked[0] != domain.VN {
		t.Fatalf("explored %v", tk.asked)
	}
}

func TestOnlyTheRegionsSomebodyChoseAreReadAndOneThatFailsHoldsUpNoOther(t *testing.T) {
	s := newShelf()
	s.genres["a"], s.regions["a"] = nil, []domain.Region{domain.VN}
	s.genres["b"], s.regions["b"] = nil, []domain.Region{domain.VN, domain.KR}
	s.broken = domain.KR
	tk := &tiktok{}
	if err := keeper(s, &drive{}, tk).Gather(ctx); err == nil {
		t.Fatal("the failure is not told of")
	}
	if !slices.Equal(tk.asked, []domain.Region{domain.KR, domain.VN}) {
		t.Fatalf("read %v", tk.asked)
	}
}

func TestEachRegionHasItsOwnShareOfTheProxy(t *testing.T) {
	s := newShelf()
	s.genres["u"], s.regions["u"] = nil, []domain.Region{domain.US, domain.KR}
	s.proxy[domain.US], s.proxy[domain.KR] = proxyBytesADay, 100
	tk := &tiktok{}
	if err := keeper(s, &drive{}, tk).Gather(ctx); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tk.asked, []domain.Region{domain.KR}) || tk.most != proxyBytesADay-100 {
		t.Fatalf("read %v, %d allowed", tk.asked, tk.most)
	}
}

func TestEveryRegionIsReadNowAndThenAndNotAllTheTime(t *testing.T) {
	for _, region := range domain.Regions {
		if every := sweeps[region]; every.hungry < 20*time.Minute || every.habit < every.hungry {
			t.Errorf("%s is read every %v", region, every)
		}
	}
}

func TestTheStockIsOfEachRegionByItsShare(t *testing.T) {
	var clips []domain.Clip
	for _, region := range domain.Regions {
		clips = append(clips, listed(region, 200, false)...)
	}
	lean := domain.Lean{Regions: map[domain.Region]int{domain.VN: 56, domain.US: 24, domain.KR: 10, domain.JP: 10}}
	picked, short, _ := missing(clips, domain.NewTaste(nil, domain.Regions, nil, nil, nil, lean), activeStock, start)
	n := map[domain.Region]int{}
	for _, c := range picked {
		n[c.Region]++
	}
	if len(short) != 0 || n[domain.VN] != 56 || n[domain.US] != 24 || n[domain.KR] != 10 || n[domain.JP] != 10 {
		t.Fatalf("%v, short of %v", n, short)
	}
}

func TestARegionPulledBackIsNotFullOfOrdinaryClips(t *testing.T) {
	for name, c := range map[string]struct {
		korean int
		want   int
	}{"medium": {18, 9}, "the least": {5, 10}} {
		clips := listed(domain.KR, 40, true)
		for _, clip := range listed(domain.KR, 100, false) {
			clip.ID, clip.MostViewed = "most"+clip.ID, clip.ID[len(clip.ID)-1]%2 == 0
			clips = append(clips, clip)
		}
		lean := domain.Lean{Regions: map[domain.Region]int{domain.VN: 100 - c.korean, domain.KR: c.korean}}
		picked, _, _ := missing(clips, domain.NewTaste(nil, []domain.Region{domain.VN, domain.KR}, nil, nil, nil, lean), activeStock, start)
		most := 0
		for _, clip := range picked {
			if clip.MostViewed {
				most++
			}
		}
		if most != c.want || len(picked) != most {
			t.Errorf("%s: fetches %d clips, %d of the most viewed, want %d", name, len(picked), most, c.want)
		}
	}
}

type reading struct {
	lean  domain.Lean
	err   error
	hangs bool
	asked int
}

func (r *reading) Lean(ctx context.Context, _ string) (domain.Lean, error) {
	r.asked++
	if r.hangs {
		<-ctx.Done()
		return domain.Lean{}, ctx.Err()
	}
	return r.lean, r.err
}

func TestWhatIsWatchedOnMytubeIsReadAgainDaily(t *testing.T) {
	s := newShelf(listed(domain.VN, 20, true)...)
	history := &reading{lean: domain.Lean{Regions: map[domain.Region]int{domain.VN: 3}}}
	clips := NewClips(s, history, func() {}, quiet)
	for _, c := range []struct {
		later time.Duration
		asked int
	}{{0, 1}, {23 * time.Hour, 1}, {25 * time.Hour, 2}} {
		clips.now = func() time.Time { return time.Now().Add(c.later) }
		if _, err := clips.Next(ctx, "u", 1, nil); err != nil {
			t.Fatal(err)
		}
		if history.asked != c.asked {
			t.Fatalf("after %v it was read %d times, want %d", c.later, history.asked, c.asked)
		}
	}
	if s.leans["u"].Regions[domain.VN] != 3 {
		t.Fatal("it was not kept")
	}
}

func TestAHistoryThatHangsOrFailsHoldsUpNoClip(t *testing.T) {
	for name, history := range map[string]*reading{"hangs": {hangs: true}, "fails": {err: errors.New("down")}} {
		s := newShelf(listed(domain.VN, 20, true)...)
		s.leans["u"] = domain.Lean{Regions: map[domain.Region]int{domain.VN: 3}, ReadAt: start.Add(-25 * time.Hour)}
		clips := NewClips(s, history, func() {}, quiet)
		now := start
		clips.now = func() time.Time { return now }
		began := time.Now()
		for range 3 {
			if got, err := clips.Next(ctx, "u", 2, nil); err != nil || len(got) != 2 {
				t.Fatalf("%s: %d clips, %v", name, len(got), err)
			}
		}
		if took := time.Since(began); took > 600*time.Millisecond || history.asked != 1 {
			t.Errorf("%s: three asks took %v and read it %d times", name, took, history.asked)
		}
		if s.leans["u"].Regions[domain.VN] != 3 {
			t.Errorf("%s: what was known is gone", name)
		}
		now = now.Add(9 * time.Minute)
		_, _ = clips.Next(ctx, "u", 2, nil)
		if history.asked != 1 {
			t.Errorf("%s: read again nine minutes later", name)
		}
		now = now.Add(2 * time.Minute)
		_, _ = clips.Next(ctx, "u", 2, nil)
		if history.asked != 2 {
			t.Errorf("%s: read %d times eleven minutes later", name, history.asked)
		}
	}
}

func TestTheStockIsAsMuchOfEachRegion(t *testing.T) {
	var clips []domain.Clip
	for _, region := range domain.Regions {
		clips = append(clips, listed(region, 100, false)...)
	}
	picked, _, _ := missing(clips, domain.NewTaste(nil, domain.Regions, nil, nil, nil, domain.Lean{}), idleStock, start)
	n := map[domain.Region]int{}
	for i, c := range picked {
		n[c.Region]++
		if c.Region != domain.Regions[i%len(domain.Regions)] {
			t.Fatalf("not in turn: %v at %d", c.Region, i)
		}
	}
	if len(picked) != 40 || n[domain.KR] != 10 {
		t.Fatalf("%v", n)
	}
}

func TestChoosingRegionsFirstLeavesTheGenresToBeGuessed(t *testing.T) {
	s := newShelf(append(listed(domain.VN, 9, true), listed(domain.KR, 9, true)...)...)
	c := NewClips(s, topics{"Gaming", "Gaming", "Gaming"}, func() {}, quiet)
	if err := c.ChooseRegions(ctx, "u", []domain.Region{domain.KR}); err != nil {
		t.Fatal(err)
	}
	got, err := c.Next(ctx, "u", 20, nil)
	if err != nil || len(got) != 9 || got[0].Region != domain.KR {
		t.Fatalf("%d clips, %v", len(got), err)
	}
	if len(s.genres["u"]) == 0 {
		t.Fatal("no genre was guessed, and none ever will be")
	}
}

func TestALikeHasTheChannelReadAndAFewOfItsClipsFetchedThoughTheStockIsFull(t *testing.T) {
	s := newShelf(append(listed(domain.VN, 60, true), listed(domain.US, 60, true)...)...)
	s.genres["u"] = []domain.Genre{domain.Music, domain.Beauty}
	s.swept[domain.VN], s.swept[domain.US] = start, start
	for i := range s.clips {
		s.clips[i].Genre = domain.Music
	}
	tk, d := &tiktok{}, &drive{}
	k := keeper(s, d, tk)
	_ = k.Gather(ctx)
	if len(tk.read) != 0 {
		t.Fatalf("read %v for nobody", tk.read)
	}
	s.watched = []domain.Watched{{Handle: "liked", Genre: domain.Music, WatchedS: 20, DurationS: 60, Reaction: domain.Like}}
	s.followed = []string{"friend"}
	if err := errors.Join(k.Gather(ctx), k.Fill(ctx), k.Gather(ctx)); err != nil {
		t.Fatal(err)
	}
	slices.Sort(tk.read)
	if !slices.Equal(tk.read, []string{"friend", "liked"}) {
		t.Fatalf("read %v, want each once", tk.read)
	}
	n := map[string]int{}
	for _, id := range d.fetched {
		n[s.find(id).Handle]++
	}
	if n["liked"] != 3 || n["friend"] != 3 || len(d.fetched) != 6 {
		t.Fatalf("fetched %v", n)
	}
}

func TestAGenreWantedHasClipsOfChannelsNotFollowedThoughTheStockIsFullOfAnother(t *testing.T) {
	full := append(listed(domain.VN, 200, true), listed(domain.US, 200, true)...)
	for i := range full {
		full[i].Genre = domain.Music
	}
	// Known by one clip each, which the profile has seen.
	tech := listed(domain.VN, 12, true)
	for i := range tech {
		tech[i].ID, tech[i].Handle, tech[i].Genre = fmt.Sprint("t", i), fmt.Sprint("stranger", i), domain.Tech
	}
	tech[0].Handle, tech[1].Handle, tech[2].Region = "friend", "disliked", domain.JP
	for name, c := range map[string]struct {
		seen time.Time
		want int
	}{"swiping": {start.Add(-time.Minute), ofAGenre}, "away": {start.Add(-time.Hour), 0}} {
		s := newShelf(append(slices.Clone(full), tech...)...)
		s.genres["u"], s.seenAt["u"] = []domain.Genre{domain.Music, domain.Tech}, c.seen
		s.followed, s.disliked = []string{"friend"}, []string{"disliked"}
		s.swept[domain.VN], s.swept[domain.US] = start, start
		for _, clip := range tech {
			s.views["u"] = append(s.views["u"], clip.ID)
		}
		tk := &tiktok{}
		k := keeper(s, &drive{}, tk)
		for range 4 {
			if err := errors.Join(k.Gather(ctx), k.Fill(ctx)); err != nil {
				t.Fatal(err)
			}
		}
		ready, strangers := 0, 0
		for _, clip := range s.clips {
			if clip.Genre == domain.Tech && clip.Ready && !slices.Contains(s.views["u"], clip.ID) && clip.Handle != "friend" {
				ready++
			}
		}
		for _, handle := range tk.read {
			if handle != "friend" {
				strangers++
			}
			if handle == "disliked" || handle == "stranger2" {
				t.Errorf("%s: read %s", name, handle)
			}
		}
		if ready != c.want || strangers > strangersAtOnce || (strangers == 0) != (c.want == 0) {
			t.Errorf("%s: %d clips of channels not followed, want %d, having read %v", name, ready, c.want, tk.read)
		}
	}
}

func TestAStrangerIsReadOnceADay(t *testing.T) {
	s := newShelf(domain.Clip{ID: "1", Handle: "stranger", Genre: domain.Tech, Region: domain.VN, DurationS: 30, Ready: true})
	s.genres["u"], s.seenAt["u"], s.views["u"] = []domain.Genre{domain.Tech}, start, []string{"1"}
	s.swept[domain.VN], s.swept[domain.US] = start, start
	tk := &tiktok{fails: true}
	k := keeper(s, &drive{}, tk)
	for range 5 {
		_ = k.Fill(ctx)
		_ = k.Gather(ctx)
	}
	if len(tk.read) != 1 {
		t.Fatalf("asked %d times", len(tk.read))
	}
}

func TestAChannelRefusedIsNotAskedForEveryMinute(t *testing.T) {
	s := newShelf()
	s.genres["u"], s.followed = nil, []string{"friend"}
	s.swept[domain.VN], s.swept[domain.US] = start, start
	tk := &tiktok{fails: true}
	k := keeper(s, &drive{}, tk)
	_, _ = k.Gather(ctx), k.Gather(ctx)
	if len(tk.read) != 1 {
		t.Fatalf("asked %d times", len(tk.read))
	}
	k.now = func() time.Time { return start.Add(channelEvery) }
	s.swept[domain.VN], s.swept[domain.US] = start.Add(channelEvery), start.Add(channelEvery)
	if _ = k.Gather(ctx); len(tk.read) != 2 {
		t.Fatal("never asked again")
	}
}

func TestAChannelReadBeforeARestartIsNotReadAgainUntilItsHour(t *testing.T) {
	s := newShelf()
	s.genres["u"], s.followed = nil, []string{"friend", "refused"}
	s.swept[domain.VN], s.swept[domain.US] = start, start
	tk := &tiktok{refuses: "refused"}
	_ = keeper(s, &drive{}, tk).Gather(ctx)
	_ = keeper(s, &drive{}, tk).Gather(ctx)
	if len(tk.read) != 2 {
		t.Fatalf("read %v", tk.read)
	}
	late := keeper(s, &drive{}, tk)
	late.now = func() time.Time { return start.Add(channelEvery) }
	if _ = late.Gather(ctx); len(tk.read) != 4 {
		t.Fatalf("read %v once its hour had come", tk.read)
	}
}

func TestAChannelNotReachedBeforeARestartIsReadAfterIt(t *testing.T) {
	s := newShelf()
	s.genres["u"], s.followed = nil, []string{"first", "second"}
	s.swept[domain.VN], s.swept[domain.US] = start, start
	stopped, stop := context.WithCancel(ctx)
	tk := &tiktok{during: stop}
	_ = keeper(s, &drive{}, tk).Gather(stopped)
	tk.during = nil
	_ = keeper(s, &drive{}, tk).Gather(ctx)
	slices.Sort(tk.read)
	if got := slices.Compact(tk.read); len(got) != 2 {
		t.Fatalf("read %v", tk.read)
	}
}

func TestTheChannelsDoNotHideAnExplorePageThatGaveNothing(t *testing.T) {
	s := newShelf()
	s.genres["u"] = nil
	k := NewKeeper(s, emptyPage{&tiktok{}}, &drive{}, []ChannelSource{{Handle: "nasa", Region: domain.US}},
		func() time.Time { return start }, quiet)
	_ = k.Gather(ctx)
	k.now = func() time.Time { return start.Add(4*time.Hour + time.Minute) }
	if due, _ := k.due(ctx, domain.US); !due || len(s.clips) == 0 {
		t.Fatalf("read again: %v, with %d clips of the channels", due, len(s.clips))
	}
}

type emptyPage struct{ *tiktok }

func (emptyPage) Explore(context.Context, domain.Region, int64) ([]domain.Found, int64, error) {
	return nil, 500, nil
}

func TestOnlyWhatIsLeftOfTheDaysShareMayBeSpent(t *testing.T) {
	s := newShelf()
	s.genres["u"] = nil
	s.proxy[domain.US], s.swept[domain.VN] = proxyBytesADay-700, start
	tk := &tiktok{}
	if err := keeper(s, &drive{}, tk).Gather(ctx); err != nil || tk.most != 700 {
		t.Fatalf("allowed %d, %v", tk.most, err)
	}
}

func TestBytesSpentAreCountedThoughTheServiceIsStopped(t *testing.T) {
	s := newShelf()
	s.genres["u"] = nil
	stopping, stop := context.WithCancel(ctx)
	_ = keeper(s, &drive{}, &tiktok{during: stop}).Gather(stopping)
	if s.proxy[domain.US] == 0 {
		t.Fatal("a restart forgot what went through the proxy")
	}
}

func TestAListingThatGaveNothingIsReadAgainSoon(t *testing.T) {
	s := newShelf()
	k := keeper(s, &drive{}, &tiktok{fails: true})
	_ = k.Gather(ctx)
	k.now = func() time.Time { return start.Add(21 * time.Minute) }
	if due, _ := k.due(ctx, domain.VN); !due {
		t.Fatal("left empty for six hours")
	}
}

func TestADislikedChannelIsNeitherFetchedNorCounted(t *testing.T) {
	s := newShelf(listed(domain.VN, 60, false)...)
	for i := range s.clips {
		if i < 30 {
			s.clips[i].Handle, s.clips[i].Ready = "bad", i < 25
		}
	}
	s.genres["u"], s.disliked = nil, []string{"bad"}
	picked, _, _ := missing(s.clips, domain.NewTaste(nil, []domain.Region{domain.VN, domain.US}, nil, s.disliked, nil, domain.Lean{}), idleStock, start)
	if len(picked) != idleStock/2 {
		t.Fatalf("%d to fetch of %d", len(picked), idleStock/2)
	}
	for _, c := range picked {
		if c.Handle == "bad" {
			t.Fatal("fetched for nobody")
		}
	}
}

func TestAnOutageIsNotCountedAgainstTheClips(t *testing.T) {
	s := newShelf(listed(domain.VN, 10, false)...)
	d := &drive{refuses: func(string) bool { return true }}
	_ = keeper(s, d, &tiktok{}).Fill(ctx)
	if len(s.refusals) != 0 {
		t.Fatalf("%d clips blamed", len(s.refusals))
	}
	d.refuses = func(id string) bool { return id == "vn3" }
	for range 5 {
		_ = keeper(s, d, &tiktok{}).Fill(ctx)
	}
	if s.refusals["vn3"] != 3 {
		t.Fatalf("a clip nobody can have was tried %d times", s.refusals["vn3"])
	}
}

func TestOnlyAClipThatMayGoIsEvicted(t *testing.T) {
	s := newShelf(listed(domain.VN, 3, true)...)
	s.spare = []string{"vn1"}
	d := &drive{}
	k := keeper(s, d, &tiktok{})
	if err := k.Evict(ctx, "vn1"); err != nil || s.find("vn1").Ready || !slices.Equal(d.removed, []string{"vn1"}) {
		t.Fatalf("%v, removed %v", err, d.removed)
	}
	if err := k.Evict(ctx, "vn0"); !errors.Is(err, domain.ErrNotFound) || !s.find("vn0").Ready || len(d.removed) != 1 {
		t.Fatalf("a clip somebody saved since it was listed: %v, removed %v", err, d.removed)
	}
}

func TestTheShelfAndTheFolderAgreeAfterACrash(t *testing.T) {
	s := newShelf(listed(domain.VN, 3, true)...)
	d := &drive{ids: []string{"vn0", "stray"}}
	if err := keeper(s, d, &tiktok{}).reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if len(d.removed) != 1 || d.removed[0] != "stray" {
		t.Fatalf("removed %v", d.removed)
	}
	if !s.find("vn0").Ready || s.find("vn1").Ready || s.find("vn2").Ready {
		t.Fatal("the shelf still offers files that are not there")
	}
}

func TestNothingIsDoneWhileTheDriveIsAway(t *testing.T) {
	s := newShelf(listed(domain.VN, 30, false)...)
	d := &drive{away: true}
	tk := &tiktok{}
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	keeper(s, d, tk).Run(short)
	if len(d.fetched)+len(tk.asked)+len(d.removed) != 0 {
		t.Fatal("it worked with no drive to work on")
	}
}
