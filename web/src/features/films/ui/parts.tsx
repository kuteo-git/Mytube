import clsx from 'clsx'
import { useTranslation } from 'react-i18next'

import { cardPageId, shownProgress } from '@/features/films/application/browse'
import type { FilmCard } from '@/features/films/domain/film'
import { cardLine } from '@/features/films/ui/text'
import { mediaURL } from '@/shared/lib/media'
import { PageLink } from '@/shared/ui/PageLink'
import { ScrollRow } from '@/shared/ui/ScrollRow'

/**
 * A poster that grows a little under the pointer or keyboard focus, with its
 * title and one grey line under it, and a red line along its foot while it is
 * under way.
 */
export function FilmPoster({ card, className }: { card: FilmCard; className?: string }) {
  const { t } = useTranslation()
  const progress = shownProgress(card)
  const line = cardLine(card, t)
  return (
    <PageLink to={`/films/${cardPageId(card)}`} className={clsx('group/poster block rounded-lg outline-none', className)}>
      <div
        data-row-art
        className="relative overflow-hidden rounded-lg bg-surface-hover transition-transform duration-200 ease-out
                   group-hover/poster:scale-[1.04] group-focus-visible/poster:scale-[1.04]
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

/** Room for a poster to grow under the pointer without the scroller clipping it. */
const ROW = 'flex gap-3 overflow-x-auto overscroll-x-contain no-scrollbar -mx-3 px-3 -mt-3 pt-3 pb-2'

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
