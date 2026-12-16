import { ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { useFilmHome, useFilmsOffered, usePlexStatus } from '@/features/films/application/queries'
import type { FilmShelf } from '@/features/films/domain/film'
import { FilmPoster, FilmsMessage } from '@/features/films/ui/parts'
import { shelfPath, shelfTitle } from '@/features/films/ui/shelf'
import { PageLink } from '@/shared/ui/PageLink'
import { ScrollRow } from '@/shared/ui/ScrollRow'

/** The household's Plex library: every shelf, each heading opening its whole list. */
export function FilmsPage() {
  const { t } = useTranslation()
  const plex = usePlexStatus()
  const offered = useFilmsOffered()
  const home = useFilmHome()

  if (plex.isPending) return null
  if (!offered) return <FilmsMessage title={t('films.noLibrary')} detail={t('films.noLibraryDetail')} />
  if (home.isError) return <FilmsMessage title={t('films.failed')} />
  if (home.isPending) return <div className="px-4 py-6 min-[700px]:px-6" aria-busy="true" />

  const shelves = home.data.filter((s) => s.cards.length > 0)
  if (shelves.length === 0) {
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
          className="inline-flex items-center gap-1 rounded-md text-xl font-bold hover:text-text-2"
        >
          {shelfTitle(shelf, t)}
          <ChevronRight size={22} aria-hidden="true" />
        </PageLink>
      </h2>
      <ScrollRow className="flex gap-3 overflow-x-auto overscroll-x-contain pb-2 no-scrollbar">
        {shelf.cards.map((card) => (
          <FilmPoster key={card.id} card={card} className="w-[150px] shrink-0" />
        ))}
      </ScrollRow>
    </section>
  )
}
