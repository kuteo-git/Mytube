import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useClipControls } from './use-clip-controls'

beforeEach(() => vi.useFakeTimers())
afterEach(() => vi.useRealTimers())

const wait = (ms: number) => act(() => vi.advanceTimersByTime(ms))
const controls = (standing = false) => renderHook((props) => useClipControls(props.standing), { initialProps: { standing } })

describe('what lies over a clip', () => {
  it('goes by itself after five seconds', () => {
    const { result } = controls()
    wait(4_900)
    expect(result.current.shown).toBe(true)
    wait(200)
    expect(result.current.shown).toBe(false)
  })

  it('stays five more from the last time any of it was used', () => {
    const { result } = controls()
    wait(4_000)
    act(() => result.current.touched())
    wait(4_000)
    expect(result.current.shown).toBe(true)
    wait(1_100)
    expect(result.current.shown).toBe(false)
  })

  it('does not come back for a press that needed none of it', () => {
    const { result } = controls()
    act(() => result.current.hide())
    act(() => result.current.touched())
    expect(result.current.shown).toBe(false)
  })

  it('stays under a pointer for as long as it is there', () => {
    const { result } = controls()
    act(() => result.current.hold())
    wait(60_000)
    expect(result.current.shown).toBe(true)
    act(() => result.current.hide())
    expect(result.current.shown).toBe(false)
  })

  it('is there over a clip that stands, and goes in its time once it plays', () => {
    const { result, rerender } = controls()
    act(() => result.current.hide())
    rerender({ standing: true })
    expect(result.current.shown).toBe(true)
    wait(60_000)
    expect(result.current.shown).toBe(true)
    act(() => result.current.show())
    rerender({ standing: false })
    wait(4_900)
    expect(result.current.shown).toBe(true)
    wait(200)
    expect(result.current.shown).toBe(false)
  })
})
