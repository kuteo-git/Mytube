import clsx from 'clsx'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { mediaURL } from '@/shared/lib/media'
import { EditableQueue, QueueVideoRow } from '@/shared/ui/EditableQueue'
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

  return (
    <section className="flex flex-col gap-1">
      <h3 className="px-1 text-sm font-medium text-text">{t('cast.queue')}</h3>
      <EditableQueue
        items={session.queue}
        idOf={(it) => it.videoId}
        label={t('cast.queue')}
        onMove={(from, to) => edit(moveItem(session.queue, from, to))}
      >
        {(item, index, handle) => {
          const current = index === session.currentIndex
          return (
            <QueueVideoRow
              facts={{
                id: item.videoId,
                title: item.title,
                subtitle: current ? t('cast.nowPlaying') : item.channel,
                channelName: item.channel,
                thumbnailUrl: mediaURL(item.thumbnailUrl) ?? '',
                durationSeconds: item.durationSeconds,
                viewCount: item.viewCount,
                publishedAt: item.publishedAt,
                current,
                isNew: false,
              }}
              handle={handle}
              onOpen={current ? undefined : () => controls.jump.mutate(index, { onError })}
              onRemove={session.queue.length > 1 ? () => edit(session.queue.filter((_, i) => i !== index)) : undefined}
            />
          )
        }}
      </EditableQueue>
    </section>
  )
}
