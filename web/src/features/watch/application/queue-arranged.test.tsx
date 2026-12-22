import { act, renderHook } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { QueueItem } from './queue'
import { useArrangedQueue } from './up-next-edit'

const item = (id: string): QueueItem => ({
  id,
  title: `Title ${id}`,
  channelName: 'X',
  thumbnailUrl: '',
  durationSeconds: 60,
  publishedAt: '',
})
const ids = (list: { id: string }[]) => list.map((v) => v.id)
const agentList = { items: ['a', 'b', 'c', 'd'].map(item), search: '?list=kept%3A1k2', label: 'Nhạc Sơn Tùng' }

function arrange(current = 'b', queue = agentList) {
  return renderHook(({ current, queue }) => useArrangedQueue(queue, current), { initialProps: { current, queue } })
}

describe('a list played through, arranged by hand', () => {
  it('is the list as it came until somebody touches it', () => {
    const { result } = arrange()
    expect(ids(result.current.items)).toEqual(['a', 'b', 'c', 'd'])
    expect(result.current.currentIndex).toBe(1)
    expect(result.current.next?.id).toBe('c')
    expect(result.current.edited).toBeUndefined()
  })

  it('plays a row dragged after the one playing next, and keeps the list under its own name', () => {
    const { result } = arrange()
    act(() => result.current.move(3, 2))
    expect(ids(result.current.items)).toEqual(['a', 'b', 'd', 'c'])
    expect(result.current.next?.id).toBe('d')
    expect(result.current.edited?.label).toBe('Nhạc Sơn Tùng')
    expect(ids(result.current.edited!.items)).toEqual(['a', 'b', 'd', 'c'])
  })

  it('never plays a removed row, and never removes the one playing', () => {
    const { result } = arrange()
    act(() => result.current.remove(2))
    expect(ids(result.current.items)).toEqual(['a', 'b', 'd'])
    expect(result.current.next?.id).toBe('d')
    act(() => result.current.remove(1))
    expect(ids(result.current.items)).toEqual(['a', 'b', 'd'])
  })

  it('forgets the arrangement once another list is opened', () => {
    const { result, rerender } = arrange()
    act(() => result.current.remove(3))
    rerender({ current: 'b', queue: { ...agentList, search: '?list=kept%3Aother' } })
    expect(ids(result.current.items)).toEqual(['a', 'b', 'c', 'd'])
    expect(result.current.edited).toBeUndefined()
  })
})
