import clsx from 'clsx'
import { createContext, useContext } from 'react'
import { useTranslation } from 'react-i18next'
import { useLocation } from 'react-router-dom'

import { cardPageId, shownProgress } from '@/features/films/application/browse'
import type { FilmCard } from '@/features/films/domain/film'
import { cardLine } from '@/features/films/ui/text'
import { videoItemBleed, videoItemHover } from '@/features/catalog/ui/video-item-hover'
import { mediaURL } from '@/shared/lib/media'
import { PageLink } from '@/shared/ui/PageLink'
import { ScrollRow } from '@/shared/ui/ScrollRow'

/**
 * The page a poster's film opens over: Films, or the shelf's page it sits
 * on (its route then `/films/shelf/:key/:filmId`), the query it was read with
 * kept, so the blur is over the page left.
 */
export const FilmsUnder = createContext('/films')

/**
 * A poster with its title and one grey line under it, and a red line along
 * its foot while it is under way. Under the pointer it answers as every video
 * item does, a grey ground around it (`videoItemHover`), never grown.
 */
export function FilmPoster({ card, className }: { card: FilmCard; className?: string }) {
  const { t } = useTranslation()
  const under = useContext(FilmsUnder)
  const { search } = useLocation()
  const progress = shownProgress(card)
  const line = cardLine(card, t)
  return (
    <div className={className}>
      <PageLink
        to={`${under}/${cardPageId(card)}${under === '/films' ? '' : search}`}
        className={clsx('group/poster block outline-none', videoItemHover, videoItemBleed)}
      >
        <div
          data-row-art
          className="relative overflow-hidden rounded-lg bg-surface-hover
                     group-focus-visible/poster:ring-2 group-focus-visible/poster:ring-white"
        >
          <img src={mediaURL(card.posterPath)} alt="" loading="lazy" className="aspect-[2/3] w-full object-cover" />
          {progress > 0 && (
            <div className="absolute inset-x-0 bottom-0 h-1 bg-white/30">
              <div className="h-full bg-brand" style={{ width: `${progress * 100}%` }} />
            </div>
          )}
        </div>
        <span className="clamp-1 mt-2 block text-sm">{card.title}</span>
        {line && <span className="clamp-1 block text-xs text-text-2">{line}</span>}
      </PageLink>
    </div>
  )
}

export function FilmPosterSkeleton({ className }: { className?: string }) {
  return (
    <div className={clsx('animate-pulse', className)}>
      <div className="aspect-[2/3] w-full rounded-lg bg-surface" />
      <div className="mt-2 h-3.5 w-4/5 rounded bg-surface" />
      <div className="mt-1.5 h-3 w-1/3 rounded bg-surface" />
    </div>
  )
}

export function FilmsMessage({ title, detail }: { title: string; detail?: string }) {
  return (
    <div className="flex flex-col items-center gap-2 px-4 py-24 text-center">
      <p className="text-lg font-medium">{title}</p>
      {detail && <p className="text-text-2">{detail}</p>}
    </div>
  )
}

/** A poster's width in a sideways row. */
export const ROW_POSTER = 'w-[150px] shrink-0 min-[1200px]:w-[170px]'

/**
 * Out to the page's edges, its margin (`px-4`, `px-6` from 700px) inside the
 * scroll: held inside the margin, a poster was cut short of the screen's edge.
 */
const ROW =
  'flex gap-4 overflow-x-auto overscroll-x-contain no-scrollbar -mx-4 px-4 -mt-3 pt-3 pb-2 min-[700px]:-mx-6 min-[700px]:px-6'

/** Posters in a sideways row, with arrows for a mouse: a shelf, or the films a search found. */
export function FilmRow({ cards }: { cards: FilmCard[] }) {
  return (
    <ScrollRow className={ROW}>
      {cards.map((card) => (
        <FilmPoster key={card.id} card={card} className={ROW_POSTER} />
      ))}
    </ScrollRow>
  )
}
