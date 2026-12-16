import clsx from 'clsx'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { pageStep, scrollEdges, type ScrollEdges } from '@/shared/lib/scroll-edges'

/**
 * A row that scrolls sideways, with an arrow at each end that has more past it.
 *
 * A finger or a trackpad drags the row; a mouse wheel cannot, so the arrows are
 * the mouse's way across. They show while the row is hovered or an arrow has
 * keyboard focus, and not at all for a finger (`pointer-coarse`). An arrow with
 * nothing past it is not drawn.
 *
 * `className` styles the scroller itself, which keeps the caller's padding,
 * gutters and snapping.
 */
export function ScrollRow({ className, children }: { className?: string; children: ReactNode }) {
  const { t } = useTranslation()
  const scroller = useRef<HTMLDivElement | null>(null)
  const [edges, setEdges] = useState<ScrollEdges>({ back: false, forward: false })

  const measure = useCallback(() => {
    const el = scroller.current
    if (!el) return
    const next = scrollEdges(el.scrollLeft, el.clientWidth, el.scrollWidth)
    setEdges((prev) => (prev.back === next.back && prev.forward === next.forward ? prev : next))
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
    <div className="group/row relative">
      <div ref={scroller} className={className}>
        {children}
      </div>
      {edges.back && <Arrow side="back" label={t('ui.scrollBack')} onClick={() => move(-1)} />}
      {edges.forward && <Arrow side="forward" label={t('ui.scrollForward')} onClick={() => move(1)} />}
    </div>
  )
}

function Arrow({ side, label, onClick }: { side: 'back' | 'forward'; label: string; onClick: () => void }) {
  const Icon = side === 'back' ? ChevronLeft : ChevronRight
  return (
    <button
      type="button"
      aria-label={label}
      onClick={onClick}
      className={clsx(
        'absolute top-1/2 z-10 grid h-11 w-11 -translate-y-1/2 place-items-center rounded-full',
        'bg-black/70 text-white shadow-lg ring-1 ring-white/15',
        'opacity-0 transition-opacity duration-150 ease-out hover:bg-black/85',
        'group-hover/row:opacity-100 focus-visible:opacity-100 pointer-coarse:hidden',
        side === 'back' ? '-left-2' : '-right-2',
      )}
    >
      <Icon size={26} />
    </button>
  )
}
