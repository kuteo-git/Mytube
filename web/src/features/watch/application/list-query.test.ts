import { beforeEach, describe, expect, it } from 'vitest'
import { keepList, keptTokenOf, listQuery } from './queue'

describe('listQuery', () => {
  it('keeps the list a video was opened from', () => {
    expect(listQuery('?list=kept:abc')).toBe('?list=kept%3Aabc')
    expect(listQuery('list=PL1&channel=UC2')).toBe('?list=PL1&channel=UC2')
  })

  it('leaves behind the second a link named, so reopening does not jump back to it', () => {
    expect(listQuery('?list=PL1&t=90')).toBe('?list=PL1')
    expect(listQuery('?t=90')).toBe('')
  })

  it('is nothing for a video opened alone', () => {
    expect(listQuery('')).toBe('')
  })
})

describe('keepList', () => {
  const list = (n: number) => ({
    label: `answer ${n}`,
    items: [{ id: `v${n}`, title: '', channelName: '', thumbnailUrl: '', durationSeconds: 0, publishedAt: '' }],
  })
  const held = () =>
    Array.from({ length: window.localStorage.length }, (_, i) => window.localStorage.key(i) ?? '').filter((k) =>
      k.startsWith('yt-kept-list:'),
    )

  beforeEach(() => window.localStorage.clear())

  it('holds the newest thirty and lets the oldest go', () => {
    const first = keepList(list(0))
    for (let n = 1; n <= 30; n++) keepList(list(n))
    expect(held()).toHaveLength(30)
    const token = new URLSearchParams(first).get('list')?.replace('kept:', '')
    expect(window.localStorage.getItem(`yt-kept-list:${token}`)).toBeNull()
  })

  it('keeping the same list again keeps it once, as the newest', () => {
    const first = keepList(list(0))
    for (let n = 1; n <= 29; n++) keepList(list(n))
    keepList(list(0))
    keepList(list(30))
    const token = new URLSearchParams(first).get('list')?.replace('kept:', '')
    expect(window.localStorage.getItem(`yt-kept-list:${token}`)).not.toBeNull()
    expect(held()).toHaveLength(30)
  })

  it('takes the place of the list one drag before, so dragging does not push others out', () => {
    keepList(list(0))
    const first = keepList(list(1))
    keepList(list(2), first)
    expect(held()).toHaveLength(2)
    expect(window.localStorage.getItem(`yt-kept-list:${keptTokenOf(first)}`)).toBeNull()
  })
})
