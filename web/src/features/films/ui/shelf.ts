import type { TFunction } from 'i18next'

import type { FilmShelf } from '@/features/films/domain/film'

/** Plex names its libraries and genres; only Continue watching is ours to translate. */
export function shelfTitle(shelf: FilmShelf, t: TFunction): string {
  return shelf.kind === 'continue' ? t('films.continue') : shelf.title
}

export function shelfPath(shelf: FilmShelf): string {
  return `/films/shelf/${encodeURIComponent(shelf.key)}`
}
