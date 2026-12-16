/** Which ends of a sideways row still have something past them. */
export interface ScrollEdges {
  back: boolean
  forward: boolean
}

/**
 * A pixel of slack either side: a zoomed page reports fractional scroll
 * positions, and a row one subpixel short of its end is at its end.
 */
export function scrollEdges(scrollLeft: number, clientWidth: number, scrollWidth: number): ScrollEdges {
  return {
    back: scrollLeft > 1,
    forward: scrollLeft + clientWidth < scrollWidth - 1,
  }
}

/**
 * How far one press of an arrow moves the row: most of what is shown, so the
 * card cut at the edge comes in whole and is still in view after the move.
 */
export function pageStep(clientWidth: number): number {
  return Math.max(1, Math.round(clientWidth * 0.85))
}
