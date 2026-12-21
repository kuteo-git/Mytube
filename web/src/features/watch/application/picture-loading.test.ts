import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { isPictureLoading, LOADING_SHOW_DELAY_MS, usePictureLoading } from './picture-loading'

const { HAVE_NOTHING, HAVE_METADATA, HAVE_CURRENT_DATA, HAVE_FUTURE_DATA, NETWORK_LOADING, NETWORK_EMPTY } =
  HTMLMediaElement

const state = (over: Partial<Parameters<typeof isPictureLoading>[0]> = {}) => ({
  paused: false,
  ended: false,
  readyState: HAVE_NOTHING,
  error: null,
  networkState: NETWORK_LOADING,
  ...over,
})

describe('isPictureLoading', () => {
  it('is loading while asked to play with nothing to show', () => {
    expect(isPictureLoading(state({ readyState: HAVE_NOTHING }))).toBe(true)
    expect(isPictureLoading(state({ readyState: HAVE_METADATA }))).toBe(true)
    expect(isPictureLoading(state({ readyState: HAVE_CURRENT_DATA }))).toBe(true)
  })

  it('is not loading once the element can go on', () => {
    expect(isPictureLoading(state({ readyState: HAVE_FUTURE_DATA }))).toBe(false)
  })

  it('is not loading while paused, where iOS loads nothing and the play button belongs', () => {
    expect(isPictureLoading(state({ paused: true, readyState: HAVE_METADATA }))).toBe(false)
  })

  it('is not loading after a failure, at the end, or with no source', () => {
    expect(isPictureLoading(state({ error: { code: 4 } as MediaError }))).toBe(false)
    expect(isPictureLoading(state({ ended: true }))).toBe(false)
    expect(isPictureLoading(state({ networkState: NETWORK_EMPTY }))).toBe(false)
  })
})

describe('usePictureLoading', () => {
  let el: HTMLVideoElement
  const set = (over: Partial<Record<'paused' | 'readyState', unknown>>) => {
    for (const [k, v] of Object.entries(over)) Object.defineProperty(el, k, { value: v, configurable: true })
  }

  beforeEach(() => {
    vi.useFakeTimers()
    el = document.createElement('video')
    set({ paused: true, readyState: HAVE_NOTHING })
    Object.defineProperty(el, 'networkState', { value: NETWORK_LOADING, configurable: true })
  })
  afterEach(() => vi.useRealTimers())

  it('shows after a wait that lasts, and hides as soon as it plays', () => {
    const { result } = renderHook(() => usePictureLoading(() => el, 'src'))
    expect(result.current).toBe(false)

    set({ paused: false })
    act(() => void el.dispatchEvent(new Event('play')))
    expect(result.current).toBe(false)
    act(() => void vi.advanceTimersByTime(LOADING_SHOW_DELAY_MS))
    expect(result.current).toBe(true)

    set({ readyState: HAVE_FUTURE_DATA })
    act(() => void el.dispatchEvent(new Event('playing')))
    expect(result.current).toBe(false)
  })

  it('never shows for a wait shorter than the delay', () => {
    const { result } = renderHook(() => usePictureLoading(() => el, 'src'))
    set({ paused: false, readyState: HAVE_METADATA })
    act(() => void el.dispatchEvent(new Event('seeking')))
    set({ readyState: HAVE_FUTURE_DATA })
    act(() => void el.dispatchEvent(new Event('seeked')))
    act(() => void vi.advanceTimersByTime(LOADING_SHOW_DELAY_MS * 2))
    expect(result.current).toBe(false)
  })
})
