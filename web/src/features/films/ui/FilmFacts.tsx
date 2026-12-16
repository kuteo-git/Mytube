import clsx from 'clsx'
import { useTranslation } from 'react-i18next'

import type { FilmPage } from '@/features/films/domain/film'
import { filmLength } from '@/features/films/ui/text'

/** One line of facts: year · length or seasons · rating · IMDb · two genres. */
export function FilmFacts({ film, className }: { film: FilmPage; className?: string }) {
  const { t } = useTranslation()
  const imdb = film.ratings.find((r) => r.source === 'imdb')
  const seasons = film.seasons.length
  const parts = [
    film.year > 0 ? String(film.year) : '',
    film.kind === 'show'
      ? seasons === 1
        ? t('films.oneSeason')
        : seasons > 1
          ? t('films.seasons', { count: seasons })
          : ''
      : film.durationSeconds > 0
        ? filmLength(film.durationSeconds, t)
        : '',
    film.contentRating,
    imdb ? `IMDb ${imdb.value.toFixed(1)}` : '',
    film.genres.slice(0, 2).join(', '),
  ].filter(Boolean)
  if (parts.length === 0) return null
  return <p className={clsx('text-sm', className)}>{parts.join(' · ')}</p>
}
