import clsx from 'clsx'
import { Check, ListPlus, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { useVideo } from '@/features/catalog/application/queries'
import { SaveToPlaylistDialog } from '@/features/catalog/ui/SaveToPlaylistDialog'
import { useDeleteFilm, useSetFilmWatched } from '@/features/films/application/queries'
import type { FilmId, FilmPage } from '@/features/films/domain/film'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { useToast } from '@/shared/ui/toast'

const ROUND =
  'grid h-11 w-11 shrink-0 place-items-center rounded-full border border-white/40 bg-black/30 text-white ' +
  'transition-colors duration-150 ease-out hover:border-white hover:bg-white/10 ' +
  'focus-visible:outline-2 focus-visible:outline-white disabled:opacity-50'

/**
 * What can be done to a film besides playing it: mark it watched or not (a
 * movie, a show, an episode), save it to a playlist and delete it with its file
 * (a movie or an episode; a show is its episodes).
 */
export function FilmActions({ page, onDeleted }: { page: FilmPage; onDeleted: () => void }) {
  const { t } = useTranslation()
  const toast = useToast()
  const setWatched = useSetFilmWatched()
  const remove = useDeleteFilm()
  const [saving, setSaving] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const playable = page.kind !== 'show'
  const watchedLabel = page.watched ? t('films.markUnwatched') : t('films.markWatched')

  return (
    <>
      <button
        type="button"
        className={ROUND}
        aria-label={watchedLabel}
        title={watchedLabel}
        aria-pressed={page.watched}
        disabled={setWatched.isPending}
        onClick={() => setWatched.mutate({ id: page.id, watched: !page.watched })}
      >
        {page.watched ? <Check size={22} /> : <Plus size={22} />}
      </button>
      {playable && (
        <button
          type="button"
          className={ROUND}
          aria-label={t('common.save')}
          title={t('common.save')}
          onClick={() => setSaving(true)}
        >
          <ListPlus size={22} />
        </button>
      )}
      {playable && (
        <button
          type="button"
          className={clsx(ROUND, 'hover:border-red-400 hover:text-red-300')}
          aria-label={t('common.delete')}
          title={t('common.delete')}
          disabled={remove.isPending}
          onClick={() => setConfirming(true)}
        >
          <Trash2 size={20} />
        </button>
      )}
      {saving && <FilmSaveDialog id={page.id} onClose={() => setSaving(false)} />}
      {confirming && (
        <ConfirmDialog
          title={t('films.deleteTitle', { title: page.title })}
          detail={t('films.deleteDetail')}
          confirmLabel={t('common.delete')}
          onClose={() => setConfirming(false)}
          onConfirm={() => {
            setConfirming(false)
            remove.mutate(page.id, {
              onSuccess: () => {
                toast(t('films.deleted', { title: page.title }))
                onDeleted()
              },
              onError: () => toast(t('films.deleteFailed')),
            })
          }}
        />
      )}
    </>
  )
}

/** The playlists dialog, once the film's catalogue row says whether it is already saved. */
function FilmSaveDialog({ id, onClose }: { id: FilmId; onClose: () => void }) {
  const { data: video } = useVideo(id)
  if (!video) return null
  return <SaveToPlaylistDialog videoId={id} saved={video.pinned} onClose={onClose} />
}
