import { scrollEdges } from './scroll-edges'

export interface Wheel {
  /** In pixels, whatever unit the device reported. */
  dx: number
  dy: number
  shift: boolean
}

export interface Row {
  scrollLeft: number
  clientWidth: number
  scrollWidth: number
}

/**
 * How far a wheel turned over a sideways row moves it, in pixels; 0 leaves
 * the wheel to the browser.
 *
 * Only an up-and-down turn is taken: a trackpad's sideways swipe and a
 * shifted wheel already move the row. At the end the wheel points past, the
 * page scrolls on, so a pointer resting on a row never holds the page still.
 */
export function sidewaysStep(wheel: Wheel, row: Row): number {
  if (wheel.shift || wheel.dy === 0 || Math.abs(wheel.dx) >= Math.abs(wheel.dy)) return 0
  const edges = scrollEdges(row.scrollLeft, row.clientWidth, row.scrollWidth)
  if (wheel.dy > 0 ? !edges.forward : !edges.back) return 0
  return wheel.dy
}

const LINE_PX = 16

/** How long the wheel must rest before a snapping row may snap again. */
const SNAP_BACK_MS = 180

/**
 * A mouse wheel over any sideways row (Continue watching, chapters, chips…)
 * moves that row, wherever the app draws one. Installed once, at the root,
 * so a row added later needs nothing of its own. Returns the uninstaller.
 */
export function installWheelRows(target: Window): () => void {
  // A row that snaps to its cards (Continue watching) pulls every small
  // step back to the card it was on, so it never moved: its snapping is off
  // while the wheel turns and back once it rests, so it still comes to rest
  // on a card. Kept per row: the inline value it had, and its timer.
  const unsnapped = new Map<HTMLElement, { inline: string; timer: number }>()
  const holdSnap = (row: HTMLElement) => {
    const held = unsnapped.get(row)
    if (held) {
      window.clearTimeout(held.timer)
    } else if (getComputedStyle(row).scrollSnapType.startsWith('none')) {
      return
    }
    const inline = held?.inline ?? row.style.scrollSnapType
    row.style.scrollSnapType = 'none'
    const timer = window.setTimeout(() => {
      row.style.scrollSnapType = inline
      unsnapped.delete(row)
    }, SNAP_BACK_MS)
    unsnapped.set(row, { inline, timer })
  }

  const onWheel = (event: WheelEvent) => {
    const row = sidewaysRowUnder(event.target)
    if (!row) return
    const unit = event.deltaMode === 1 ? LINE_PX : event.deltaMode === 2 ? row.clientWidth : 1
    const step = sidewaysStep({ dx: event.deltaX * unit, dy: event.deltaY * unit, shift: event.shiftKey }, row)
    if (step === 0) return
    event.preventDefault()
    holdSnap(row)
    row.scrollLeft += step
  }
  target.addEventListener('wheel', onWheel, { passive: false })
  return () => {
    target.removeEventListener('wheel', onWheel)
    for (const [row, held] of unsnapped) {
      window.clearTimeout(held.timer)
      row.style.scrollSnapType = held.inline
    }
    unsnapped.clear()
  }
}

/**
 * The nearest element under the pointer that scrolls sideways, unless one
 * that scrolls up and down comes first: a list inside a row keeps its wheel.
 */
function sidewaysRowUnder(start: EventTarget | null): HTMLElement | null {
  for (let el = start instanceof Element ? start : null; el && el !== document.body; el = el.parentElement) {
    if (!(el instanceof HTMLElement)) continue
    const style = getComputedStyle(el)
    if (scrolls(style.overflowY) && el.scrollHeight > el.clientHeight) return null
    if (scrolls(style.overflowX) && el.scrollWidth > el.clientWidth) return el
  }
  return null
}

function scrolls(overflow: string): boolean {
  return overflow === 'auto' || overflow === 'scroll'
}
