package api

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	ingestv1 "github.com/lucnguyen/local-youtube/gen/go/ingest/v1"
	"github.com/lucnguyen/local-youtube/services/gateway/internal/plex"
)

// The agent's reach into what the household is watching: agent_watching.go
// decides, this reads the catalog and Plex for it.

// agentHistoryRead is how much of a member's history is read for what they
// are in the middle of: more than fifteen days of an ordinary household.
const agentHistoryRead = 80

// agentNobodyWatched is how many films nobody has started a household
// question offers.
const agentNobodyWatched = 6

// filmNotes is every kept movie and show as cards with where the asker is
// in each: a show being watched comes as its episode first, which plays.
func (t *gatewayAgentTools) filmNotes(ix *filmIndex, states map[string]filmState, keep func(plex.Item) bool, now time.Time) []agentCard {
	var out []agentCard
	for _, m := range ix.movies {
		if !keep(m) {
			continue
		}
		card := agentCard{Source: sourceFilms, Film: filmPtr(t.g.movieCard(ix, m, states))}
		if n, ok := movieNote(m, states[filmID(m.Key)]); ok {
			card = noted(card, n, now)
		}
		out = append(out, card)
	}
	for _, s := range ix.shows {
		if !keep(s) {
			continue
		}
		card := agentCard{Source: sourceFilms, Film: filmPtr(t.g.showCard(ix, s, states))}
		if ep, n, ok := showNote(ix.episodes[s.Key], states); ok {
			if n.kind == watchDone {
				card = noted(card, n, now)
			} else {
				out = append(out, noted(agentCard{Source: sourceFilms, Film: filmPtr(episodeCard(s, ep, states[filmID(ep.Key)]))}, n, now))
			}
		}
		out = append(out, card)
	}
	return out
}

func filmPtr(c filmCardDTO) *filmCardDTO { return &c }

// filmOf is the movie or show a card stands for: an episode's show.
func filmOf(c agentCard) string {
	if c.Film != nil && c.Film.Kind == string(plex.KindEpisode) {
		return c.Film.ShowID
	}
	return c.id()
}

func (t *gatewayAgentTools) filmsAsked(ctx context.Context, ask filmAsk) ([]agentCard, string, error) {
	ix := t.filmIndex(ctx)
	if ix == nil {
		return nil, "", nil
	}
	now := time.Now()
	rank := map[string]int64{}
	var target plex.Item
	if like := strings.TrimSpace(ask.Like); like != "" {
		found := false
		for _, it := range append(append([]plex.Item{}, ix.movies...), ix.shows...) {
			if filmMatches(it, like) {
				target, found = it, true
				break
			}
		}
		if !found {
			return nil, fmt.Sprintf("Plex has no film called %q to compare with; search YouTube for films like it", like), nil
		}
	}
	heard := map[string]bool{}
	if ask.Vietnamese {
		heard = t.g.heardInVietnamese(ctx, ix)
	}
	keep := func(it plex.Item) bool {
		if !filmAskKeeps(ask, ix, it, now, func(it plex.Item) bool { return heard[it.Key] }) {
			return false
		}
		switch {
		case target.Key != "":
			score := likeScore(target, it)
			rank[filmID(it.Key)] = int64(score)
			return score > 0
		case ask.New:
			rank[filmID(it.Key)] = filmArrived(ix, it).Unix()
		}
		return true
	}
	states, err := t.g.filmStates(ctx, t.userID, ix.playable())
	if err != nil {
		states = map[string]filmState{}
	}
	cards := t.filmNotes(ix, states, keep, now)
	sort.SliceStable(cards, func(i, j int) bool { return rank[filmOf(cards[i])] > rank[filmOf(cards[j])] })
	if len(cards) > agentPlaylistSize {
		cards = cards[:agentPlaylistSize]
	}
	if len(cards) == 0 {
		return nil, "Plex has no film that fits that", nil
	}
	if target.Key != "" {
		return cards, fmt.Sprintf("search_films found films like %s, most alike first", target.Title), nil
	}
	return cards, "", nil
}

// vietnameseHeard caches whether a film's file carries a Vietnamese track,
// by key and the time Plex last changed it.
var vietnameseHeard sync.Map

// heardInVietnamese is the movies and shows whose file (a show's first
// episode's) carries a Vietnamese track, a dub or the household's own
// narration mixed in, read from Plex at most once per change.
func (g *Gateway) heardInVietnamese(ctx context.Context, ix *filmIndex) map[string]bool {
	fs := g.films()
	if fs == nil {
		return nil
	}
	type film struct{ key, file string }
	var films []film
	for _, m := range ix.movies {
		films = append(films, film{m.Key, m.Key})
	}
	for _, s := range ix.shows {
		if eps := ix.episodes[s.Key]; len(eps) > 0 {
			films = append(films, film{s.Key, eps[0].Key})
		}
	}
	out := map[string]bool{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for _, f := range films {
		it, _ := ix.item(f.file)
		cacheKey := f.file + "@" + strconv.FormatInt(it.UpdatedAt.Unix(), 10)
		if v, ok := vietnameseHeard.Load(cacheKey); ok {
			out[f.key] = v.(bool)
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			full, err := fs.lib.Item(ctx, f.file)
			if err != nil {
				return
			}
			vi := false
			if part, ok := full.FirstPart(); ok {
				for _, s := range filmAudioTracks(part.Streams) {
					vi = vi || s.Language == "vi"
				}
			}
			vietnameseHeard.Store(cacheKey, vi)
			mu.Lock()
			out[f.key] = vi
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

func (t *gatewayAgentTools) historyOf(ctx context.Context, userID string) []*catalogv1.Video {
	resp, err := t.g.catalog.ListHistory(ctx, connect.NewRequest(&catalogv1.ListHistoryRequest{UserId: userID, PageSize: agentHistoryRead}))
	if err != nil {
		return nil
	}
	return resp.Msg.GetVideos()
}

// continuingOf is what one member is in the middle of, the latest first.
// member names them in the notes; empty for the asker.
func (t *gatewayAgentTools) continuingOf(ctx context.Context, ix *filmIndex, userID, member string, now time.Time) ([]agentCard, []*catalogv1.Video) {
	var cards []agentCard
	if ix != nil {
		if states, err := t.g.filmStates(ctx, userID, ix.playable()); err == nil {
			cards = continuingFilms(t.g, ix, states, now, member)
		}
	}
	history := t.historyOf(ctx, userID)
	return latestOfEach(append(cards, continuingVideos(history, now, member)...)), history
}

// nextParts is the next part of each long video the asker finished lately
// whose title names a part, from the same channel: among what they have
// opened, then in the library, then on YouTube.
func (t *gatewayAgentTools) nextParts(ctx context.Context, history []*catalogv1.Video, now time.Time) []agentCard {
	finished := finishedParts(history, now)
	found := make([]agentCard, len(finished))
	var wg sync.WaitGroup
	for i, v := range finished {
		wg.Add(1)
		go func() {
			defer wg.Done()
			next := func(cards []agentCard) bool {
				for _, c := range cards {
					if c.Video == nil || !strings.EqualFold(c.Video.ChannelName, v.GetChannel().GetName()) || !isNextPart(v.GetTitle(), c.Video.Title) {
						continue
					}
					found[i] = noted(c, watchNote{kind: watchNextPart, of: v.GetTitle(), at: v.GetUserState().GetLastWatchedAt().AsTime()}, now)
					return true
				}
				return false
			}
			if opened, seen := nextInHistory(v, history); seen {
				if opened != nil {
					next(libraryCards(sourceHistory, []*catalogv1.Video{opened}))
				}
				return
			}
			title := nextPartTitle(v.GetTitle())
			if cards, err := t.library(ctx, title); err == nil && next(cards) {
				return
			}
			if cards, err := t.youtube(ctx, title, ingestv1.UploadedWithin_UPLOADED_WITHIN_UNSPECIFIED, 10); err == nil {
				next(cards)
			}
		}()
	}
	wg.Wait()
	var out []agentCard
	for _, c := range found {
		if c.Video != nil {
			out = append(out, c)
		}
	}
	return out
}

func (t *gatewayAgentTools) profiles() []profile {
	profilesMu.Lock()
	defer profilesMu.Unlock()
	return t.g.loadProfiles()
}

func (t *gatewayAgentTools) continuing(ctx context.Context, who string, maxMinutes int) ([]agentCard, string, error) {
	cards, text, err := t.continuingAnyLength(ctx, who)
	if maxMinutes <= 0 || err != nil {
		return cards, text, err
	}
	if cards = fittingIn(cards, maxMinutes); len(cards) == 0 {
		return nil, fmt.Sprintf("continue_watching: nothing they are in the middle of fits in %d minutes", maxMinutes), nil
	}
	return cards, fmt.Sprintf("%s, only what fits in %d minutes (by its time left)", text, maxMinutes), nil
}

func (t *gatewayAgentTools) continuingAnyLength(ctx context.Context, who string) ([]agentCard, string, error) {
	ix := t.filmIndex(ctx)
	now := time.Now()
	who = strings.TrimSpace(who)
	switch {
	case who == "" || foldVietnamese(who) == "me":
		cards, history := t.continuingOf(ctx, ix, t.userID, "", now)
		cards = latestOfEach(append(cards, t.nextParts(ctx, history, now)...))
		if len(cards) == 0 {
			return nil, "continue_watching: they are in the middle of nothing from the last 15 days", nil
		}
		return cards, "continue_watching is what they are in the middle of, the latest first", nil
	case foldVietnamese(who) == "everyone":
		return t.everyoneWatching(ctx, ix, now)
	}
	list := t.profiles()
	p, ok := profileNamed(list, who)
	if !ok {
		names := make([]string, 0, len(list))
		for _, p := range list {
			names = append(names, p.Name)
		}
		return nil, fmt.Sprintf("nobody at home is called %q; the members are %s", who, strings.Join(names, ", ")), nil
	}
	member := p.Name
	if p.ID == t.userID {
		member = ""
	}
	cards, _ := t.continuingOf(ctx, ix, p.ID, member, now)
	if len(cards) == 0 {
		return nil, fmt.Sprintf("continue_watching: %s is in the middle of nothing from the last 15 days", p.Name), nil
	}
	return cards, fmt.Sprintf("continue_watching is what %s is in the middle of, the latest first", p.Name), nil
}

// everyoneWatching is what each member is in the middle of, then the films
// nobody at home has started, the newest first.
func (t *gatewayAgentTools) everyoneWatching(ctx context.Context, ix *filmIndex, now time.Time) ([]agentCard, string, error) {
	list := t.profiles()
	var cards []agentCard
	touched := map[string]bool{}
	for _, p := range list {
		member := p.Name
		if p.ID == t.userID {
			member = ""
		}
		mine, _ := t.continuingOf(ctx, ix, p.ID, member, now)
		cards = append(cards, mine...)
		if ix == nil {
			continue
		}
		if states, err := t.g.filmStates(ctx, p.ID, ix.playable()); err == nil {
			for id, st := range states {
				if st.fraction > filmStartedFraction {
					touched[id] = true
				}
			}
		}
	}
	sort.SliceStable(cards, func(i, j int) bool { return cards[i].watchedAt.After(cards[j].watchedAt) })
	if ix != nil {
		untouched := func(it plex.Item) bool {
			if touched[filmID(it.Key)] {
				return false
			}
			for _, e := range ix.episodes[it.Key] {
				if touched[filmID(e.Key)] {
					return false
				}
			}
			return true
		}
		nobody := 0
		for _, c := range t.filmNotes(ix, map[string]filmState{}, untouched, now) {
			if nobody == agentNobodyWatched {
				break
			}
			cards = append(cards, noted(c, watchNote{kind: watchNobody}, now))
			nobody++
		}
	}
	names := make([]string, 0, len(list))
	for _, p := range list {
		names = append(names, p.Name)
	}
	return cards, "continue_watching is everyone at home (" + strings.Join(names, ", ") + "): what each is in the middle of, then films nobody has started", nil
}

func (t *gatewayAgentTools) stopReminding(ctx context.Context, title string) (string, error) {
	want := foldVietnamese(strings.TrimSpace(title))
	if want == "" {
		return "stop_reminding: no title", nil
	}
	matches := func(name string) bool {
		n := foldVietnamese(name)
		return strings.Contains(n, want) || strings.Contains(want, n)
	}
	if ix := t.filmIndex(ctx); ix != nil {
		states, err := t.g.filmStates(ctx, t.userID, ix.playable())
		if err != nil {
			return "", err
		}
		for _, m := range ix.movies {
			if st := states[filmID(m.Key)]; st.inProgress() && matches(m.Title) {
				if err := t.g.markFilmWatched(ctx, t.userID, []plex.Item{m}); err != nil {
					return "", err
				}
				return fmt.Sprintf("Marked %s as watched: it is no longer offered to continue.", m.Title), nil
			}
		}
		for _, s := range ix.shows {
			if _, n, ok := showNote(ix.episodes[s.Key], states); ok && n.kind != watchDone && matches(s.Title) {
				if err := t.g.markFilmWatched(ctx, t.userID, ix.episodes[s.Key]); err != nil {
					return "", err
				}
				return fmt.Sprintf("Marked every episode of %s as watched: it is no longer offered; a new episode will be.", s.Title), nil
			}
		}
	}
	for _, v := range t.historyOf(ctx, t.userID) {
		us := v.GetUserState()
		if us == nil || !matches(v.GetTitle()) {
			continue
		}
		if st := (filmState{fraction: us.GetWatchProgress()}); !st.inProgress() {
			continue
		}
		if _, err := t.g.catalog.RecordWatchProgress(ctx, connect.NewRequest(&catalogv1.RecordWatchProgressRequest{
			UserId: t.userID, VideoId: v.GetId(), PositionSeconds: v.GetDurationSeconds(), WatchedFraction: 1,
		})); err != nil {
			return "", err
		}
		return fmt.Sprintf("Marked %q as watched: it is no longer offered to continue.", v.GetTitle()), nil
	}
	return fmt.Sprintf("Nothing they are in the middle of is called %q.", title), nil
}
