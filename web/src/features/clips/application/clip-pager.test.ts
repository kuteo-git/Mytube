import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ClipPager } from './clip-pager'

const events = { onTurn: vi.fn(), onRest: vi.fn(), onDrag: vi.fn() }
let reel: HTMLElement
let pager: ClipPager
let height = 800
let resize = () => {}

const touch = (name: string, fingers: number) =>
  reel.dispatchEvent(Object.assign(new Event(name), { touches: Array(fingers) }))
const scrollTo = (top: number) => {
  reel.scrollTop = top
  reel.dispatchEvent(new Event('scroll'))
}

beforeEach(() => {
  vi.useFakeTimers()
  vi.clearAllMocks()
  height = 800
  vi.stubGlobal(
    'ResizeObserver',
    class {
      constructor(callback: () => void) {
        resize = callback
      }
      observe() {}
      disconnect() {}
    },
  )
  reel = document.createElement('div')
  Object.defineProperty(reel, 'clientHeight', { get: () => height })
  // Where a smooth scroll ends, with none of the way there.
  reel.scrollTo = vi.fn((to?: ScrollToOptions | number) => scrollTo((to as ScrollToOptions).top!)) as never
  pager = new ClipPager(reel, () => 5, events)
})
afterEach(() => {
  pager.close()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('ClipPager', () => {
  it('turns once the finger has let go past the half, not while it peeks', () => {
    touch('touchstart', 1)
    scrollTo(560)
    vi.advanceTimersByTime(1_000)
    expect(events.onTurn).not.toHaveBeenCalled()
    touch('touchend', 0)
    expect(events.onTurn.mock.calls).toEqual([[1]])
    scrollTo(800)
    vi.advanceTimersByTime(200)
    expect(events.onTurn).toHaveBeenCalledTimes(1)
    expect(events.onRest).toHaveBeenCalled()
  })

  it('turns to nothing when what was peeked at is put back', () => {
    touch('touchstart', 1)
    scrollTo(560)
    scrollTo(100)
    touch('touchend', 0)
    scrollTo(0)
    vi.advanceTimersByTime(200)
    expect(events.onTurn).not.toHaveBeenCalled()
  })

  it('turns on the way when a flick let go early carries it over', () => {
    touch('touchstart', 1)
    scrollTo(200)
    touch('touchend', 0)
    scrollTo(500)
    expect(events.onTurn.mock.calls).toEqual([[1]])
  })

  it('goes two pages for two presses, whatever it passes', () => {
    vi.mocked(reel.scrollTo).mockImplementation(() => {})
    pager.goTo(1)
    pager.goTo(pager.page + 1)
    scrollTo(300)
    scrollTo(1100)
    scrollTo(1600)
    vi.advanceTimersByTime(200)
    expect(events.onTurn.mock.calls).toEqual([[1], [2]])
    expect(events.onDrag).not.toHaveBeenCalled()
  })

  it('has no page before the first or after the last', () => {
    pager.goTo(-1)
    pager.goTo(6)
    expect(events.onTurn).not.toHaveBeenCalled()
  })

  it('stays on its page when the window takes another size', () => {
    pager.goTo(3)
    vi.advanceTimersByTime(600)
    events.onTurn.mockClear()
    height = 400
    reel.dispatchEvent(new Event('scroll'))
    resize()
    expect(reel.scrollTop).toBe(1200)
    vi.advanceTimersByTime(600)
    expect(events.onTurn).not.toHaveBeenCalled()
  })

  it('stays on it too when the browser has put the page back, and come to rest, before saying the size', () => {
    pager.goTo(2)
    vi.advanceTimersByTime(600)
    events.onTurn.mockClear()
    height = 334
    scrollTo(668)
    reel.dispatchEvent(new Event('scrollend'))
    resize()
    vi.advanceTimersByTime(600)
    expect(events.onTurn).not.toHaveBeenCalled()
    expect(reel.scrollTop).toBe(668)
  })
})
