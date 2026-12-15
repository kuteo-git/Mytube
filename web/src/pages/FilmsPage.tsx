import { useTranslation } from 'react-i18next'

import { useFilmHome, useFilmsOffered, usePlexStatus } from '@/features/films/application/queries'
import { shelvesFor, type FilmsSection } from '@/features/films/application/films-section'
import type { FilmCard, FilmShelf } from '@/features/films/domain/film'
import { mediaURL } from '@/shared/lib/media'
import { PageLink } from '@/shared/ui/PageLink'

/** The household's Plex library: Films (every shelf), Movies or TV shows. */
export function FilmsPage({ section }: { section: FilmsSection }) {
  const { t } = useTranslation()
  const plex = usePlexStatus()
  const offered = useFilmsOffered()
  const home = useFilmHome()

  if (plex.isPending) return null
  if (!offered) {
    return (
      <Message title={t('films.noLibrary')} detail={t('films.noLibraryDetail')} />
    )
  }
  if (home.isError) return <Message title={t('films.failed')} />
  if (home.isPending) return <div className="px-4 py-6 min-[700px]:px-6" aria-busy="true" />

  const shelves = shelvesFor(section, home.data).filter((s) => s.cards.length > 0)
  if (shelves.length === 0) {
    return <Message title={t('films.empty')} detail={t('films.emptyDetail')} />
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
      <h2 className="text-xl font-bold">{shelf.kind === 'continue' ? t('films.continue') : shelf.title}</h2>
      <div className="flex gap-3 overflow-x-auto pb-2 no-scrollbar">
        {shelf.cards.map((card) => (
          <Poster key={card.id} card={card} />
        ))}
      </div>
    </section>
  )
}

function Poster({ card }: { card: FilmCard }) {
  return (
    <PageLink to={`/films/${card.id}`} className="w-[150px] shrink-0">
      <img
        src={mediaURL(card.posterPath)}
        alt=""
        loading="lazy"
        className="aspect-[2/3] w-full rounded-lg bg-surface-hover object-cover"
      />
      <span className="clamp-1 mt-1.5 block text-sm">{card.title}</span>
    </PageLink>
  )
}

function Message({ title, detail }: { title: string; detail?: string }) {
  return (
    <div className="flex flex-col items-center gap-2 px-4 py-24 text-center">
      <p className="text-lg font-medium">{title}</p>
      {detail && <p className="text-text-2">{detail}</p>}
    </div>
  )
}
