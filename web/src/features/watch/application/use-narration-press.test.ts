import { act, renderHook } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { useNarrationPress } from './use-narration-press'

describe('useNarrationPress', () => {
  it('starts with nothing pressed', () => {
    const { result } = renderHook(() => useNarrationPress('a'))
    expect(result.current[0]).toBe('none')
  })

  it('remembers a press for the video it was made on', () => {
    const { result } = renderHook(() => useNarrationPress('a'))
    act(() => result.current[1]('on'))
    expect(result.current[0]).toBe('on')
  })

  it('forgets a press on moving to another video', () => {
    const { result, rerender } = renderHook(({ id }) => useNarrationPress(id), {
      initialProps: { id: 'a' },
    })
    act(() => result.current[1]('on'))

    rerender({ id: 'b' })
    expect(result.current[0]).toBe('none')
  })

  it('does not bring a press back when the first video is reopened', () => {
    const { result, rerender } = renderHook(({ id }) => useNarrationPress(id), {
      initialProps: { id: 'a' },
    })
    act(() => result.current[1]('off'))
    rerender({ id: 'b' })
    rerender({ id: 'a' })

    expect(result.current[0]).toBe('none')
  })

  it('files a press under the video showing when it is made', () => {
    const { result, rerender } = renderHook(({ id }) => useNarrationPress(id), {
      initialProps: { id: 'a' },
    })
    rerender({ id: 'b' })
    act(() => result.current[1]('on'))

    expect(result.current[0]).toBe('on')
  })
})
