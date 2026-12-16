import { foldForSearch } from '@/features/catalog/application/subscription-list'
import type { FilmCard, FilmId, FilmShelf } from '@/features/films/domain/film'

/**
 * The film the Films page opens on, large: what this profile was watching,
 * else the first movie, else the first show. Null for an empty library.
 */
export function heroCard(shelves: readonly FilmShelf[]): FilmCard | null {
  const first = (kind: FilmShelf['kind']) => shelves.find((s) => s.kind === kind && s.cards.length > 0)?.cards[0]
  return first('continue') ?? first('movies') ?? first('shows') ?? shelves.find((s) => s.cards.length > 0)?.cards[0] ?? null
}

/** The page a card opens: an episode in Continue watching opens its show. */
export function cardPageId(card: FilmCard): FilmId {
  return card.kind === 'episode' ? card.showId : card.id
}

/** A shelf's cards whose title has the query in it, accents or not ("dai chien" finds "Đại Chiến"). */
export function filmsMatching(cards: readonly FilmCard[], query: string): FilmCard[] {
  const q = foldForSearch(query)
  if (q === '') return [...cards]
  return cards.filter((c) => foldForSearch(c.title).includes(q))
}

/** How far a card has been watched, drawn only while it is under way. */
export function shownProgress(card: FilmCard): number {
  if (card.kind === 'show') return 0
  return card.progress > 0 && card.progress < 1 ? card.progress : 0
}

/**
 * The Films tab's shelves, as on the phone app: Continue watching, then each
 * library. Genres are rows inside a library's page, not shelves of the tab.
 */
export function tabShelves(shelves: readonly FilmShelf[]): FilmShelf[] {
  return shelves.filter((s) => s.kind !== 'genre' && s.cards.length > 0)
}

/** A library's page: one row per genre, the genre with most films first. */
export interface GenreRow {
  /** Plex's word; empty for the films Plex gives no genre, drawn last. */
  genre: string
  cards: FilmCard[]
}

/** A film sits in every one of its genres' rows, in the library's own order. */
export function genreRows(cards: readonly FilmCard[]): GenreRow[] {
  const rows = new Map<string, FilmCard[]>()
  for (const card of cards) {
    const genres = card.kind === 'episode' || card.genres.length === 0 ? [''] : card.genres
    for (const genre of genres) rows.set(genre, [...(rows.get(genre) ?? []), card])
  }
  return [...rows]
    .map(([genre, cards]) => ({ genre, cards }))
    .sort((a, b) => {
      if ((a.genre === '') !== (b.genre === '')) return a.genre === '' ? 1 : -1
      return b.cards.length - a.cards.length || a.genre.localeCompare(b.genre)
    })
}

/** One genre's row whole: what a genre's heading opens. */
export function withGenre(cards: readonly FilmCard[], genre: string): FilmCard[] {
  return genreRows(cards).find((r) => r.genre === genre)?.cards ?? []
}
