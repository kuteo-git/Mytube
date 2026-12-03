import { describe, expect, it } from 'vitest'
import type { Channel } from '@/features/catalog/domain/video'
import { channelsForList, foldForSearch } from './subscription-list'

const channel = (name: string, subscriberCount: number): Channel => ({
  id: name,
  name,
  handle: '',
  avatarPath: '',
  bannerPath: '',
  subscriberCount,
  verified: false,
  subscribed: true,
})

describe('channelsForList', () => {
  const all = [channel('HABU MUSIC', 36_900), channel('Trúc Nhân', 2_000_000), channel('XDA', 823_000)]

  it('puts the largest audience first', () => {
    expect(channelsForList(all, '').map((c) => c.name)).toEqual(['Trúc Nhân', 'XDA', 'HABU MUSIC'])
  })

  it('breaks a tie by name', () => {
    const tied = [channel('b', 10), channel('a', 10)]
    expect(channelsForList(tied, '').map((c) => c.name)).toEqual(['a', 'b'])
  })

  it('finds a Vietnamese name typed without its accents', () => {
    expect(channelsForList(all, 'truc nh').map((c) => c.name)).toEqual(['Trúc Nhân'])
  })

  it('does not reorder the list it was given', () => {
    channelsForList(all, '')
    expect(all[0].name).toBe('HABU MUSIC')
  })
})

describe('foldForSearch', () => {
  it('folds đ, which has no decomposition', () => {
    expect(foldForSearch('Đen Vâu')).toBe('den vau')
  })
})
