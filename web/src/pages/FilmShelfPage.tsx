import { ArrowLeft, ChevronRight, Search } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'

import { filmsMatching, genreRows, withGenre } from '@/features/films/application/browse'
import { useFilmShelf, useFilmsOffered, usePlexStatus } from '@/features/films/application/queries'
import type { FilmCard, FilmShelf } from '@/features/films/domain/film'
import { FilmOverlay } from '@/features/films/ui/FilmModal'
import { FilmPoster, FilmPosterSkeleton, FilmRow, FilmsMessage, FilmsUnder } from '@/features/films/ui/parts'
import { shelfPath, shelfTitle } from '@/features/films/ui/shelf'
import { navigateBack, PageLink } from '@/shared/ui/PageLink'

const GRID = 'grid grid-cols-[repeat(auto-fill,minmax(140px,1fr))] gap-x-4 gap-y-10 min-[1200px]:grid-cols-[repeat(auto-fill,minmax(170px,1fr))]'

/**
 * What a shelf's heading on the Films page opens. A library (Movies, TV shows)
 * is a row per genre, each heading opening that genre whole (`?genre=`);
 * anything else, and a genre, is one grid with a filter.
 */
export function FilmShelfPage() {
  const { shelfKey = '' } = useParams()
  const [params] = useSearchParams()
  const genre = params.get('genre')
  // A film opens over this page (`/films/shelf/:key/:filmId`), the page
  // left where it was under the blur.
  const here = `/films/shelf/${encodeURIComponent(shelfKey)}${genre !== null ? `?genre=${encodeURIComponent(genre)}` : ''}`
  return (
    <FilmsUnder.Provider value={`/films/shelf/${encodeURIComponent(shelfKey)}`}>
      <ShelfBody />
      <FilmOverlay closeTo={here} />
    </FilmsUnder.Provider>
  )
}

function ShelfBody() {
  const { t } = useTranslation()
  const { shelfKey = '' } = useParams()
  const [params] = useSearchParams()
  const genre = params.get('genre')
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
  const shelfData = shelf.data
  if (genre !== null) return <ShelfGrid title={genre || t('films.otherGenre')} cards={withGenre(shelfData.cards, genre)} />
  const library = shelfData.kind === 'movies' || shelfData.kind === 'shows'
  return library ? <LibraryByGenre shelf={shelfData} /> : <ShelfGrid title={shelfTitle(shelfData, t)} cards={shelfData.cards} />
}

/** A library as a row per genre; typing in the filter turns it into the grid of what matches. */
function LibraryByGenre({ shelf }: { shelf: FilmShelf }) {
  const { t } = useTranslation()
  const [query, setQuery] = useState('')
  return (
    <div className="flex flex-col gap-8 px-4 pt-4 pb-16 min-[700px]:px-6">
      <ShelfHeader title={shelfTitle(shelf, t)} query={query} onQuery={setQuery} filter={shelf.cards.length > 0} />
      {shelf.cards.length === 0 || query.trim() !== '' ? (
        <Matches cards={shelf.cards} query={query} />
      ) : (
        genreRows(shelf.cards).map((row) => (
          <section key={row.genre} className="flex flex-col gap-3">
            <h2>
              <PageLink
                to={`${shelfPath(shelf)}?genre=${encodeURIComponent(row.genre)}`}
                className="inline-flex items-center gap-1 rounded-md text-xl font-bold hover:text-text-2
                           focus-visible:outline-2 focus-visible:outline-white"
              >
                {row.genre || t('films.otherGenre')}
                <ChevronRight size={22} aria-hidden="true" />
              </PageLink>
            </h2>
            <FilmRow cards={row.cards} />
          </section>
        ))
      )}
    </div>
  )
}

function ShelfGrid({ title, cards }: { title: string; cards: FilmCard[] }) {
  const [query, setQuery] = useState('')
  return (
    <div className="flex flex-col gap-4 px-4 pt-4 pb-16 min-[700px]:px-6">
      <ShelfHeader title={title} query={query} onQuery={setQuery} filter={cards.length > 0} />
      <Matches cards={cards} query={query} />
    </div>
  )
}

function Matches({ cards, query }: { cards: FilmCard[]; query: string }) {
  const { t } = useTranslation()
  const shown = filmsMatching(cards, query)
  if (cards.length === 0) return <FilmsMessage title={t('films.empty')} detail={t('films.emptyDetail')} />
  if (shown.length === 0) return <FilmsMessage title={t('films.noMatch')} />
  return (
    <div className={GRID}>
      {shown.map((card) => (
        <FilmPoster key={card.id} card={card} />
      ))}
    </div>
  )
}

function ShelfHeader({
  title,
  query,
  onQuery,
  filter,
}: {
  title: string
  query: string
  onQuery: (query: string) => void
  filter: boolean
}) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  return (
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
        <h1 className="clamp-1 text-2xl font-bold">{title}</h1>
      </div>
      {filter && (
        <label className="flex h-10 w-full items-center gap-2 rounded-full bg-surface-input px-4 field min-[700px]:w-72">
          <Search size={18} className="shrink-0 text-text-2" aria-hidden="true" />
          <input
            type="search"
            value={query}
            onChange={(e) => onQuery(e.target.value)}
            placeholder={t('films.searchHint')}
            aria-label={t('films.searchHint')}
            className="min-w-0 flex-1 bg-transparent text-sm outline-none"
          />
        </label>
      )}
    </div>
  )
}
