import { ArrowLeft } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useParams } from 'react-router-dom'

import { useFilmShelf, useFilmsOffered, usePlexStatus } from '@/features/films/application/queries'
import { FilmPoster, FilmsMessage } from '@/features/films/ui/parts'
import { shelfTitle } from '@/features/films/ui/shelf'
import { navigateBack } from '@/shared/ui/PageLink'

/** One shelf whole, as a grid: what a shelf's heading on the Films page opens. */
export function FilmShelfPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const { shelfKey = '' } = useParams()
  const plex = usePlexStatus()
  const offered = useFilmsOffered()
  const shelf = useFilmShelf(shelfKey)

  if (plex.isPending) return null
  if (!offered) return <FilmsMessage title={t('films.noLibrary')} detail={t('films.noLibraryDetail')} />
  if (shelf.isError || shelf.data === null) return <FilmsMessage title={t('films.failed')} />
  if (shelf.isPending) return <div className="px-4 py-6 min-[700px]:px-6" aria-busy="true" />

  return (
    <div className="flex flex-col gap-4 px-4 pt-4 pb-16 min-[700px]:px-6">
      <div className="-ml-2 flex items-center gap-1">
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
        <h1 className="text-2xl font-bold">{shelfTitle(shelf.data, t)}</h1>
      </div>
      {shelf.data.cards.length === 0 ? (
        <FilmsMessage title={t('films.empty')} detail={t('films.emptyDetail')} />
      ) : (
        <div className="grid grid-cols-[repeat(auto-fill,minmax(150px,1fr))] gap-x-3 gap-y-5">
          {shelf.data.cards.map((card) => (
            <FilmPoster key={card.id} card={card} />
          ))}
        </div>
      )}
    </div>
  )
}
