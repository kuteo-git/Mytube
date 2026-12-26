package api

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/lucnguyen/local-youtube/services/gateway/internal/plex"
)

// Opening a series: at the episode they are in, the ones after it playing on.

type openingKind int

const (
	openFirst openingKind = iota + 1
	openResumed
	openNext
	openAsked
	// openNothing: they have watched all of it, and are asked before the
	// first is opened again.
	openNothing
)

// episodeOpening is which of a list's episodes is opened, and why that one.
type episodeOpening struct {
	at  int
	why openingKind
}

// opening is where somebody who asks for the series, and names no episode,
// carries on.
func (l episodeList) opening() episodeOpening {
	if l.reached == nil {
		// Plex keeps a show's specials as season 0, before its first episode.
		first := slices.IndexFunc(l.episodes, func(e seriesEpisode) bool { return e.season > 0 })
		return episodeOpening{at: max(first, 0), why: openFirst}
	}
	if !l.reached.finished {
		if at := l.indexOf(l.reached.season, l.reached.number); at >= 0 {
			return episodeOpening{at: at, why: openResumed}
		}
	}
	next := slices.IndexFunc(l.episodes, func(e seriesEpisode) bool { return l.reached.before(e.season, e.number) })
	if next < 0 {
		return episodeOpening{why: openNothing}
	}
	return episodeOpening{at: next, why: openNext}
}

// openingAt is the episode asked for by its number; false when the list has
// none. With no season named, the one they are in is meant.
func (l episodeList) openingAt(season, number int) (episodeOpening, bool) {
	if season == 0 && l.reached != nil {
		if at := l.indexOf(l.reached.season, number); at >= 0 {
			return episodeOpening{at: at, why: openAsked}, true
		}
	}
	at := slices.IndexFunc(l.episodes, func(e seriesEpisode) bool {
		return e.number == number && (season == 0 && e.season > 0 || e.season == season)
	})
	return episodeOpening{at: at, why: openAsked}, at >= 0
}

func (l episodeList) indexOf(season, number int) int {
	return slices.IndexFunc(l.episodes, func(e seriesEpisode) bool { return e.season == season && e.number == number })
}

// seriesTitle is the series an episode's card is of; empty for anything else.
func seriesTitle(c agentCard) string {
	if f := c.Film; f != nil {
		if f.Kind == string(plex.KindEpisode) {
			return f.Title
		}
		return ""
	}
	if c.Video == nil {
		return ""
	}
	return seriesName(c.Video.Title)
}

// seriesFor is the list a card belongs to, looked for with a line on the
// screen: the first time takes seconds. False when it is no episode, or its
// series is not found.
func seriesFor(ctx context.Context, rec *agentRecord, q agentQuestion, src agentTools, card agentCard, emit func(agentEvent)) (episodeList, bool) {
	title := seriesTitle(card)
	if title == "" {
		return episodeList{}, false
	}
	rec.Status = "Mình mở " + title + " cho bạn nha."
	if q.English {
		rec.Status = "Opening " + title + "."
	}
	emit(agentEvent{Type: "reply", Text: rec.Status, Code: statusLooking})
	lookCtx, cancel := context.WithTimeout(ctx, agentEpisodesBudget)
	defer cancel()
	list, err := src.episodes(lookCtx, title, 0)
	return list, err == nil && len(list.episodes) > 0
}

// openCard opens one card, followed by the rest of its series when it is an
// episode.
func openCard(ctx context.Context, rec agentRecord, q agentQuestion, src agentTools, card agentCard, call string, emit func(agentEvent)) agentRecord {
	if list, ok := seriesFor(ctx, &rec, q, src, card, emit); ok {
		if cards := list.cards(); slices.ContainsFunc(cards, func(c agentCard) bool { return c.id() == card.id() }) {
			return openEpisodes(rec, q, list.name, episodesFrom(cards, card), call, openAsked, emit)
		}
	}
	return openOffered(rec, q, card, call, openingWords(card, q.English), emit)
}

// episodesFrom is the episodes shown from this one on.
func episodesFrom(shown []agentCard, from agentCard) []agentCard {
	at := slices.IndexFunc(shown, func(c agentCard) bool { return c.id() == from.id() })
	return shown[max(at, 0):]
}

// moviesCalled is the household's movies of this name, in full or its first
// words ("13 giờ" is "13 Giờ: Lính Ngầm Benghazi"), so that one is not looked
// for on YouTube as a series, which takes seconds. None when a show has it.
func moviesCalled(ctx context.Context, src agentTools, title string) []agentCard {
	if exact := src.exactFilm(ctx, title); len(exact) > 0 {
		return slices.DeleteFunc(exact, func(c agentCard) bool { return !isMovie(c) })
	}
	asked := titleWords(title)
	if len(asked) < 2 {
		return nil
	}
	found, err := src.films(ctx, title)
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(found, func(c agentCard) bool {
		words := titleWords(c.title())
		return !isMovie(c) || len(words) < len(asked) || !slices.Equal(words[:len(asked)], asked)
	})
}

func isMovie(c agentCard) bool { return c.Film != nil && c.Film.Kind == string(plex.KindMovie) }

// openSeries opens a series where opening says, or asks whether to watch it
// again.
func openSeries(rec agentRecord, q agentQuestion, list episodeList, o episodeOpening, emit func(agentEvent)) agentRecord {
	cards := list.cards()
	if o.why == openNothing {
		// Kept with the turn, so a yes opens it though it has no progress.
		cards[0].NextPart = true
		last := list.episodes[len(list.episodes)-1]
		words := fmt.Sprintf("Bạn xem hết %s rồi, tới tập %d là tập cuối mình tìm thấy. Xem lại từ tập %d không?", list.name, last.number, list.episodes[0].number)
		if q.English {
			words = fmt.Sprintf("You have watched all of %s, up to episode %d, the last I can find. Watch it again from episode %d?", list.name, last.number, list.episodes[0].number)
		}
		return showEpisodes(rec, q, list.name, cards, words, "", emit)
	}
	return openEpisodes(rec, q, list.name, cards[o.at:], episodesTool, o.why, emit)
}

// openEpisodes opens the first of these episodes, the rest playing after it.
func openEpisodes(rec agentRecord, q agentQuestion, series string, cards []agentCard, call string, why openingKind, emit func(agentEvent)) agentRecord {
	if !slices.ContainsFunc(rec.Calls, func(c agentCallNote) bool { return c.Name == call }) {
		rec.Calls = append(rec.Calls, agentCallNote{Name: call, Args: cards[0].id()})
	}
	return showEpisodes(rec, q, series, cards, episodeOpeningWords(episodeName(series, cards, q.English), why, q.English), cards[0].id(), emit)
}

// episodeName is the first of these episodes as somebody says it: the series
// and the number, never the upload's title with its cast and its channel.
func episodeName(series string, cards []agentCard, english bool) string {
	season, number := seasonOf(cards[0]), cards[0].Number
	several := slices.ContainsFunc(cards, func(c agentCard) bool { return seasonOf(c) > 1 })
	switch {
	case several && english:
		return fmt.Sprintf("%s, season %d episode %d", series, season, number)
	case several:
		return fmt.Sprintf("%s phần %d tập %d", series, season, number)
	case english:
		return fmt.Sprintf("%s, episode %d", series, number)
	}
	return fmt.Sprintf("%s tập %d", series, number)
}

// episodeOpeningWords says which episode is opened and why. It cites nothing:
// the cards wear their episode, and ① beside a card that says 37 is neither.
func episodeOpeningWords(name string, why openingKind, english bool) string {
	switch {
	case why == openResumed && english:
		return "Carrying on with " + name + "."
	case why == openResumed:
		return "Mở tiếp " + name + " nha."
	case why == openNext && english:
		return "You finished the one before, so here is " + name + "."
	case why == openNext:
		return "Bạn xem xong tập trước rồi, mình mở " + name + " nha."
	case english:
		return "Opening " + name + "."
	}
	return "Mở " + name + " cho bạn nè."
}

// showEpisodes shows a series' episodes with what is said of them, opening
// one of them when openID names it.
func showEpisodes(rec agentRecord, q agentQuestion, series string, cards []agentCard, words, openID string, emit func(agentEvent)) agentRecord {
	// A playlist is drawn as one, top to bottom, with its number on each row.
	// The app can play all of a playlist only when it is videos.
	rec.Kind = "playlist"
	if cards[0].Film != nil {
		rec.Kind = "films"
	}
	rec.Title, rec.Shown, rec.Answer = series, cards, words
	intent := kindIntent[rec.Kind]
	emit(agentEvent{Type: "cards", Cards: rec.Shown, Intent: intent, PlaylistTitle: rec.Title})
	emit(agentEvent{Type: "answer", Delta: rec.Answer})
	done := agentEvent{Type: "done", Intent: intent, OpenID: openID, MoreQuery: strings.TrimSpace(series)}
	if rec.Kind == "playlist" {
		done.PlaylistTitle = rec.Title
	}
	emit(done)
	return rec
}
