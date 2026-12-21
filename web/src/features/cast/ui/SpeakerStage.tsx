import clsx from 'clsx'
import { Cast, Pause, Play, SkipForward, Square, Volume2, VolumeX } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { formatDuration } from '@/shared/lib/format'
import { mediaURL } from '@/shared/lib/media'
import { currentItem, type CastSession } from '../domain/cast'
import { useCastControls } from '../application/queries'
import { Bar, useCommandError, useHeld, useStatusLine } from './CastRemote'

const button = 'grid size-9 shrink-0 place-items-center rounded-full hover:bg-white/10 disabled:opacity-40'

/**
 * Where the picture is on the watch page while this profile's speaker plays
 * it: the song's cover under the remote's dark fade, laid out as the player
 * is (the position along the foot, play, next, volume and the time under it
 * on the left), stop at the top, and the speaker named in the middle. The
 * player's own menu (quality, settings, picture-in-picture) has nothing to do
 * with a speaker and is not drawn.
 */
export function SpeakerStage({ session }: { session: CastSession }) {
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

  return (
    <section className="relative isolate flex size-full flex-col bg-black text-white" aria-label={status}>
      {cover && <img src={cover} alt="" className="absolute inset-0 -z-10 size-full object-cover" />}
      <div className="absolute inset-0 -z-10 bg-gradient-to-b from-black/35 to-black/80" />

      <div className="flex justify-end p-3">
        <button
          type="button"
          aria-label={t('cast.stop')}
          className="grid size-11 place-items-center rounded-full bg-black/45 hover:bg-black/60"
          onClick={() => controls.stop.mutate(undefined, { onError })}
        >
          <Square size={18} fill="currentColor" />
        </button>
      </div>

      <div className="grid flex-1 place-items-center px-4">
        <p className="flex max-w-full items-center gap-2 rounded-full bg-black/55 px-4 py-2 text-base font-medium backdrop-blur-sm">
          <Cast size={18} className="shrink-0 text-brand" />
          <span className="truncate">{status}</span>
        </p>
      </div>

      <div className="px-3 pb-1">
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
            onClick={() =>
              playing ? controls.pause.mutate(undefined, { onError }) : controls.resume.mutate(undefined, { onError })
            }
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
          <StageVolume session={session} onVolume={(v) => controls.volume.mutate(v, { onError })} />
          <span className="ml-1 text-xs tabular-nums">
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
    <div className="group flex items-center" title={`${shown}%`}>
      <span className={clsx(button, 'hover:bg-transparent')}>
        <Glyph size={24} />
      </span>
      <Bar
        label={t('cast.volume')}
        value={shown}
        max={100}
        onHold={hold}
        onLetGo={letGo}
        className="h-6 w-0 overflow-hidden transition-[width] duration-150 group-focus-within:w-20 group-hover:w-20"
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
