import { useEffect, type RefObject } from 'react'
import { WheelTurns } from '../domain/turning'

/** Fingers this much further apart, or nearer, than they began. */
const APART = 1.15
const TOGETHER = 1 / APART
/** What Firefox calls a line of a wheel's turn. */
const LINE_PX = 16

const distance = ([a, b]: TouchList | Touch[]) => Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY)

/**
 * The wheel and two fingers. Neither is the browser's here: it would turn
 * several pages for one roll, and make the whole page larger. React listens
 * to both passively, and what is passive cannot be refused.
 */
export function useClipGestures(
  stage: RefObject<HTMLElement | null>,
  { onTurn, onPinch }: { onTurn: (by: -1 | 1) => void; onPinch: (apart: boolean) => void },
) {
  useEffect(() => {
    const element = stage.current!
    const listening = new AbortController()
    const options = { passive: false, signal: listening.signal }
    const turns = new WheelTurns()

    element.addEventListener(
      'wheel',
      (event) => {
        // The browser's zoom, and a menu longer than the window.
        if (event.ctrlKey || (event.target as Element).closest('[data-clip-menu]')) return
        event.preventDefault()
        if (Math.abs(event.deltaX) > Math.abs(event.deltaY)) return
        const unit = event.deltaMode === WheelEvent.DOM_DELTA_LINE ? LINE_PX : event.deltaMode === WheelEvent.DOM_DELTA_PAGE ? element.clientHeight : 1
        const by = turns.turn(event.timeStamp, event.deltaY * unit)
        if (by !== 0) onTurn(by)
      },
      options,
    )

    /** How far apart two fingers began; null with no pinch. */
    let from: number | null = null
    element.addEventListener(
      'touchstart',
      (event) => {
        if (event.touches.length === 2) from = distance(event.touches)
      },
      options,
    )
    element.addEventListener(
      'touchmove',
      (event) => {
        if (from === null) return
        // The one left on the glass is still the pinch's, or it would turn the clip.
        if (event.cancelable) event.preventDefault()
        if (event.touches.length < 2) return
        const by = distance(event.touches) / from
        if (by > APART || by < TOGETHER) onPinch(by > 1)
      },
      options,
    )
    const lifted = (event: TouchEvent) => {
      if (event.touches.length === 0) from = null
    }
    element.addEventListener('touchend', lifted, options)
    element.addEventListener('touchcancel', lifted, options)
    return () => listening.abort()
  }, [stage, onTurn, onPinch])
}
