export type PagerEvents = {
  /** `page` is the one meant to be seen: said once, before it has come to rest. */
  onTurn: (page: number) => void
  /** Nothing moves: the time to do what would cost a frame. */
  onRest: () => void
  /** A finger has moved the pages by `px`, down the list when positive. */
  onDrag: (px: number) => void
}

/** Without `scrollend`, as on an older iPhone: this long with no movement is rest. */
const REST_MS = 120
/** A turn asked for has begun to move by then. */
const BEGUN_MS = 500

/**
 * The pages of a snapping scroller, and which one is meant.
 *
 * The browser moves them, which is what makes a swipe follow the finger, and
 * says only where they are. A page peeked at and let go again is not turned
 * to, two presses in a row are two pages, and a window made another size turns
 * none.
 */
export class ClipPager {
  /** The page meant, which the scroller may still be on its way to. */
  page = 0

  private height: number
  private last = 0
  private finger = false
  /** On its way to a page asked for, not dragged. */
  private going = false
  private resting: number | undefined
  private readonly listening = new AbortController()
  private readonly resized: ResizeObserver

  constructor(
    private readonly reel: HTMLElement,
    private readonly lastPage: () => number,
    private readonly events: PagerEvents,
  ) {
    this.height = reel.clientHeight
    const { signal } = this.listening
    const listen = (name: string, listener: (event: Event) => void) =>
      reel.addEventListener(name, listener, { passive: true, signal })
    listen('touchstart', () => {
      this.finger = true
      this.going = false
    })
    const lifted = (event: Event) => {
      this.finger = (event as TouchEvent).touches.length > 0
      if (this.finger) return
      this.look()
      this.restIn(REST_MS)
    }
    listen('touchend', lifted)
    listen('touchcancel', lifted)
    listen('scroll', () => this.scrolled())
    listen('scrollend', () => this.rested())
    this.resized = new ResizeObserver(() => this.fit())
    this.resized.observe(reel)
  }

  close() {
    this.listening.abort()
    this.resized.disconnect()
    window.clearTimeout(this.resting)
  }

  get isResting(): boolean {
    return !this.finger && !this.going && this.resting === undefined
  }

  /** Turns to `page`, when there is one. */
  goTo(page: number) {
    if (page < 0 || page > this.lastPage() || page === this.page) return
    this.going = true
    this.page = page
    this.events.onTurn(page)
    const still = matchMedia('(prefers-reduced-motion: reduce)').matches
    this.reel.scrollTo({ top: page * this.height, behavior: still ? 'instant' : 'smooth' })
    this.restIn(BEGUN_MS)
  }

  /** Stands on `page` without having turned to it. */
  place(page: number) {
    this.page = page
    this.height = this.reel.clientHeight
    this.reel.scrollTop = page * this.height
    this.last = this.reel.scrollTop
  }

  private scrolled() {
    // Another size of window: `fit` is on its way, and what is read before it is of no page.
    if (this.reel.clientHeight !== this.height) return
    const moved = this.reel.scrollTop - this.last
    this.last = this.reel.scrollTop
    if (!this.going) this.events.onDrag(moved)
    this.look()
    this.restIn(REST_MS)
  }

  private look() {
    if (this.finger || this.going || this.height === 0) return
    // A window made another size: the browser moves the pages, and rests, before it says so.
    if (this.reel.clientHeight !== this.height) return this.fit()
    const near = Math.min(this.lastPage(), Math.max(0, Math.round(this.reel.scrollTop / this.height)))
    if (near === this.page) return
    this.page = near
    this.events.onTurn(near)
  }

  private restIn(ms: number) {
    window.clearTimeout(this.resting)
    this.resting = window.setTimeout(() => this.rested(), ms)
  }

  private rested() {
    window.clearTimeout(this.resting)
    this.resting = undefined
    if (this.finger) return
    this.going = false
    this.look()
    this.events.onRest()
  }

  private fit() {
    if (this.reel.clientHeight !== this.height) this.place(this.page)
  }
}
