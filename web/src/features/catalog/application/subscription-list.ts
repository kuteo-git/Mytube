import { useMemo, useState } from 'react'
import type { Channel } from '@/features/catalog/domain/video'

/**
 * Folds case and Vietnamese diacritics, so "son tung" finds "Sơn Tùng" and
 * "đen" finds "Đen Vâu". `đ` has no decomposition and is mapped by hand.
 */
export function foldForSearch(text: string): string {
  return text
    .normalize('NFD')
    .replace(/\p{M}/gu, '')
    .replace(/đ/g, 'd')
    .replace(/Đ/g, 'D')
    .toLowerCase()
    .trim()
}

/**
 * The subscriptions as the list shows them: the channels whose name matches the
 * query, the largest audience first, ties by name.
 */
export function channelsForList(channels: readonly Channel[], query: string): Channel[] {
  const q = foldForSearch(query)
  return channels
    .filter((c) => q === '' || foldForSearch(c.name).includes(q))
    .sort((a, b) => b.subscriberCount - a.subscriberCount || a.name.localeCompare(b.name))
}

/** The search box's text, and the channels it leaves in the list. */
export function useChannelSearch(channels: readonly Channel[]) {
  const [query, setQuery] = useState('')
  const shown = useMemo(() => channelsForList(channels, query), [channels, query])
  return { query, setQuery, shown }
}
