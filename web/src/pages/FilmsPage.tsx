import { ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { tabShelves } from '@/features/films/application/browse'
import { useFilmHome, useFilmsOffered, usePlexStatus } from '@/features/films/application/queries'
import type { FilmShelf } from '@/features/films/domain/film'
import { FilmOverlay } from '@/features/films/ui/FilmModal'
import { FilmPosterSkeleton, FilmRow, FilmsMessage, ROW_POSTER } from '@/features/films/ui/parts'
import { shelfPath, shelfTitle } from '@/features/films/ui/shelf'
import { PageLink } from '@/shared/ui/PageLink'

/**
 * The household's Plex library, as the phone app's tab: Continue watching and
 * each library, each heading opening it (a library by genre). `/films/:filmId`
 * opens a film over it.
 */
export function FilmsPage() {
  return (
    <>
      <FilmsBrowse />
      <FilmOverlay closeTo="/films" />
    </>
  )
}

function FilmsBrowse() {
  const { t } = useTranslation()
  const plex = usePlexStatus()
  const offered = useFilmsOffered()
  const home = useFilmHome()

  if (plex.isPending) return null
  if (!offered) return <FilmsMessage title={t('films.noLibrary')} detail={t('films.noLibraryDetail')} />
  if (home.isError) return <FilmsMessage title={t('films.failed')} />
  if (home.isPending) return <FilmsSkeleton />

  const shelves = tabShelves(home.data)
  if (!shelves.some((shelf) => shelf.cards.length > 0)) {
    return <FilmsMessage title={t('films.empty')} detail={t('films.emptyDetail')} />
  }
  return (
    <div className="flex flex-col gap-8 px-4 pt-4 pb-16 min-[700px]:px-6">
      {shelves.map((shelf) => (
        <Shelf key={shelf.key} shelf={shelf} />
      ))}
    </div>
  )
}

function Shelf({ shelf }: { shelf: FilmShelf }) {
  const { t } = useTranslation()
  return (
    <section className="flex flex-col gap-3">
      <h2>
        <PageLink
          to={shelfPath(shelf)}
          className="inline-flex items-center gap-1 rounded-md text-xl font-bold hover:text-text-2
                     focus-visible:outline-2 focus-visible:outline-white"
        >
          {shelfTitle(shelf, t)}
          <ChevronRight size={22} aria-hidden="true" />
        </PageLink>
      </h2>
      <FilmRow cards={shelf.cards} />
    </section>
  )
}

function FilmsSkeleton() {
  return (
    <div className="flex flex-col gap-8 px-4 pt-4 pb-16 min-[700px]:px-6" aria-busy="true">
      {[0, 1].map((row) => (
        <div key={row} className="flex flex-col gap-3">
          <div className="h-6 w-40 animate-pulse rounded bg-surface" />
          <div className="flex gap-4 overflow-hidden">
            {Array.from({ length: 9 }, (_, i) => (
              <FilmPosterSkeleton key={i} className={ROW_POSTER} />
            ))}
          </div>
        </div>
      ))}
    </div>
  )
}
