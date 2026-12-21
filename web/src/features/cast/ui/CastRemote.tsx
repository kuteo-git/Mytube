import clsx from 'clsx'
import {
  Cast,
  ChevronDown,
  ChevronUp,
  GripVertical,
  Music,
  Pause,
  Play,
  SkipForward,
  Square,
  Volume2,
  VolumeX,
  X,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { formatDuration } from '@/shared/lib/format'
import { mediaURL } from '@/shared/lib/media'
import { useToast } from '@/shared/ui/toast'
import { BlurOverlay } from '@/shared/ui/BlurOverlay'
import { currentItem, endNeedsSaying, indexAfterEdit, moveItem, type CastSession } from '../domain/cast'
import { CastError } from '../infrastructure/cast-repository'
import { useCast } from '../application/cast-context'
import { useCastControls, useCastSession, useHandoff } from '../application/queries'

/**
 * The remote: what the speaker is playing, and everything that can be done to
 * it. Over everything while it is open, the page under it blurred — the video
 * here is paused, and the speaker is the player now.
 *
 * Closes itself when the session ends, and says why when the viewer did not
 * end it themselves (`endNeedsSaying`).
 */
export function CastRemote() {
  const { remoteSessionId, closeRemote } = useCast()
  const { data: session } = useCastSession(remoteSessionId)
  const { t } = useTranslation()
  const toast = useToast()

  useEffect(() => {
    if (!session || session.state !== 'ended') return
    if (endNeedsSaying(session.endedReason)) toast(t(`cast.ended.${session.endedReason}` as 'cast.ended.failed'))
    closeRemote()
  }, [session, closeRemote, toast, t])

  const showing = Boolean(remoteSessionId && session && session.state !== 'ended')
  // Kept while the remote fades out, which it does after the session is gone.
  const [shown, setShown] = useState(session)
  if (showing && session && session !== shown) setShown(session)

  return (
    <BlurOverlay open={showing} onClose={closeRemote} label={t('cast.openRemote')}>
      {shown && <RemotePanel session={shown} />}
    </BlurOverlay>
  )
}

export function useCommandError() {
  const { t } = useTranslation()
  const toast = useToast()
  return (err: unknown) => {
    const code = err instanceof CastError ? err.code : 'unknown'
    toast(code === 'device_offline' ? t('cast.offline') : t('cast.commandFailed'))
  }
}

export function RemotePanel({ session }: { session: CastSession }) {
  const status = useStatusLine(session)
  return (
    // Closed by a press on the blur around it, never from inside. Titled as
    // the agent's box is, the title held while what is under it scrolls.
    <div className="flex h-full min-h-0 flex-col py-4" aria-label={status}>
      <header className="flex h-10 shrink-0 items-center gap-2 px-4 pb-2">
        <Cast size={18} className="shrink-0 text-text-2" />
        <h2 className="min-w-0 flex-1 truncate text-base font-medium">{status}</h2>
      </header>
      {/* A block, not a flex column: a column that scrolls shrinks its
          children, and the card's cover shrank to nothing. */}
      <div className="no-scrollbar min-h-0 flex-1 overflow-x-hidden overflow-y-auto overscroll-contain px-4">
        <div className="flex flex-col gap-4">
          <SpeakerCard session={session} className="min-h-56 rounded-2xl" />
          <QueueList session={session} />
        </div>
      </div>
    </div>
  )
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
 * The R1 app's player card: the song's cover under a dark fade, stop at the
 * top, the title beside play, the position and next at the foot. In the
 * remote, and where the picture is on the watch page while the speaker plays.
 */
export function SpeakerCard({ session, className }: { session: CastSession; className?: string }) {
  const { t } = useTranslation()
  const controls = useCastControls(session.id)
  const onError = useCommandError()
  const item = currentItem(session)
  const cover = mediaURL(item?.thumbnailUrl)
  const playing = session.state !== 'paused'
  const handoff = useHandoff(session.id)
  const disc =
    'grid shrink-0 place-items-center rounded-full bg-black/45 text-white hover:bg-black/60 disabled:opacity-40'
  return (
    <section
      className={clsx(
        'relative isolate flex flex-col justify-between overflow-hidden bg-bg px-5 py-3 text-white',
        className,
      )}
    >
      {cover && <img src={cover} alt="" className="absolute inset-0 -z-10 size-full object-cover" />}
      <div className="absolute inset-0 -z-10 bg-gradient-to-b from-black/35 to-black/80" />
      <div className="flex h-12 items-center gap-2">
        <Music size={24} className="shrink-0" />
        <div className="flex-1" />
        {/* As the player's own row has them: the volume, and the cast button
            lit, which hands the song back to this browser. */}
        <Volume session={session} onVolume={(v) => controls.volume.mutate(v, { onError })} />
        <button
          type="button"
          aria-label={t('cast.handoff')}
          title={t('cast.handoff')}
          className="grid size-11 shrink-0 place-items-center rounded-full text-brand hover:bg-white/10"
          onClick={() => handoff.mutate(undefined, { onError })}
        >
          <Cast size={22} />
        </button>
        <button
          type="button"
          aria-label={t('cast.stop')}
          className={clsx(disc, 'size-11')}
          onClick={() => controls.stop.mutate(undefined, { onError })}
        >
          <Square size={18} fill="currentColor" />
        </button>
      </div>
      <div className="flex items-center gap-3 py-2">
        <div className="min-w-0 flex-1">
          <h3 className="line-clamp-2 text-2xl leading-tight font-medium">{item?.title}</h3>
          <p className="mt-1 truncate text-sm text-white/80">{item?.channel}</p>
        </div>
        <button
          type="button"
          aria-label={playing ? t('cast.pause') : t('cast.play')}
          className={clsx(disc, 'size-15')}
          disabled={session.state === 'loading'}
          onClick={() =>
            playing ? controls.pause.mutate(undefined, { onError }) : controls.resume.mutate(undefined, { onError })
          }
        >
          {playing ? <Pause size={28} fill="currentColor" /> : <Play size={28} fill="currentColor" />}
        </button>
      </div>
      <div className="flex items-center gap-2">
        <Seek session={session} onSeek={(sec) => controls.seek.mutate(sec, { onError })} />
        {session.currentIndex < session.queue.length - 1 && (
          <button
            type="button"
            aria-label={t('cast.next')}
            className="-mt-5 grid size-11 shrink-0 place-items-center rounded-full text-white hover:bg-white/10"
            onClick={() => controls.next.mutate(undefined, { onError })}
          >
            <SkipForward size={22} fill="currentColor" />
          </button>
        )}
      </div>
    </section>
  )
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

function Seek({ session, onSeek }: { session: CastSession; onSeek: (seconds: number) => void }) {
  const { t } = useTranslation()
  const { shown, hold, release, held } = useHeld(session.positionSeconds)
  const commit = () => {
    if (held !== null) onSeek(held)
    release()
  }
  return (
    <div className="min-w-0 flex-1">
      <Bar
        label={t('cast.seek')}
        value={shown}
        max={Math.max(session.durationSeconds, 1)}
        disabled={session.state === 'loading'}
        onHold={hold}
        onLetGo={commit}
        className="h-6"
      >
        {(f) => (
          <div className="absolute inset-x-0 top-1/2 h-1 -translate-y-1/2 rounded-full bg-white/30">
            <div className="h-full rounded-full bg-white" style={{ width: `${f * 100}%` }} />
            <div
              className="absolute top-1/2 size-4 -translate-x-1/2 -translate-y-1/2 rounded-full bg-white shadow"
              style={{ left: `${f * 100}%` }}
            />
          </div>
        )}
      </Bar>
      <div className="flex justify-between px-1 text-xs text-white/80 tabular-nums">
        <span>{formatDuration(shown)}</span>
        <span>{formatDuration(session.durationSeconds)}</span>
      </div>
    </div>
  )
}

/** The speaker's volume as a player's: its glyph and a short bar beside it. */
function Volume({ session, onVolume }: { session: CastSession; onVolume: (percent: number) => void }) {
  const { t } = useTranslation()
  const { shown, hold, release, held } = useHeld(session.volume)
  const commit = () => {
    if (held !== null) onVolume(held)
    release()
  }
  const Glyph = shown === 0 ? VolumeX : Volume2
  return (
    <div className="flex shrink-0 items-center gap-2" title={`${shown}%`}>
      <Glyph size={22} />
      <Bar label={t('cast.volume')} value={shown} max={100} onHold={hold} onLetGo={commit} className="h-6 w-24">
        {(f) => (
          <div className="absolute inset-x-0 top-1/2 h-1 -translate-y-1/2 rounded-full bg-white/30">
            <div className="h-full rounded-full bg-white" style={{ width: `${f * 100}%` }} />
            <div
              className="absolute top-1/2 size-3 -translate-x-1/2 -translate-y-1/2 rounded-full bg-white"
              style={{ left: `${f * 100}%` }}
            />
          </div>
        )}
      </Bar>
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
