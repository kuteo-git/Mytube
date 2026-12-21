import { useEffect, useLayoutEffect, useRef } from 'react'
import { useLocation, useNavigationType } from 'react-router-dom'
import { type NavKind, canReach, isTabRoot, onlyOverlayMoved, scrollTargetFor } from './scroll-restoration'

/**
 * Two records, because two questions are being asked.
 *
 * By history entry answers "where was I when I left this exact screen", which
 * is what a back button needs. By path answers "where does this tab live", which
 * is what returning to a tab needs — and those differ: a tab returned to is
 * usually a *new* history entry with no memory of its own.
 */
const ENTRY_PREFIX = 'yt-scroll:'
const PATH_PREFIX = 'yt-scroll-path:'

/**
 * Frames to keep trying a restore for.
 *
 * Returning to a feed needs the grid rebuilt before there is anywhere to scroll
 * to; the query cache makes that quick but not synchronous. Twenty frames is
 * about a third of a second — long enough for a cached page, short enough that
 * a page which genuinely got shorter settles rather than fighting a scroll the
 * viewer has since started themselves.
 */
const RESTORE_FRAMES = 20

function read(prefix: string, key: string): number | undefined {
  try {
    const raw = window.sessionStorage.getItem(prefix + key)
    return raw === null ? undefined : Number(raw)
  } catch {
    return undefined
  }
}

function write(prefix: string, key: string, y: number) {
  try {
    window.sessionStorage.setItem(prefix + key, String(y))
  } catch {
    // Private mode, or a full quota. Losing a scroll position is not worth
    // failing a navigation over.
  }
}

/**
 * Give the app a phone's scrolling manners.
 *
 * Kept in `sessionStorage` rather than in a module variable so a reload does
 * not wipe every position — history survives a reload, and a back button that
 * works before one and not after is worse than one that never worked.
 */
/**
 * An off switch, for telling this hook apart from everything else on the page.
 *
 * `sessionStorage.setItem('yt-scroll-off', '1')` and reload: navigation stops
 * scrolling entirely and the app behaves as it did before any of this existed.
 * It is here because a flicker reported against the top bar could be this hook
 * moving the viewport, or something else moving it, and no amount of reading
 * the code settles which — one reload does.
 */
function disabled(): boolean {
  try {
    return window.sessionStorage.getItem('yt-scroll-off') === '1'
  } catch {
    return false
  }
}

/**
 * @param scroller the element that scrolls, or null before it is mounted. The
 * page scrolls inside `<main>` rather than the window so that the browser's own
 * address bar never collapses — on a phone that collapse resizes the viewport
 * and moves everything pinned to the top edge, which is what a restored
 * position looked like: the top bar flickering on every tab switch.
 */
/**
 * Says what the scroller was doing at each navigation, when asked.
 *
 * `sessionStorage.setItem('yt-scroll-debug', '1')` and reload. It reports the
 * offset on arrival and what this hook decided to do about it, which is the one
 * question reading the code cannot settle: whether a lost position was moved by
 * this hook, by something else, or was never there to begin with.
 */
function report(what: string, detail: Record<string, unknown>) {
  try {
    if (window.sessionStorage.getItem('yt-scroll-debug') !== '1') return
  } catch {
    return
  }
  console.info(`[scroll] ${what}`, detail)
}

export function useScrollRestoration(scroller: HTMLElement | null) {
  const { key, pathname } = useLocation()
  const navigationType = useNavigationType() as NavKind
  const currentRef = useRef({ key, pathname })
  const previousPathRef = useRef<string | null>(null)
  /** What the layout effect decided, for the after-paint check below. */
  const targetRef = useRef<number | null>(null)
  /**
   * Whether the last run had no scroller to work on.
   *
   * That is what a layer over the page looks like from here: the phone's watch
   * screen is drawn above `<main>` while `<main>` goes on holding the page
   * underneath, so this hook is handed nothing and the page is left alone.
   *
   * Coming back out of one must leave it alone too. The scroller never moved —
   * it was never the thing that changed — so there is nothing to restore, and
   * restoring anyway can only make it worse: a POP with no recorded position
   * resolves to zero, which threw the page to the top precisely when it had
   * been sitting in the right place the whole time.
   */
  const wasSuspendedRef = useRef(false)

  // Take the browser's own restoration out of the argument.
  //
  // It has nothing to restore now that the window does not scroll, but saying
  // so costs one line and the alternative is a rule that quietly starts
  // applying again the day anything makes the document scrollable.
  useEffect(() => {
    const previous = window.history.scrollRestoration
    window.history.scrollRestoration = 'manual'
    return () => {
      window.history.scrollRestoration = previous
    }
  }, [])

  // Record where this screen is being left, under both keys. Written
  // continuously rather than on the way out: React unmounts the old page before
  // a cleanup could read a meaningful offset, and by then the window has often
  // already moved.
  useEffect(() => {
    currentRef.current = { key, pathname }
    if (!scroller) return
    let frame = 0
    const onScroll = () => {
      if (frame) return
      // Both the position and the screen it belongs to are read *now* and
      // carried into the frame. Reading them when the frame fires was a real
      // bug waiting to happen: a scroll on the way out of a page schedules a
      // frame that lands after the router has already moved on, and the old
      // page's offset would be filed under the new page's name.
      const at = currentRef.current
      const y = scroller.scrollTop
      frame = window.requestAnimationFrame(() => {
        frame = 0
        write(ENTRY_PREFIX, at.key, y)
        write(PATH_PREFIX, at.pathname, y)
      })
    }
    scroller.addEventListener('scroll', onScroll, { passive: true })
    return () => {
      scroller.removeEventListener('scroll', onScroll)
      if (frame) window.cancelAnimationFrame(frame)
    }
  }, [key, pathname, scroller])

  // A layout effect, not an ordinary one, and the difference is visible.
  //
  // `useEffect` runs after the browser has painted, so the new page got one
  // frame at the offset the old one left behind — or at zero, where a shorter
  // page had the browser clamp it — and only then jumped to where it belonged.
  // With a sticky top bar that intermediate frame is not subtle: the bar is
  // repositioned twice in two frames and reads as a flicker on every tab
  // switch. Running before paint puts the scroll in the same frame as the
  // content, so there is only ever one position to see.
  //
  // The retry loop below still paints early when the content genuinely is not
  // there yet; nothing can scroll to an offset a page does not have.
  useLayoutEffect(() => {
    if (disabled()) return
    if (!scroller) {
      wasSuspendedRef.current = true
      report('suspended — a layer is over the page', { pathname })
      return
    }
    if (wasSuspendedRef.current) {
      wasSuspendedRef.current = false
      previousPathRef.current = pathname
      targetRef.current = null
      report('resumed, leaving the offset alone', {
        pathname,
        at: scroller.scrollTop,
      })
      return
    }
    const overlayOnly = onlyOverlayMoved(previousPathRef.current, pathname)
    const samePath = previousPathRef.current === pathname
    previousPathRef.current = pathname
    if (overlayOnly) {
      targetRef.current = null
      report('a film opened or closed over the page, leaving it alone', { pathname })
      return
    }

    const target = scrollTargetFor({
      kind: navigationType,
      tabRoot: isTabRoot(pathname),
      samePath,
      savedForEntry: read(ENTRY_PREFIX, key),
      savedForPath: read(PATH_PREFIX, pathname),
    })
    targetRef.current = target
    report('deciding', {
      pathname,
      kind: navigationType,
      at: scroller.scrollTop,
      target,
      savedForEntry: read(ENTRY_PREFIX, key),
      savedForPath: read(PATH_PREFIX, pathname),
    })
    if (target === null) return

    // Already there. Worth checking rather than scrolling anyway: on a phone
    // every scroll can slide the browser's own address bar in or out, and that
    // resizes the viewport and shifts the sticky top bar. Two tabs both at the
    // top — the ordinary case — would otherwise pay for a scroll that changes
    // nothing and be seen doing it.
    if (scroller.scrollTop === target) return

    // Instantly, never smoothly. The player host converts between fixed and
    // absolute positioning by reading window.scrollY during a layout effect
    // (player-context.tsx), and a scroll still in motion would have it read a
    // number that is about to be wrong — the miniplayer jumps, then animates.
    if (target === 0) {
      scroller.scrollTop = 0
      return
    }

    let frames = 0
    let raf = 0
    const attempt = () => {
      if (canReach(target, scroller.scrollHeight, scroller.clientHeight)) {
        scroller.scrollTop = target
        return
      }
      // Still shorter than the offset it is being asked for, which on a feed
      // means the rows are arriving. Landing now would put it at the bottom of
      // a half-built page — indistinguishable from the position having been
      // forgotten.
      if (++frames < RESTORE_FRAMES) raf = window.requestAnimationFrame(attempt)
    }
    attempt()
    return () => {
      if (raf) window.cancelAnimationFrame(raf)
    }
  }, [key, pathname, navigationType, scroller])

  // Say it once more after paint, and only if something moved.
  //
  // Moving the restore before paint cost the ordering that used to make it the
  // last word: a parent's layout effect runs *before* a child's ordinary
  // effect, so a page that scrolls itself on mount now lands after this and
  // wins. HomePage did exactly that, and this pairing is what stops the next
  // one being a silent regression.
  //
  // Normally a no-op — the position is already the target, and nothing is
  // called — so it adds no second scroll and no second flicker of its own.
  useEffect(() => {
    if (disabled() || !scroller) return
    const target = targetRef.current
    if (target === null || scroller.scrollTop === target) return
    if (!canReach(target, scroller.scrollHeight, scroller.clientHeight)) return
    scroller.scrollTop = target
  }, [key, pathname, navigationType, scroller])
}
