import { act, renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, it } from 'vitest'
import { ALL_CATEGORY, MISSED_CATEGORY } from '@/features/catalog/ui/ChipBar'
import { chipFromSearch, searchForChip, useRememberedChip } from './home-chip'

// The chip lived in `useState`, so a refresh put Home back to All — reported
// as: pick Missed, reload, and the row has moved back to All. The URL is the
// only place a selection can survive a reload, and the round trip below is the
// property that was missing.
describe('the chip a Home URL names', () => {
  it('is the remembered chip when the address says nothing', () => {
    // Home reached through a bare `/` (the logo, the Home link, a new tab)
    // used to fall back to All whatever was picked last.
    expect(chipFromSearch(new URLSearchParams(''), undefined, MISSED_CATEGORY)).toBe(MISSED_CATEGORY)
  })

  it('lets the address win over what was remembered', () => {
    // A shared link or a history entry names its own chip.
    expect(chipFromSearch(new URLSearchParams('chip=Live'), undefined, MISSED_CATEGORY)).toBe('Live')
  })

  it('survives the round trip for every chip', () => {
    // Picking a chip also remembers it, so All, written as no parameter at
    // all, reads back through what was remembered.
    for (const chip of [ALL_CATEGORY, MISSED_CATEGORY, 'Live', 'Science & Technology', 'Âm nhạc']) {
      const search = searchForChip(new URLSearchParams(''), chip)
      expect(chipFromSearch(search, undefined, chip), chip).toBe(chip)
    }
  })

  it('keeps All out of the address rather than writing it down', () => {
    // A default spelled out is a URL that cannot be shortened and a history
    // entry that differs from the one a fresh visit produces.
    expect(searchForChip(new URLSearchParams(''), ALL_CATEGORY).toString()).toBe('')
  })

  it('leaves other parameters alone', () => {
    const before = new URLSearchParams('utm=x&chip=Live')
    const after = searchForChip(before, 'Missed')
    expect(after.get('utm')).toBe('x')
    expect(after.get('chip')).toBe('Missed')
    // And the input is not mutated, or a caller reading it again gets the
    // answer to a question it has not asked yet.
    expect(before.get('chip')).toBe('Live')
  })

  it('lets a topic route win over the address', () => {
    // /topic/Music is a real route the sidebar and the search box link to, and
    // it names the selection on its own. A stale `?chip=` must not fight it.
    expect(chipFromSearch(new URLSearchParams('chip=Live'), 'Music', MISSED_CATEGORY)).toBe('Music')
  })
})

describe('the chip Home remembers', () => {
  beforeEach(() => localStorage.clear())

  it('is All before anything was picked', () => {
    const { result } = renderHook(() => useRememberedChip())
    expect(result.current[0]).toBe(ALL_CATEGORY)
  })

  it('outlives the page: a fresh mount reads what was picked last', () => {
    const first = renderHook(() => useRememberedChip())
    act(() => first.result.current[1](MISSED_CATEGORY))
    expect(first.result.current[0]).toBe(MISSED_CATEGORY)
    first.unmount()
    const again = renderHook(() => useRememberedChip())
    expect(again.result.current[0]).toBe(MISSED_CATEGORY)
  })

  it('remembers All too, so picking it is not undone by the last choice', () => {
    const { result } = renderHook(() => useRememberedChip())
    act(() => result.current[1](MISSED_CATEGORY))
    act(() => result.current[1](ALL_CATEGORY))
    expect(result.current[0]).toBe(ALL_CATEGORY)
  })
})
