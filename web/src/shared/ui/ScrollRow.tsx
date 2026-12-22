import clsx from 'clsx'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { pageStep, scrollEdges, type ScrollEdges } from '@/shared/lib/scroll-edges'

/**
 * A row that scrolls sideways, with an arrow at each end that has more past it.
 *
 * A finger or a trackpad drags the row, and a mouse wheel turned over it moves
 * it (`installWheelRows`); the arrows are the mouse's way across a page at a
 * time. They show while the row is hovered or an arrow has
 * keyboard focus, and not at all for a finger (`pointer-coarse`). An arrow with
 * nothing past it is not drawn.
 *
 * `className` styles the scroller itself, which keeps the caller's padding,
 * gutters and snapping.
 */
export function ScrollRow({ className, children }: { className?: string; children: ReactNode }) {
  const { t } = useTranslation()
  const row = useRef<HTMLDivElement | null>(null)
  const scroller = useRef<HTMLDivElement | null>(null)
  const [edges, setEdges] = useState<ScrollEdges>({ back: false, forward: false })
  // The middle of the cards' picture (`data-row-art`), not of the row: a title
  // under a poster put the arrows below the middle of the poster.
  const [artMiddle, setArtMiddle] = useState<number | null>(null)

  const measure = useCallback(() => {
    const el = scroller.current
    if (!el) return
    const next = scrollEdges(el.scrollLeft, el.clientWidth, el.scrollWidth)
    setEdges((prev) => (prev.back === next.back && prev.forward === next.forward ? prev : next))
    const art = el.querySelector('[data-row-art]')
    const box = row.current?.getBoundingClientRect()
    const pic = art?.getBoundingClientRect()
    setArtMiddle(box && pic && pic.height > 0 ? Math.round(pic.top + pic.height / 2 - box.top) : null)
  }, [])

  useEffect(() => {
    const el = scroller.current
    if (!el) return
    measure()
    el.addEventListener('scroll', measure, { passive: true })
    const resize = typeof ResizeObserver === 'function' ? new ResizeObserver(measure) : null
    resize?.observe(el)
    for (const child of Array.from(el.children)) resize?.observe(child)
    return () => {
      el.removeEventListener('scroll', measure)
      resize?.disconnect()
    }
  }, [measure, children])

  const move = (direction: -1 | 1) => {
    const el = scroller.current
    if (el) el.scrollBy({ left: direction * pageStep(el.clientWidth), behavior: 'smooth' })
  }

  return (
    <div ref={row} className="group/row relative">
      <div ref={scroller} className={className}>
        {children}
      </div>
      {edges.back && <Arrow side="back" top={artMiddle} label={t('ui.scrollBack')} onClick={() => move(-1)} />}
      {edges.forward && <Arrow side="forward" top={artMiddle} label={t('ui.scrollForward')} onClick={() => move(1)} />}
    </div>
  )
}

function Arrow({
  side,
  top,
  label,
  onClick,
}: {
  side: 'back' | 'forward'
  /** From the row's top, in pixels; the row's middle when null. */
  top: number | null
  label: string
  onClick: () => void
}) {
  const Icon = side === 'back' ? ChevronLeft : ChevronRight
  return (
    <button
      type="button"
      aria-label={label}
      onClick={onClick}
      style={top === null ? undefined : { top }}
      className={clsx(
        'absolute top-1/2 z-10 grid h-11 w-11 -translate-y-1/2 place-items-center rounded-full',
        // White on the dark page and the dark posters: a dark disc there was
        // reported as hard to see.
        'bg-white text-black shadow-[0_2px_12px_rgba(0,0,0,0.6)]',
        'opacity-0 transition-opacity duration-150 ease-out hover:bg-white/85',
        'group-hover/row:opacity-100 focus-visible:opacity-100 pointer-coarse:hidden',
        side === 'back' ? '-left-2' : '-right-2',
      )}
    >
      <Icon size={26} />
    </button>
  )
}
