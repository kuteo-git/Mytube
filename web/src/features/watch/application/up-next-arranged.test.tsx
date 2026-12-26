import { act, renderHook } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { Video } from '@/features/catalog/domain/video'
import { useArrangedUpNext } from './up-next-edit'

const video = (id: string) =>
  ({
    id,
    title: `Title ${id}`,
    channel: { id: 'x', name: 'X' },
    thumbnailPath: '',
    durationSeconds: 60,
    viewCount: 0,
    publishedAt: '',
    addedAt: '2020-01-01T00:00:00Z',
  }) as unknown as Video

const lists: Record<string, string[]> = { '': ['a', 'b', 'c'], x: ['x1', 'x2'] }
vi.mock('@/features/catalog/application/queries', () => ({
  useUpNext: (_id: string, channel?: string) => ({ data: (lists[channel ?? ''] ?? []).map(video), isPending: false }),
}))

const ids = (list: { id: string }[]) => list.map((v) => v.id)

function arrange(current = 'first', channel?: string) {
  return renderHook(({ current, channel }) => useArrangedUpNext(video(current), channel, new Set<string>(), new Set<string>()), {
    initialProps: { current, channel },
  })
}

describe('up next arranged by hand', () => {
  it('is the suggestions as they come until somebody touches it', () => {
    const { result } = arrange()
    expect(ids(result.current.shown)).toEqual(['a', 'b', 'c'])
    expect(result.current.edited).toBeUndefined()
  })

  it('plays a dragged row next, then the rest as arranged, as one list', () => {
    const { result } = arrange()
    act(() => result.current.move(2, 0))
    expect(ids(result.current.shown)).toEqual(['c', 'a', 'b'])
    expect(result.current.edited?.next.id).toBe('c')
    expect(ids(result.current.edited!.list.items)).toEqual(['first', 'c', 'a', 'b'])
  })

  it('never offers a removed row', () => {
    const { result } = arrange()
    act(() => result.current.remove(0))
    expect(ids(result.current.shown)).toEqual(['b', 'c'])
    expect(result.current.edited?.next.id).toBe('b')
  })

  it("keeps each chip's arrangement through switching", () => {
    const { result, rerender } = arrange()
    act(() => result.current.move(1, 0))
    rerender({ current: 'first', channel: 'x' })
    expect(ids(result.current.shown)).toEqual(['x1', 'x2'])
    expect(result.current.edited).toBeUndefined()
    rerender({ current: 'first', channel: undefined })
    expect(ids(result.current.shown)).toEqual(['b', 'a', 'c'])
  })

  it('starts another video with nothing arranged', () => {
    const { result, rerender } = arrange()
    act(() => result.current.remove(0))
    rerender({ current: 'second', channel: undefined })
    expect(ids(result.current.shown)).toEqual(['a', 'b', 'c'])
    expect(result.current.edited).toBeUndefined()
  })

  it('never suggests a row of the list being played through', () => {
    const { result } = renderHook(() =>
      useArrangedUpNext(video('first'), undefined, new Set<string>(), new Set(['b'])),
    )
    expect(ids(result.current.shown)).toEqual(['a', 'c'])
  })
})
