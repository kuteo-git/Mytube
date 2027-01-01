package usecase

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"github.com/lucnguyen/local-youtube/services/clips/internal/domain"
)

// Stock is the shelf as the keeper fills and empties it.
type Stock interface {
	// Watchers are the profiles that have opened the clips, and when each
	// last saw one.
	Watchers(ctx context.Context) ([]Watcher, error)
	Taste(ctx context.Context, userID string) (domain.Taste, error)
	// Unseen is every clip the profile has not seen, on disk or not, without
	// those TikTok refused to the end. For no profile, those nobody has seen.
	Unseen(ctx context.Context, userID string) ([]domain.Clip, error)

	Add(ctx context.Context, clips []domain.Clip) (added int, err error)
	Fetched(ctx context.Context, clip domain.Clip, bytes int64) error
	Refused(ctx context.Context, id string) error

	// OnDisk is the clips it believes are there.
	OnDisk(ctx context.Context) (map[string]bool, error)
	// Spare is what may be deleted: never a saved clip, one
	// seen within the hour, one a phone may still hold, or one nobody has seen
	// in its first two days.
	Spare(ctx context.Context) ([]domain.Spare, error)
	Gone(ctx context.Context, id string) error
	// Forget drops clips never fetched and long found, and old sweeps.
	Forget(ctx context.Context) error

	// Channels are read as their clips have been: the region and the genre
	// most of them are.
	Channels(ctx context.Context, handles []string) ([]ChannelSource, error)
	// AllChannels are those of every clip ever found, followed or not.
	AllChannels(ctx context.Context) ([]ChannelSource, error)
	// Asked is when each channel was last asked for, refused or not: one that
	// TikTok refuses is not to be asked every minute, nor all of them again for
	// a restart.
	Asked(ctx context.Context) (map[string]time.Time, error)
	NoteAsked(ctx context.Context, handle string, at time.Time) error
	Swept(ctx context.Context, region domain.Region, proxyBytes int64) error
	LastSweep(ctx context.Context, region domain.Region) (time.Time, error)
	ProxyBytesToday(ctx context.Context, region domain.Region) (int64, error)
}

type Watcher struct {
	UserID string
	SeenAt time.Time
}

// ChannelSource is a channel read for its newest clips, and what they are
// taken to be.
type ChannelSource struct {
	Handle string
	Region domain.Region
	Genre  domain.Genre
}

// Listings is TikTok, as it lists clips.
type Listings interface {
	// Explore reads every tab of the explore page as seen from the region,
	// and says how much of it went through the proxy. What it read before an
	// error is still given, and it stops once mostProxyBytes are spent.
	Explore(ctx context.Context, region domain.Region, mostProxyBytes int64) (found []domain.Found, proxyBytes int64, err error)
	Channel(ctx context.Context, source ChannelSource) ([]domain.Found, error)
}

// Files is where the clips are kept.
type Files interface {
	// There is false while the drive is not.
	There() bool
	IDs() ([]string, error)
	// Fetch brings a clip and its first frame, and says what it turned out to be.
	Fetch(ctx context.Context, clip domain.Clip) (domain.Clip, int64, error)
	Remove(id string) error
	// Tidy removes what is left of clips that are gone.
	Tidy() error
}

const (
	// Ready for a profile that may open the tab at any moment, and for one
	// swiping now: a swipe every two seconds is through forty in 80 seconds.
	idleStock   = 40
	activeStock = 100
	activeFor   = 15 * time.Minute

	atOnce  = 3
	perPass = 12

	// Of each channel followed or a favourite, whatever else is ready.
	ofAChannel = 3
	favourites = 5
	// How often such a channel is read for its new clips.
	channelEvery = 6 * time.Hour

	// Of each genre wanted, from channels neither followed nor favourites: the
	// explore page is mostly music, and filled the stock with it while a profile
	// that watches tech was left five clips of it.
	ofAGenre = 6
	// Such channels are read a few at a time, and each once a day.
	strangersAtOnce = 6
	strangerEvery   = 24 * time.Hour

	tick = time.Minute
	// Of the proxy, for each of the three regions read through it: a share of
	// its own, so that one read all morning leaves the others their evening.
	proxyBytesADay = 5 << 20 / 3
)

// How often a region is read: as a habit, and at most when clips run out. The
// proxy is metered; the direct listings are only polite.
var sweeps = map[domain.Region]struct {
	habit, hungry time.Duration
	metered       bool
}{
	domain.VN: {6 * time.Hour, 20 * time.Minute, false},
	domain.US: {12 * time.Hour, 4 * time.Hour, true},
	domain.KR: {12 * time.Hour, 4 * time.Hour, true},
	domain.JP: {12 * time.Hour, 4 * time.Hour, true},
}

// Keeper keeps clips on disk ahead of whoever swipes. One loop finds them and
// another fetches, so that a slow reading of TikTok holds up no download.
type Keeper struct {
	stock    Stock
	listings Listings
	files    Files
	// Read beside the explore page of their region, some of whose tabs come
	// back empty.
	channels []ChannelSource
	now      func() time.Time
	logger   *slog.Logger

	fetchNow  chan struct{}
	gatherNow chan struct{}

	mu     sync.Mutex
	hungry map[domain.Region]bool
	// The genres somebody swiping has run out of.
	scarce map[domain.Genre]bool
}

func NewKeeper(stock Stock, listings Listings, files Files, channels []ChannelSource, now func() time.Time, logger *slog.Logger) *Keeper {
	return &Keeper{
		stock: stock, listings: listings, files: files, channels: channels, now: now, logger: logger,
		fetchNow: make(chan struct{}, 1), gatherNow: make(chan struct{}, 1), hungry: map[domain.Region]bool{}, scarce: map[domain.Genre]bool{},
	}
}

// Wake has the stock looked at now rather than at the next tick.
func (k *Keeper) Wake() { nudge(k.fetchNow) }

func nudge(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

func (k *Keeper) Run(ctx context.Context) {
	if k.files.There() {
		if err := k.reconcile(ctx); err != nil {
			k.logger.Error("reconcile the clips on disk", "error", err)
		}
	}
	var loops sync.WaitGroup
	loops.Go(func() { k.loop(ctx, k.gatherNow, k.Gather) })
	loops.Go(func() { k.loop(ctx, k.fetchNow, k.Fill) })
	loops.Wait()
}

func (k *Keeper) loop(ctx context.Context, now <-chan struct{}, work func(context.Context) error) {
	ticks := time.NewTicker(tick)
	defer ticks.Stop()
	for {
		if k.files.There() {
			if err := work(ctx); err != nil && ctx.Err() == nil {
				k.logger.Error("keep clips", "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticks.C:
		case <-now:
		}
	}
}

// reconcile makes the shelf and the folder agree after a stop at any point.
func (k *Keeper) reconcile(ctx context.Context) error {
	believed, err := k.stock.OnDisk(ctx)
	if err != nil {
		return err
	}
	there, err := k.files.IDs()
	if err != nil {
		return err
	}
	for _, id := range there {
		if !believed[id] {
			if err := k.files.Remove(id); err != nil {
				return err
			}
		}
		delete(believed, id)
	}
	for id := range believed {
		if err := k.stock.Gone(ctx, id); err != nil {
			return err
		}
	}
	return k.files.Tidy()
}

// Gather reads the channels somebody likes, a few others of the genres that
// somebody has run out of, and then TikTok's listings for
// each region that somebody chose and is due: the channels first, being a few
// seconds each and what somebody has just asked for. One region that cannot be
// read holds up no other.
func (k *Keeper) Gather(ctx context.Context) error {
	tastes, err := k.tastes(ctx)
	if err != nil {
		return err
	}
	asked, err := k.stock.Asked(ctx)
	if err != nil {
		return err
	}
	if err := k.readLiked(ctx, tastes, asked); err != nil {
		return err
	}
	if err := k.readStrangers(ctx, tastes, asked); err != nil {
		return err
	}
	var failed []error
	// Vietnam last: it is the quickest to fill, being read the most often.
	for _, region := range slices.Backward(domain.Regions) {
		if !slices.ContainsFunc(tastes, func(t domain.Taste) bool { return slices.Contains(t.Regions(), region) }) {
			continue
		}
		due, err := k.due(ctx, region)
		if err == nil && due {
			err = k.sweep(ctx, region)
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("region %s: %w", region, err))
		}
	}
	return errors.Join(failed...)
}

// tastes is of every profile that has opened the clips, or before any has, the
// one a newcomer starts with.
func (k *Keeper) tastes(ctx context.Context) ([]domain.Taste, error) {
	watchers, err := k.stock.Watchers(ctx)
	if err != nil {
		return nil, err
	}
	if len(watchers) == 0 {
		return []domain.Taste{{}}, nil
	}
	out := make([]domain.Taste, len(watchers))
	for i, w := range watchers {
		if out[i], err = k.stock.Taste(ctx, w.UserID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// readLiked reads the channels followed and the favourites, each at its hour.
func (k *Keeper) readLiked(ctx context.Context, tastes []domain.Taste, asked map[string]time.Time) error {
	var due []string
	for _, taste := range tastes {
		for _, handle := range append(slices.Collect(maps.Keys(taste.Followed)), taste.Favourites(favourites)...) {
			if k.now().Sub(asked[handle]) >= channelEvery {
				asked[handle] = k.now()
				due = append(due, handle)
			}
		}
	}
	if len(due) == 0 {
		return nil
	}
	sources, err := k.stock.Channels(ctx, due)
	if err != nil {
		return err
	}
	return k.add(ctx, "read channels somebody likes", sources)
}

// readStrangers reads channels nobody follows, of the genres that ran out: a
// channel is known by the one clip the explore page had, and has more.
func (k *Keeper) readStrangers(ctx context.Context, tastes []domain.Taste, asked map[string]time.Time) error {
	k.mu.Lock()
	scarce := k.scarce
	k.scarce = map[domain.Genre]bool{}
	k.mu.Unlock()
	if len(scarce) == 0 {
		return nil
	}
	known, err := k.stock.AllChannels(ctx)
	if err != nil {
		return err
	}
	rand.Shuffle(len(known), func(i, j int) { known[i], known[j] = known[j], known[i] })
	var due []ChannelSource
	for _, source := range known {
		if len(due) == strangersAtOnce {
			break
		}
		welcome := func(t domain.Taste) bool {
			return t.Wants(source.Genre) && !t.Hides(domain.Clip{Handle: source.Handle, Region: source.Region})
		}
		// One followed was asked for as such, and more lately than this.
		if scarce[source.Genre] && k.now().Sub(asked[source.Handle]) >= strangerEvery && slices.ContainsFunc(tastes, welcome) {
			asked[source.Handle] = k.now()
			due = append(due, source)
		}
	}
	if len(due) == 0 {
		return nil
	}
	return k.add(ctx, "read channels of genres that ran out", due)
}

// add puts the channels' newest clips on the shelf.
func (k *Keeper) add(ctx context.Context, what string, sources []ChannelSource) error {
	found := k.read(ctx, sources)
	added, err := k.stock.Add(ctx, wanted(found))
	if err != nil {
		return err
	}
	k.logger.Info(what, "channels", len(sources), "listed", len(found), "new", added)
	k.Wake()
	return nil
}

// read is the channels' newest clips; one that cannot be read is left out.
func (k *Keeper) read(ctx context.Context, sources []ChannelSource) (found []domain.Found) {
	for _, source := range sources {
		clips, err := k.listings.Channel(ctx, source)
		if ctx.Err() != nil {
			return found
		}
		if err := k.stock.NoteAsked(ctx, source.Handle, k.now()); err != nil {
			k.logger.Error("note a channel asked", "channel", source.Handle, "error", err)
		}
		if err != nil {
			k.logger.Warn("read a channel", "channel", source.Handle, "error", err)
			continue
		}
		found = append(found, clips...)
	}
	return found
}

func wanted(found []domain.Found) (out []domain.Clip) {
	for _, f := range found {
		if f.Wanted() {
			out = append(out, f.Clip)
		}
	}
	return out
}

func (k *Keeper) due(ctx context.Context, region domain.Region) (bool, error) {
	at, err := k.stock.LastSweep(ctx, region)
	if err != nil {
		return false, err
	}
	k.mu.Lock()
	every := sweeps[region].habit
	if k.hungry[region] {
		every = sweeps[region].hungry
	}
	k.mu.Unlock()
	return k.now().Sub(at) >= every, nil
}

func (k *Keeper) sweep(ctx context.Context, region domain.Region) error {
	spent, err := k.stock.ProxyBytesToday(ctx, region)
	if err != nil {
		return err
	}
	var found []domain.Found
	var proxyBytes int64
	if !sweeps[region].metered || spent < proxyBytesADay {
		found, proxyBytes, err = k.listings.Explore(ctx, region, proxyBytesADay-spent)
		if err != nil {
			k.logger.Warn("read the explore page", "region", region, "found", len(found), "error", err)
		}
	}
	// Written before anything else can fail, being stopped included: bytes
	// spent are spent.
	if err := k.stock.Swept(context.WithoutCancel(ctx), region, proxyBytes); err != nil {
		return err
	}

	explored := len(found)
	var ofRegion []ChannelSource
	for _, source := range k.channels {
		if source.Region == region {
			ofRegion = append(ofRegion, source)
		}
	}
	found = append(found, k.read(ctx, ofRegion)...)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	wanted := wanted(found)
	added, err := k.stock.Add(ctx, wanted)
	if err != nil {
		return err
	}
	k.mu.Lock()
	// Nothing on the explore page is TikTok or the wifi away, whatever the
	// channels gave: not to be left for half a day.
	k.hungry[region] = explored == 0
	k.mu.Unlock()
	k.logger.Info("found clips", "region", region, "explored", explored, "listed", len(found), "wanted", len(wanted), "new", added, "proxy_bytes", proxyBytes)
	k.Wake()
	if err := k.stock.Forget(ctx); err != nil {
		return err
	}
	return k.files.Tidy()
}

// Fill fetches until every profile has its stock, or there is nothing left to
// fetch.
func (k *Keeper) Fill(ctx context.Context) error {
	for ctx.Err() == nil {
		wanted, err := k.wanted(ctx)
		if err != nil || len(wanted) == 0 {
			return err
		}
		if k.fetch(ctx, wanted) == 0 {
			return nil
		}
	}
	return ctx.Err()
}

// Spare is what may be deleted to make room.
func (k *Keeper) Spare(ctx context.Context) ([]domain.Spare, error) { return k.stock.Spare(ctx) }

// Evict deletes a clip that may still be: since it was listed, somebody may
// have saved it or been offered it.
func (k *Keeper) Evict(ctx context.Context, id string) error {
	spare, err := k.stock.Spare(ctx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(spare, func(s domain.Spare) bool { return s.ID == id }) {
		return domain.ErrNotFound
	}
	// Off the shelf first, so that a file missing is never one on offer.
	if err := k.stock.Gone(ctx, id); err != nil {
		return err
	}
	return k.files.Remove(id)
}

// wanted is the next few to fetch: whoever is swiping first, then those who
// have, then a few nobody has seen for a profile's first time.
func (k *Keeper) wanted(ctx context.Context) ([]domain.Clip, error) {
	watchers, err := k.stock.Watchers(ctx)
	if err != nil {
		return nil, err
	}
	var active, idle []Watcher
	for _, w := range watchers {
		if k.now().Sub(w.SeenAt) < activeFor {
			active = append(active, w)
		} else {
			idle = append(idle, w)
		}
	}
	var out []domain.Clip
	taken := map[string]bool{}
	for i, w := range append(append(active, idle...), Watcher{}) {
		target := idleStock
		if i < len(active) {
			target = activeStock
		}
		taste, err := k.stock.Taste(ctx, w.UserID)
		if err != nil {
			return nil, err
		}
		unseen, err := k.stock.Unseen(ctx, w.UserID)
		if err != nil {
			return nil, err
		}
		picked, short, scarce := missing(unseen, taste, target, k.now())
		// Only for somebody swiping: an unopened tab would have TikTok read
		// every twenty minutes for a genre it seldom has.
		if i < len(active) {
			k.starve(short, scarce)
		}
		for _, clip := range picked {
			if !taken[clip.ID] {
				taken[clip.ID] = true
				out = append(out, clip)
			}
			if len(out) == perPass {
				return out, nil
			}
		}
	}
	return out, nil
}

// missing is what to fetch for a stock of target, of each region as much as its
// share, the regions turn about; and the regions and the genres that have not
// enough to choose from.
// The stock is of the genres the profile wants: others only make up the
// number, or a taste for something rare would fetch the rest without end. A
// few of each channel sought come before it and are not counted in it: the
// stock being full is no reason for a like to bring nothing. A few of each
// genre wanted come after it for the same reason.
func missing(unseen []domain.Clip, taste domain.Taste, target int, now time.Time) (picked []domain.Clip, short []domain.Region, scarce []domain.Genre) {
	random := rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
	// Of a channel's news only the new counts: three clips of last week are no
	// reason to leave today's. With none new, it is as any other.
	type channel struct {
		handle string
		news   bool
	}
	sought, has := map[channel][]domain.Clip{}, map[channel]int{}
	for _, clip := range unseen {
		news := domain.FreshNews(clip, now)
		switch {
		case !taste.Seeks(clip), taste.Hides(clip):
		case clip.Ready:
			has[channel{clip.Handle, false}]++
			if news {
				has[channel{clip.Handle, true}]++
			}
		default:
			sought[channel{clip.Handle, false}] = append(sought[channel{clip.Handle, false}], clip)
			if news && taste.Followed[clip.Handle] {
				sought[channel{clip.Handle, true}] = append(sought[channel{clip.Handle, true}], clip)
			}
		}
	}
	for of, clips := range sought {
		if _, new := sought[channel{of.handle, true}]; new && !of.news {
			continue
		}
		picked = append(picked, domain.Choose(clips, taste, nil, ofAChannel-has[of], now, random)...)
	}
	regions := taste.Regions()
	turns := make([][]domain.Clip, len(regions))
	longest := 0
	for at, region := range regions {
		share := taste.Share(region)
		each := int(math.Round(share.Of * float64(target)))
		ready, readyWanted, readyMost := 0, 0, 0
		var wanted, most, others []domain.Clip
		for _, clip := range unseen {
			wants := taste.Wants(clip.Genre)
			switch {
			case clip.Region != region, taste.Hides(clip), taste.Seeks(clip):
			case clip.Ready && wants:
				ready, readyWanted = ready+1, readyWanted+1
				if clip.MostViewed {
					readyMost++
				}
			case clip.Ready:
				ready++
			case wants && clip.MostViewed && share.MostViewed > 0:
				most = append(most, clip)
			case wants:
				wanted = append(wanted, clip)
			default:
				others = append(others, clip)
			}
		}
		// Besides the number: a region pulled back by its most viewed clips has
		// none of them for being full of others.
		needMost := int(math.Ceil(share.MostViewed*float64(each))) - readyMost
		picks := domain.Choose(most, taste, nil, max(0, needMost), now, random)
		if need := each - readyWanted - len(picks); need > 0 {
			more := domain.Choose(append(wanted, left(most, picks)...), taste, nil, need, now, random)
			picks = append(picks, more...)
			if len(more) < need {
				short = append(short, region)
				picks = append(picks, domain.Choose(others, taste, nil, max(0, each-ready-len(picks)), now, random)...)
			}
		}
		turns[at] = picks
		longest = max(longest, len(picks))
	}
	for i := range longest {
		for _, picks := range turns {
			if i < len(picks) {
				picked = append(picked, picks[i])
			}
		}
	}

	// A newcomer has chosen none, and is shown whatever there is.
	if len(taste.Chosen) == 0 {
		return picked, short, nil
	}
	taken := map[string]bool{}
	for _, clip := range picked {
		taken[clip.ID] = true
	}
	coming := map[domain.Genre]int{}
	more := map[domain.Genre][]domain.Clip{}
	for _, clip := range unseen {
		switch {
		case taste.Seeks(clip), taste.Hides(clip):
		case clip.Ready, taken[clip.ID]:
			coming[clip.Genre]++
		default:
			more[clip.Genre] = append(more[clip.Genre], clip)
		}
	}
	for _, genre := range domain.Genres {
		need := ofAGenre - coming[genre]
		if need <= 0 || !taste.Wants(genre) {
			continue
		}
		picks := domain.Choose(more[genre], taste, nil, need, now, random)
		picked = append(picked, picks...)
		if len(picks) < need {
			scarce = append(scarce, genre)
		}
	}
	return picked, short, scarce
}

// left is the clips not picked.
func left(clips, picked []domain.Clip) []domain.Clip {
	return slices.DeleteFunc(slices.Clone(clips), func(c domain.Clip) bool {
		return slices.ContainsFunc(picked, func(p domain.Clip) bool { return p.ID == c.ID })
	})
}

// starve has regions read again sooner than out of habit, and more channels of
// the genres.
func (k *Keeper) starve(regions []domain.Region, genres []domain.Genre) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, region := range regions {
		if !k.hungry[region] {
			k.hungry[region] = true
			nudge(k.gatherNow)
		}
	}
	for _, genre := range genres {
		k.scarce[genre] = true
	}
}

// fetch brings the clips a few at a time and says how many came. A clip
// refused is counted against it, unless all of several were: that is the wifi
// or TikTok, and no fault of theirs.
func (k *Keeper) fetch(ctx context.Context, clips []domain.Clip) int {
	var (
		wait    sync.WaitGroup
		mu      sync.Mutex
		refused []string
		came    int
		slots   = make(chan struct{}, atOnce)
	)
	for _, clip := range clips {
		slots <- struct{}{}
		wait.Go(func() {
			defer func() { <-slots }()
			got, bytes, err := k.files.Fetch(ctx, clip)
			if err == nil {
				err = k.stock.Fetched(ctx, got, bytes)
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if ctx.Err() == nil {
					k.logger.Warn("fetch a clip", "clip", clip.ID, "error", err)
				}
				refused = append(refused, clip.ID)
				return
			}
			came++
		})
	}
	wait.Wait()
	outage := came == 0 && len(clips) > atOnce
	if outage || ctx.Err() != nil {
		return came
	}
	for _, id := range refused {
		if err := k.stock.Refused(ctx, id); err != nil {
			k.logger.Error("count a refusal", "clip", id, "error", err)
		}
	}
	k.logger.Info("fetched clips", "came", came, "refused", len(refused))
	return came
}
