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
