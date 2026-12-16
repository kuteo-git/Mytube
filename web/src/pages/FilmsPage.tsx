import { ChevronRight } from 'lucide-react'
import { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useParams } from 'react-router-dom'

import { heroCard } from '@/features/films/application/browse'
import { useFilmHome, useFilmsOffered, usePlexStatus } from '@/features/films/application/queries'
import { isFilmId, type FilmShelf } from '@/features/films/domain/film'
import { FilmModal } from '@/features/films/ui/FilmModal'
import { FilmHero, FilmHeroSkeleton } from '@/features/films/ui/FilmHero'
import { FilmPoster, FilmPosterSkeleton, FilmsMessage } from '@/features/films/ui/parts'
import { shelfPath, shelfTitle } from '@/features/films/ui/shelf'
import { navigateBack, PageLink } from '@/shared/ui/PageLink'
import { ScrollRow } from '@/shared/ui/ScrollRow'

/**
 * The household's Plex library: one film large, then every shelf, each heading
 * opening its whole list; `/films/:filmId` opens a film over it.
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

  if (plex.isPending) return null
  if (!offered) return <FilmsMessage title={t('films.noLibrary')} detail={t('films.noLibraryDetail')} />
  if (home.isError) return <FilmsMessage title={t('films.failed')} />
  if (home.isPending) return <FilmsSkeleton />

  const shelves = home.data.filter((s) => s.cards.length > 0)
  const hero = heroCard(shelves)
  if (shelves.length === 0 || hero === null) {
    return <FilmsMessage title={t('films.empty')} detail={t('films.emptyDetail')} />
  }
  return (
    <div className="flex flex-col gap-8 px-4 pt-4 pb-16 min-[700px]:px-6">
      <FilmHero card={hero} />
      {shelves.map((shelf) => (
        <Shelf key={shelf.key} shelf={shelf} />
      ))}
    </div>
  )
}

/** Room for a poster to grow under the pointer without the scroller clipping it. */
const ROW = 'flex gap-3 overflow-x-auto overscroll-x-contain no-scrollbar -mx-3 px-3 -mt-3 pt-3 pb-2'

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
      <ScrollRow className={ROW}>
        {shelf.cards.map((card) => (
          <FilmPoster key={card.id} card={card} className="w-[150px] shrink-0 min-[1200px]:w-[170px]" />
        ))}
      </ScrollRow>
    </section>
  )
}

function FilmsSkeleton() {
  return (
    <div className="flex flex-col gap-8 px-4 pt-4 pb-16 min-[700px]:px-6" aria-busy="true">
      <FilmHeroSkeleton />
      {[0, 1].map((row) => (
        <div key={row} className="flex flex-col gap-3">
          <div className="h-6 w-40 animate-pulse rounded bg-surface" />
          <div className="flex gap-3 overflow-hidden">
            {Array.from({ length: 9 }, (_, i) => (
              <FilmPosterSkeleton key={i} className="w-[150px] shrink-0 min-[1200px]:w-[170px]" />
            ))}
          </div>
        </div>
      ))}
    </div>
  )
}
