import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ClipDeck } from './clip-deck'

const graph = vi.hoisted(() => ({
  state: null as string | null,
  attached: new Set<Element>(),
  gains: new Map<Element, number>(),
}))
vi.mock('@/features/watch/application/audio-graph', () => ({
  getAudioContext: () => {
    graph.state ??= 'suspended'
  },
  resumeAudio: () => {
    if (graph.state && navigator.userActivation?.isActive) graph.state = 'running'
  },
  audioState: () => graph.state,
  attachElement: (el: Element) => graph.attached.add(el),
  isAttached: (el: Element) => graph.attached.has(el),
  setElementGain: (el: Element, level: number) => graph.gains.set(el, level),
  onAudioGraphChanged: () => () => undefined,
}))
const pressing = (isActive: boolean) =>
  Object.defineProperty(navigator, 'userActivation', { configurable: true, value: { isActive } })

const clips = ['a', 'b', 'c', 'd'].map((id) => ({ id, url: `/${id}.mp4` }))
const refusal = () => Promise.reject(new DOMException('no', 'NotAllowedError'))

let deck: ClipDeck
let frames: HTMLElement[]
const leftAt = vi.fn(() => 0)
const onGivenUp = vi.fn()
const video = (i: number) => frames[i].querySelector('video')!
const loaded = (i: number) => {
  Object.defineProperty(video(i), 'readyState', { configurable: true, value: 4 })
  video(i).dispatchEvent(new Event('loadeddata'))
}

beforeEach(() => {
  vi.useFakeTimers()
  vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => undefined)
  frames = [0, 1, 2].map(() => document.createElement('div'))
  deck = new ClipDeck(0.8, leftAt, onGivenUp)
  deck.mount(frames)
  deck.deal(clips)
  deck.setPlaying(true)
})
afterEach(() => {
  frames.forEach((_, i) => Object.defineProperty(video(i), 'readyState', { configurable: true, value: 0 }))
  deck.close()
  vi.restoreAllMocks()
  vi.useRealTimers()
  leftAt.mockReturnValue(0)
  onGivenUp.mockClear()
})

describe('ClipDeck', () => {
  it('plays the page turned to and quiets the one it leaves', () => {
    deck.turnTo(0)
    expect(video(0).src).toContain('/a.mp4')
    expect(video(0).paused).toBe(false)
    deck.openNeighbours()
    expect(video(1).src).toContain('/b.mp4')
    expect(video(1).paused).toBe(true)
    deck.turnTo(1)
    expect(video(0).paused).toBe(true)
    expect(video(1).paused).toBe(false)
  })

  it('makes no element for a turn', () => {
    const before = frames.map((_, i) => video(i))
    for (const page of [0, 1, 2, 3]) {
      deck.turnTo(page)
      deck.openNeighbours()
    }
    expect(frames.map((_, i) => video(i))).toEqual(before)
    expect(deck.store.get().pages).toEqual([3, 1, 2])
  })

  it('goes on from where a clip was left', () => {
    leftAt.mockReturnValue(8)
    deck.turnTo(0)
    expect(video(0).currentTime).toBe(8)
  })

  it('plays without sound where the browser refuses it, and with it from the first press on', async () => {
    const play = vi.spyOn(HTMLMediaElement.prototype, 'play').mockImplementationOnce(refusal)
    deck.turnTo(0)
    await vi.advanceTimersByTimeAsync(0)
    expect(deck.store.get()).toMatchObject({ muted: true, playing: true })
    expect(video(0).muted).toBe(true)
    play.mockClear()
    deck.unlock()
    await vi.advanceTimersByTimeAsync(0)
    expect(deck.store.get().muted).toBe(false)
    expect(frames.map((_, i) => video(i).muted)).toEqual([false, false, false])
    // Every one of them, or a phone refuses the next clip its sound.
    expect(new Set(play.mock.contexts).size).toBe(3)
    expect(video(1).paused).toBe(true)
  })

  it('keeps saying it is muted when the press was not one the browser takes', async () => {
    const play = vi.spyOn(HTMLMediaElement.prototype, 'play').mockImplementationOnce(refusal)
    deck.turnTo(0)
    await vi.advanceTimersByTimeAsync(0)
    play.mockImplementation(function (this: HTMLMediaElement) {
      return this.muted ? Promise.resolve() : refusal()
    })
    deck.unlock()
    await vi.advanceTimersByTimeAsync(0)
    expect(deck.store.get()).toMatchObject({ muted: true, playing: true })
  })

  it('waits for a press where nothing plays by itself', async () => {
    vi.spyOn(HTMLMediaElement.prototype, 'play').mockImplementation(refusal)
    deck.turnTo(0)
    await vi.advanceTimersByTimeAsync(0)
    expect(deck.store.get().playing).toBe(false)
  })

  it('counts the seconds a clip is seen moving, and none while it is paused', () => {
    deck.turnTo(0)
    loaded(0)
    vi.advanceTimersByTime(3_000)
    deck.setPlaying(false)
    vi.advanceTimersByTime(5_000)
    expect(deck.watchedSeconds).toBeCloseTo(3, 1)
    deck.setPlaying(true)
    vi.advanceTimersByTime(1_000)
    expect(deck.watchedSeconds).toBeCloseTo(4, 1)
    deck.turnTo(1)
    expect(deck.watchedSeconds).toBe(0)
  })

  it('says whose picture is up', () => {
    deck.turnTo(0)
    expect(deck.store.get().framed).toEqual([])
    loaded(0)
    expect(deck.store.get().framed).toEqual(['a'])
  })

  it('opens a clip with no picture once more, then gives it up, and waits at the second in a row', () => {
    deck.turnTo(0)
    vi.advanceTimersByTime(4_000)
    expect(onGivenUp).not.toHaveBeenCalled()
    vi.advanceTimersByTime(4_000)
    expect(onGivenUp).toHaveBeenCalledWith(0)
    deck.turnTo(1)
    vi.advanceTimersByTime(60_000)
    expect(onGivenUp).toHaveBeenCalledTimes(1)
  })

  it('turns the clip down by a share of the viewer’s own level', () => {
    deck.turnTo(0)
    expect(video(0).volume).toBeCloseTo(0.8)
    deck.setLoudness(0.5)
    expect(video(0).volume).toBeCloseTo(0.4)
  })

  it('says it stands when something outside stopped it, and one press plays it again', () => {
    deck.turnTo(0)
    loaded(0)
    video(0).pause()
    video(0).dispatchEvent(new Event('pause'))
    expect(deck.store.get().playing).toBe(false)
    deck.setPlaying(true)
    expect(video(0).paused).toBe(false)
  })

  it('does not take the pause a browser gives a clip that will not load for one of its viewer', () => {
    deck.turnTo(0)
    Object.defineProperty(video(0), 'error', { configurable: true, value: { code: 4 } })
    video(0).pause()
    video(0).dispatchEvent(new Event('error'))
    expect(deck.store.get().playing).toBe(true)
    vi.advanceTimersByTime(8_000)
    expect(onGivenUp).toHaveBeenCalledWith(0)
    Reflect.deleteProperty(video(0), 'error')
  })

  it('does not take the pause of the clip it left for one of the clip it plays', () => {
    deck.turnTo(0)
    deck.turnTo(1)
    video(0).dispatchEvent(new Event('pause'))
    expect(deck.store.get().playing).toBe(true)
  })
})

describe('where a page cannot set how loud a clip is', () => {
  beforeEach(() => {
    vi.spyOn(HTMLMediaElement.prototype, 'volume', 'get').mockReturnValue(1)
    vi.spyOn(HTMLMediaElement.prototype, 'volume', 'set').mockImplementation(() => undefined)
    deck.turnTo(0)
  })
  afterEach(() => {
    pressing(false)
    graph.state = null
    graph.attached.clear()
    graph.gains.clear()
  })

  it('leaves the clip alone while the page’s sound sleeps: put through it, the clip would freeze', () => {
    graph.state = 'suspended'
    deck.setLoudness(0.5)
    expect(graph.attached.size).toBe(0)
  })

  it('wakes the page’s sound in any press, and then turns the clip down through it and up again', () => {
    pressing(true)
    deck.unlock()
    deck.setLoudness(0.5)
    expect(graph.gains.get(video(0))).toBeCloseTo(0.4)
    deck.setLoudness(1)
    expect(graph.gains.get(video(0))).toBeCloseTo(0.8)
  })

  it('takes the press on the menu that opened the page for one', () => {
    deck.close()
    pressing(true)
    deck.mount(frames)
    expect(graph.state).toBe('running')
  })
})
