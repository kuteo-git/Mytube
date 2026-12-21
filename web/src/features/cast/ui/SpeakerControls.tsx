import clsx from 'clsx'
import { ChevronDown, ChevronUp, GripVertical, X } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { mediaURL } from '@/shared/lib/media'
import { useToast } from '@/shared/ui/toast'
import { indexAfterEdit, moveItem, type CastSession } from '../domain/cast'
import { CastError } from '../infrastructure/cast-repository'
import { useCastControls } from '../application/queries'

/*
 * What the speaker's stage and the watch page share: a command's failure said
 * aloud, the speaker named, a bar that commits when let go, and the queue.
 */

export function useCommandError() {
  const { t } = useTranslation()
  const toast = useToast()
  return (err: unknown) => {
    const code = err instanceof CastError ? err.code : 'unknown'
    toast(code === 'device_offline' ? t('cast.offline') : t('cast.commandFailed'))
  }
}

/** "Playing on …", "Paused on …", "Starting on …". */
export function useStatusLine(session: CastSession) {
  const { t } = useTranslation()
  return session.state === 'loading'
    ? t('cast.loadingOn', { device: session.device.name })
    : session.state === 'paused'
      ? t('cast.pausedOn', { device: session.device.name })
      : t('cast.playingOn', { device: session.device.name })
}

/**
 * A slider that commits when let go. Sending every step of a drag would be a
 * seek per pixel to a speaker that reloads the song for each one.
 */
export function useHeld(value: number) {
  const [held, setHeld] = useState<number | null>(null)
  return { shown: held ?? value, hold: setHeld, release: () => setHeld(null), held }
}

/**
 * A bar drawn as the R1 app draws it, a range input laid over it unseen: the
 * input takes the pointer and the keys, the bar shows where it is.
 */
export function Bar({
  label,
  value,
  max,
  disabled = false,
  onHold,
  onLetGo,
  className,
  children,
}: {
  label: string
  value: number
  max: number
  disabled?: boolean
  onHold: (value: number) => void
  onLetGo: () => void
  className: string
  children: (fraction: number) => React.ReactNode
}) {
  const fraction = max > 0 ? Math.min(Math.max(value / max, 0), 1) : 0
  return (
    <div className={clsx('relative', className)}>
      {children(fraction)}
      <input
        type="range"
        aria-label={label}
        min={0}
        max={max}
        step={1}
        value={Math.min(value, max)}
        disabled={disabled}
        onChange={(e) => onHold(Number(e.target.value))}
        onPointerUp={onLetGo}
        onKeyUp={onLetGo}
        className="absolute inset-0 size-full cursor-pointer opacity-0 disabled:cursor-default"
      />
    </div>
  )
}

export function QueueList({ session }: { session: CastSession }) {
  const { t } = useTranslation()
  const toast = useToast()
  const queryClient = useQueryClient()
  const controls = useCastControls(session.id)
  const onError = useCommandError()
  const [dragging, setDragging] = useState<number | null>(null)

  const edit = (items: CastSession['queue']) =>
    controls.replaceQueue.mutate(
      {
        version: session.version,
        videoIds: items.map((it) => it.videoId),
        currentIndex: indexAfterEdit(session, items),
      },
      {
        onError: (err) => {
          if (err instanceof CastError && err.code === 'stale_version') {
            toast(t('cast.queueChanged'))
            void queryClient.invalidateQueries({ queryKey: ['cast', 'session', session.id] })
            return
          }
          onError(err)
        },
      },
    )

  const small = 'grid size-9 place-items-center rounded-full text-text-2 hover:bg-surface-hover disabled:opacity-30'

  return (
    <section className="flex flex-col gap-1">
      <h3 className="px-1 text-sm font-medium text-text">{t('cast.queue')}</h3>
      <ol>
        {session.queue.map((item, index) => {
          const current = index === session.currentIndex
          return (
            <li
              key={`${item.videoId}-${index}`}
              draggable
              onDragStart={() => setDragging(index)}
              onDragOver={(e) => e.preventDefault()}
              onDrop={() => {
                if (dragging !== null && dragging !== index) edit(moveItem(session.queue, dragging, index))
                setDragging(null)
              }}
              className={clsx('flex items-center gap-1 rounded-xl', current && 'bg-surface')}
            >
              <span className="grid w-6 shrink-0 place-items-center text-text-2" aria-hidden>
                <GripVertical size={16} />
              </span>
              <button
                type="button"
                aria-label={t('cast.jumpTo', { title: item.title })}
                aria-current={current ? 'true' : undefined}
                onClick={() => !current && controls.jump.mutate(index, { onError })}
                className="flex min-h-12 min-w-0 flex-1 items-center gap-3 py-1 text-left"
              >
                {mediaURL(item.thumbnailUrl) ? (
                  <img
                    src={mediaURL(item.thumbnailUrl)}
                    alt=""
                    className="aspect-video w-20 shrink-0 rounded-md bg-surface object-cover"
                  />
                ) : (
                  <span className="aspect-video w-20 shrink-0 rounded-md bg-surface" />
                )}
                <span className="min-w-0">
                  <span className={clsx('block truncate text-sm', current ? 'text-text font-medium' : 'text-text')}>
                    {item.title}
                  </span>
                  <span className="block truncate text-xs text-text-2">
                    {current ? t('cast.nowPlaying') : item.channel}
                  </span>
                </span>
              </button>
              <button
                type="button"
                aria-label={t('cast.moveUp', { title: item.title })}
                className={small}
                disabled={index === 0}
                onClick={() => edit(moveItem(session.queue, index, index - 1))}
              >
                <ChevronUp size={18} />
              </button>
              <button
                type="button"
                aria-label={t('cast.moveDown', { title: item.title })}
                className={small}
                disabled={index === session.queue.length - 1}
                onClick={() => edit(moveItem(session.queue, index, index + 1))}
              >
                <ChevronDown size={18} />
              </button>
              <button
                type="button"
                aria-label={t('cast.remove', { title: item.title })}
                className={small}
                disabled={session.queue.length === 1}
                onClick={() => edit(session.queue.filter((_, i) => i !== index))}
              >
                <X size={18} />
              </button>
            </li>
          )
        })}
      </ol>
    </section>
  )
}
