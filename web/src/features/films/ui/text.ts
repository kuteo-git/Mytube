import type { TFunction } from 'i18next'

import type { FilmCard } from '@/features/films/domain/film'

/** "1h 52m": a film's length, rounded to the minute. */
export function filmLength(seconds: number, t: TFunction): string {
  const minutes = Math.round(seconds / 60)
  return minutes >= 60
    ? t('films.lengthHours', { h: Math.floor(minutes / 60), m: minutes % 60 })
    : t('films.lengthMinutes', { m: minutes })
}

/** The grey line under a card's title: a movie's year, a show's seasons, an episode's place. */
export function cardLine(card: FilmCard, t: TFunction): string {
  switch (card.kind) {
    case 'movie':
      return card.year > 0 ? String(card.year) : ''
    case 'show':
      return card.seasonCount === 1 ? t('films.oneSeason') : card.seasonCount > 1 ? t('films.seasons', { count: card.seasonCount }) : ''
    case 'episode':
      return t('films.episodeCode', { season: card.season, number: card.number })
  }
}
