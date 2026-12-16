import { ChevronRight } from 'lucide-react'
import { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useParams } from 'react-router-dom'

import { heroCard, tabShelves } from '@/features/films/application/browse'
import { useFilmHome, useFilmsOffered, usePlexStatus } from '@/features/films/application/queries'
import { isFilmId, type FilmShelf } from '@/features/films/domain/film'
import { FilmModal } from '@/features/films/ui/FilmModal'
import { FilmHero, FilmHeroSkeleton } from '@/features/films/ui/FilmHero'
import { FilmPosterSkeleton, FilmRow, FilmsMessage, ROW_POSTER } from '@/features/films/ui/parts'
import { shelfPath, shelfTitle } from '@/features/films/ui/shelf'
import { usePlayer } from '@/features/watch/application/player-context'
import { navigateBack, PageLink } from '@/shared/ui/PageLink'

/**
 * The household's Plex library, as the phone app's tab: Continue watching and
 * each library, each heading opening it (a library by genre). On a computer one
 * film large above them. `/films/:filmId` opens a film over it.
 */
export function FilmsPage() {
  const { filmId = '' } = useParams()
  const navigate = useNavigate()
  const close = useCallback(() => navigateBack(navigate, '/films'), [navigate])
  return (
    <>
      <FilmsBrowse />
      {isFilmId(filmId) && <FilmModal key={filmId} id={filmId} onClose={close} />}
    </>
  )
}

function FilmsBrowse() {
  const { t } = useTranslation()
  const plex = usePlexStatus()
  const offered = useFilmsOffered()
  const home = useFilmHome()
  const { isMobile } = usePlayer()

  if (plex.isPending) return null
  if (!offered) return <FilmsMessage title={t('films.noLibrary')} detail={t('films.noLibraryDetail')} />
  if (home.isError) return <FilmsMessage title={t('films.failed')} />
  if (home.isPending) return <FilmsSkeleton />

  const shelves = tabShelves(home.data)
  const hero = heroCard(shelves)
  if (shelves.length === 0 || hero === null) {
    return <FilmsMessage title={t('films.empty')} detail={t('films.emptyDetail')} />
  }
  return (
    <div className="flex flex-col gap-8 px-4 pt-4 pb-16 min-[700px]:px-6">
      {!isMobile && <FilmHero card={hero} />}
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
  const { isMobile } = usePlayer()
  return (
    <div className="flex flex-col gap-8 px-4 pt-4 pb-16 min-[700px]:px-6" aria-busy="true">
      {!isMobile && <FilmHeroSkeleton />}
      {[0, 1].map((row) => (
        <div key={row} className="flex flex-col gap-3">
          <div className="h-6 w-40 animate-pulse rounded bg-surface" />
          <div className="flex gap-3 overflow-hidden">
            {Array.from({ length: 9 }, (_, i) => (
              <FilmPosterSkeleton key={i} className={ROW_POSTER} />
            ))}
          </div>
        </div>
      ))}
    </div>
  )
}
