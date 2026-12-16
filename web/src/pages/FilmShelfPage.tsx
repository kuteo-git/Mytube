import { ArrowLeft, Search } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useParams } from 'react-router-dom'

import { filmsMatching } from '@/features/films/application/browse'
import { useFilmShelf, useFilmsOffered, usePlexStatus } from '@/features/films/application/queries'
import type { FilmShelf } from '@/features/films/domain/film'
import { FilmPoster, FilmPosterSkeleton, FilmsMessage } from '@/features/films/ui/parts'
import { shelfTitle } from '@/features/films/ui/shelf'
import { navigateBack } from '@/shared/ui/PageLink'

const GRID = 'grid grid-cols-[repeat(auto-fill,minmax(140px,1fr))] gap-x-3 gap-y-6 min-[1200px]:grid-cols-[repeat(auto-fill,minmax(170px,1fr))]'

/** One shelf whole, as a grid with a filter: what a shelf's heading on the Films page opens. */
export function FilmShelfPage() {
  const { t } = useTranslation()
  const { shelfKey = '' } = useParams()
  const plex = usePlexStatus()
  const offered = useFilmsOffered()
  const shelf = useFilmShelf(shelfKey)

  if (plex.isPending) return null
  if (!offered) return <FilmsMessage title={t('films.noLibrary')} detail={t('films.noLibraryDetail')} />
  if (shelf.isError || shelf.data === null) return <FilmsMessage title={t('films.failed')} />
  if (shelf.isPending) {
    return (
      <div className="flex flex-col gap-4 px-4 pt-4 pb-16 min-[700px]:px-6" aria-busy="true">
        <div className="h-10 w-56 animate-pulse rounded bg-surface" />
        <div className={GRID}>
          {Array.from({ length: 12 }, (_, i) => (
            <FilmPosterSkeleton key={i} />
          ))}
        </div>
      </div>
    )
  }
  return <ShelfGrid shelf={shelf.data} />
}

function ShelfGrid({ shelf }: { shelf: FilmShelf }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [query, setQuery] = useState('')
  const shown = filmsMatching(shelf.cards, query)

  return (
    <div className="flex flex-col gap-4 px-4 pt-4 pb-16 min-[700px]:px-6">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
        <div className="-ml-2 flex min-w-0 flex-1 items-center gap-1">
          {/* Back to where the shelf was opened from, or to Films when the
              link was opened cold. */}
          <button
            type="button"
            aria-label={t('common.back')}
            onClick={() => navigateBack(navigate, '/films')}
            className="grid h-10 w-10 shrink-0 place-items-center rounded-full
                       transition-colors duration-150 ease-out hover:bg-surface-hover"
          >
            <ArrowLeft size={22} />
          </button>
          <h1 className="clamp-1 text-2xl font-bold">{shelfTitle(shelf, t)}</h1>
        </div>
        {shelf.cards.length > 0 && (
          <label className="flex h-10 w-full items-center gap-2 rounded-full bg-surface-input px-4 ring-1 ring-line
                            focus-within:ring-2 focus-within:ring-ring min-[700px]:w-72">
            <Search size={18} className="shrink-0 text-text-2" aria-hidden="true" />
            <input
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={t('films.searchHint')}
              aria-label={t('films.searchHint')}
              className="min-w-0 flex-1 bg-transparent text-sm outline-none"
            />
          </label>
        )}
      </div>
      {shelf.cards.length === 0 ? (
        <FilmsMessage title={t('films.empty')} detail={t('films.emptyDetail')} />
      ) : shown.length === 0 ? (
        <FilmsMessage title={t('films.noMatch')} />
      ) : (
        <div className={GRID}>
          {shown.map((card) => (
            <FilmPoster key={card.id} card={card} />
          ))}
        </div>
      )}
    </div>
  )
}
