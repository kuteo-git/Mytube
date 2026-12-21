import clsx from 'clsx'
import { Cast, Maximize2, Pause, Play, SkipForward, Volume2, VolumeX, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { formatDuration } from '@/shared/lib/format'
import { BAR_THUMB_WIDTH } from '@/features/watch/application/player-geometry'
import { mediaURL } from '@/shared/lib/media'
import { currentItem, type CastSession } from '../domain/cast'
import { useCastControls } from '../application/queries'
import { Bar, useCommandError, useHeld, useStatusLine } from './SpeakerControls'

const button = 'grid size-9 shrink-0 place-items-center rounded-full hover:bg-white/10 disabled:opacity-40'

/**
 * Where the picture is on the watch page while this profile's speaker plays
 * it: the song's cover under the remote's dark fade, laid out as the player
 * is (the position along the foot, play, next, volume and the time under it
 * on the left), the X at the top, and the speaker named in the middle. The
 * player's own menu (quality, settings, picture-in-picture) has nothing to do
 * with a speaker and is not drawn.
 *
 * Away from the watch page it is the miniplayer, and behaves as the player's
 * does: the corner one opens the watch page from its picture or its expand
 * button, the phone's bar from anywhere on it; X ends the speaker, as the
 * phone's capsule does, and puts the miniplayer away.
 */
export function SpeakerStage({
  session,
  variant,
  onExpand,
  onClose,
}: {
  session: CastSession
  variant: 'full' | 'mini' | 'bar'
  onExpand: () => void
  onClose: () => void
}) {
  const { t } = useTranslation()
  const controls = useCastControls(session.id)
  const onError = useCommandError()
  const status = useStatusLine(session)
  const item = currentItem(session)
  const cover = mediaURL(item?.thumbnailUrl)
  const playing = session.state !== 'paused'
  const seek = useHeld(session.positionSeconds)
  const letGoSeek = () => {
    if (seek.held !== null) controls.seek.mutate(seek.held, { onError })
    seek.release()
  }
  const duration = Math.max(session.durationSeconds, 1)
  const togglePlay = () =>
    playing ? controls.pause.mutate(undefined, { onError }) : controls.resume.mutate(undefined, { onError })
  // Put away once the speaker has stopped, or the shell would bring it back.
  const close = () => controls.stop.mutate(undefined, { onError, onSuccess: onClose })

  if (variant === 'bar') {
    return (
      <section className="relative flex size-full items-center text-white" aria-label={status}>
        <button type="button" onClick={onExpand} className="absolute inset-0" aria-label={t('player.expand')} />
        <div className="h-full shrink-0 bg-black" style={{ width: BAR_THUMB_WIDTH }}>
          {cover && <img src={cover} alt="" className="size-full object-cover" />}
        </div>
        <div className="pointer-events-none min-w-0 flex-1 px-3">
          <p className="clamp-1 text-xs font-medium">{item?.title}</p>
          <p className="clamp-1 flex items-center gap-1 text-[11px] text-text-2">
            <Cast size={12} className="shrink-0 text-brand" />
            {status}
          </p>
        </div>
        <div className="relative z-10 flex items-center gap-1 pr-2">
          <button
            type="button"
            onClick={togglePlay}
            disabled={session.state === 'loading'}
            className="grid size-10 place-items-center rounded-full"
            aria-label={playing ? t('cast.pause') : t('cast.play')}
          >
            {playing ? <Pause size={20} /> : <Play size={20} />}
          </button>
          <button
            type="button"
            onClick={close}
            className="grid size-10 place-items-center rounded-full"
            aria-label={t('player.closePlayer')}
          >
            <X size={20} />
          </button>
        </div>
      </section>
    )
  }

  const mini = variant === 'mini'
  return (
    <section className="group relative isolate flex size-full flex-col bg-black text-white" aria-label={status}>
      {cover && <img src={cover} alt="" className="absolute inset-0 -z-10 size-full object-cover" />}
      <div className="absolute inset-0 -z-10 bg-gradient-to-b from-black/35 to-black/80" />

      {mini ? (
        <>
          {/* The picture opens the watch page, as the player's corner does;
              the row of controls along the foot does not. */}
          <button
            type="button"
            onClick={onExpand}
            className="absolute inset-x-0 top-0 bottom-14"
            aria-label={t('player.expand')}
          />
          {/* Above the picture's button: a row left in the flow is painted
              under anything positioned, and the X opened the watch page. */}
          <div className="pointer-events-none relative z-10 flex justify-between p-2 opacity-0 transition-opacity duration-150 group-focus-within:opacity-100 group-hover:opacity-100">
            <button
              type="button"
              onClick={onExpand}
              className="pointer-events-auto grid size-8 place-items-center rounded-full bg-black/70"
              aria-label={t('player.expand')}
            >
              <Maximize2 size={16} />
            </button>
            <button
              type="button"
              onClick={close}
              className="pointer-events-auto grid size-8 place-items-center rounded-full bg-black/70"
              aria-label={t('player.closePlayer')}
            >
              <X size={18} />
            </button>
          </div>
        </>
      ) : (
        <div className="flex justify-end p-3">
          {/* The miniplayer's X, larger: the speaker stops, and so does the
              player here. */}
          <button
            type="button"
            aria-label={t('player.closePlayer')}
            className="grid size-11 place-items-center rounded-full bg-black/45 hover:bg-black/60"
            onClick={close}
          >
            <X size={22} />
          </button>
        </div>
      )}

      <div className="pointer-events-none grid flex-1 place-items-center px-4">
        <p
          className={clsx(
            'flex max-w-full items-center gap-2 rounded-full bg-black/55 font-medium backdrop-blur-sm',
            mini ? 'px-3 py-1 text-xs' : 'px-4 py-2 text-base',
          )}
        >
          <Cast size={mini ? 14 : 18} className="shrink-0 text-brand" />
          <span className="truncate">{status}</span>
        </p>
      </div>

      <div className="relative z-10 px-3 pb-1">
        <Bar
          label={t('cast.seek')}
          value={seek.shown}
          max={duration}
          disabled={session.state === 'loading'}
          onHold={seek.hold}
          onLetGo={letGoSeek}
          className="h-4"
        >
          {(f) => (
            <div className="absolute inset-x-0 top-1/2 h-1 -translate-y-1/2 rounded-full bg-white/25">
              <div className="h-full rounded-full bg-brand" style={{ width: `${f * 100}%` }} />
            </div>
          )}
        </Bar>
        <div className="flex items-center gap-2 py-1.5">
          <button
            type="button"
            aria-label={playing ? t('cast.pause') : t('cast.play')}
            className={button}
            disabled={session.state === 'loading'}
            onClick={togglePlay}
          >
            {playing ? <Pause size={24} /> : <Play size={24} />}
          </button>
          <button
            type="button"
            aria-label={t('cast.next')}
            className={button}
            disabled={session.currentIndex >= session.queue.length - 1}
            onClick={() => controls.next.mutate(undefined, { onError })}
          >
            <SkipForward size={24} />
          </button>
          {!mini && <StageVolume session={session} onVolume={(v) => controls.volume.mutate(v, { onError })} />}
          <span className="ml-1 truncate text-xs tabular-nums">
            {formatDuration(seek.shown)} / {formatDuration(session.durationSeconds)}
          </span>
        </div>
      </div>
    </section>
  )
}

/** The player's volume: its glyph, and a bar that opens beside it when pointed at. */
function StageVolume({ session, onVolume }: { session: CastSession; onVolume: (percent: number) => void }) {
  const { t } = useTranslation()
  const { shown, hold, release, held } = useHeld(session.volume)
  const letGo = () => {
    if (held !== null) onVolume(held)
    release()
  }
  const Glyph = shown === 0 ? VolumeX : Volume2
  return (
    <div className="group/volume flex items-center" title={`${shown}%`}>
      <span className={clsx(button, 'hover:bg-transparent')}>
        <Glyph size={24} />
      </span>
      <Bar
        label={t('cast.volume')}
        value={shown}
        max={100}
        onHold={hold}
        onLetGo={letGo}
        className="h-6 w-0 overflow-hidden transition-[width] duration-150 group-focus-within/volume:w-20 group-hover/volume:w-20"
      >
        {(f) => (
          <div className="absolute inset-x-1 top-1/2 h-1 -translate-y-1/2 rounded-full bg-white/30">
            <div className="h-full rounded-full bg-white" style={{ width: `${f * 100}%` }} />
          </div>
        )}
      </Bar>
    </div>
  )
}
