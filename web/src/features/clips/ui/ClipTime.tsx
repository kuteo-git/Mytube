import clsx from 'clsx'
import { useRef, useState, type PointerEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useFormat } from '@/shared/lib/useFormat'
import type { ClipDeck } from '../application/clip-deck'
import { useClipPosition } from '../application/use-clip-position'
import type { Clip } from '../domain/clip'

/** The time, and the line it moves along: pressed or dragged, the clip goes there as it is let go. */
export function ClipTime({ clip, deck, className, onUsed }: { clip: Clip; deck: ClipDeck; className: string; onUsed: () => void }) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const at = useClipPosition(deck)
  const line = useRef<HTMLDivElement>(null)
  /** The share of the clip a finger is at, null with none on the line. */
  const [drag, setDrag] = useState<number | null>(null)
  const length = clip.durationSeconds
  const seconds = Math.min(length, drag === null ? at : drag * length)

  const shareAt = (event: PointerEvent) => {
    const { left, width } = line.current!.getBoundingClientRect()
    return Math.min(1, Math.max(0, (event.clientX - left) / width))
  }

  return (
    <div
      className={clsx(
        'pointer-events-none absolute inset-x-0 bottom-0 bg-linear-to-t from-black/60 to-transparent px-4 pt-12 pb-3.5',
        'min-[700px]:rounded-b-2xl max-[700px]:pb-[62px]',
        className,
      )}
    >
      <span className="inline-block rounded-full bg-[rgb(40_40_40/0.55)] px-3 py-1.5 text-[13px] leading-[18px] font-medium tabular-nums backdrop-blur-sm">
        {fmt.duration(Math.floor(seconds))} / {fmt.duration(Math.floor(length))}
      </span>
      <div
        ref={line}
        role="slider"
        tabIndex={0}
        aria-label={t('ui.seek')}
        aria-valuemin={0}
        aria-valuemax={Math.floor(length)}
        aria-valuenow={Math.floor(seconds)}
        aria-valuetext={fmt.duration(Math.floor(seconds))}
        className="group pointer-events-auto mt-1 flex h-5 cursor-pointer touch-none items-center"
        onPointerDown={(e) => {
          e.currentTarget.setPointerCapture(e.pointerId)
          setDrag(shareAt(e))
          onUsed()
        }}
        onPointerMove={(e) => {
          if (drag === null) return
          setDrag(shareAt(e))
          onUsed()
        }}
        onPointerUp={(e) => {
          if (drag === null) return
          deck.seekTo(shareAt(e) * length)
          setDrag(null)
          onUsed()
        }}
        onPointerCancel={() => setDrag(null)}
      >
        <div className="h-[3px] w-full overflow-hidden rounded-full bg-white/30 transition-[height] duration-150 group-hover:h-[5px]">
          <div className="h-full rounded-full bg-brand" style={{ width: `${length > 0 ? (100 * seconds) / length : 0}%` }} />
        </div>
      </div>
    </div>
  )
}
