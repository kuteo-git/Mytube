import { Info } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { cardPageId, shownProgress } from '@/features/films/application/browse'
import { useFilmPage } from '@/features/films/application/queries'
import type { FilmCard, FilmPage } from '@/features/films/domain/film'
import { filmLength } from '@/features/films/ui/text'
import { mediaURL } from '@/shared/lib/media'
import { PageLink } from '@/shared/ui/PageLink'

/**
 * The film the page opens on, large: its backdrop, title, a line of facts and
 * the start of its summary. Over the picture from 700px; under it on a phone,
 * where the picture is too short to hold the words.
 */
export function FilmHero({ card }: { card: FilmCard }) {
  const { t } = useTranslation()
  const pageId = cardPageId(card)
  const page = useFilmPage(pageId)

  if (page.isPending) return <FilmHeroSkeleton />
  if (page.isError) return null

  const film = page.data
  const progress = shownProgress(card)
  return (
    <section className="relative -mx-4 min-[700px]:mx-0">
      <div className="relative aspect-video overflow-hidden bg-surface min-[700px]:aspect-[21/9] min-[700px]:rounded-xl">
        <img
          src={mediaURL(film.backdropPath || film.posterPath)}
          alt=""
          className="h-full w-full object-cover"
        />
        <div className="absolute inset-0 hidden bg-gradient-to-r from-black/85 via-black/45 to-transparent min-[700px]:block" />
        <div className="absolute inset-x-0 bottom-0 h-1/3 bg-gradient-to-t from-bg to-transparent" />
      </div>
      <div
        className="flex flex-col gap-3 px-4 pt-3 min-[700px]:absolute min-[700px]:inset-y-0 min-[700px]:left-0
                   min-[700px]:max-w-[46%] min-[700px]:justify-center min-[700px]:px-10 min-[700px]:pt-0"
      >
        <h1 className="text-2xl font-bold leading-tight min-[700px]:text-4xl min-[1200px]:text-5xl">{film.title}</h1>
        <Facts film={film} />
        {film.summary && (
          <p className="clamp-3 text-sm text-text-2 min-[700px]:text-base min-[700px]:text-white/85">{film.summary}</p>
        )}
        {progress > 0 && (
          <div className="h-1 w-48 overflow-hidden rounded-full bg-white/25">
            <div className="h-full bg-brand" style={{ width: `${progress * 100}%` }} />
          </div>
        )}
        <div className="flex gap-3 pt-1">
          <PageLink
            to={`/films/${pageId}`}
            className="inline-flex h-11 items-center gap-2 rounded-full bg-white/20 px-5 font-medium text-white
                       backdrop-blur transition-colors duration-150 ease-out hover:bg-white/30
                       focus-visible:outline-2 focus-visible:outline-white"
          >
            <Info size={20} aria-hidden="true" />
            {t('films.moreInfo')}
          </PageLink>
        </div>
      </div>
    </section>
  )
}

function Facts({ film }: { film: FilmPage }) {
  const { t } = useTranslation()
  const imdb = film.ratings.find((r) => r.source === 'imdb')
  const parts = [
    film.year > 0 ? String(film.year) : '',
    film.kind === 'show'
      ? film.seasons.length === 1
        ? t('films.oneSeason')
        : film.seasons.length > 1
          ? t('films.seasons', { count: film.seasons.length })
          : ''
      : film.durationSeconds > 0
        ? filmLength(film.durationSeconds, t)
        : '',
    film.contentRating,
    imdb ? `IMDb ${imdb.value.toFixed(1)}` : '',
    film.genres.slice(0, 2).join(', '),
  ].filter(Boolean)
  if (parts.length === 0) return null
  return <p className="text-sm text-text-2 min-[700px]:text-white/80">{parts.join(' · ')}</p>
}

export function FilmHeroSkeleton() {
  return (
    <div className="-mx-4 animate-pulse min-[700px]:mx-0">
      <div className="aspect-video bg-surface min-[700px]:aspect-[21/9] min-[700px]:rounded-xl" />
    </div>
  )
}
