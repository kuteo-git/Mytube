import { describe, expect, it } from 'vitest'

import { rankMove } from '@/features/catalog/domain/chart'

// Read off the running gateway's top-videos?region=vn, where the old third is
// now first and a row with previousRank 0 is new this week.
describe('where a chart row stood before', () => {
  it('climbed when it stood lower', () => {
    expect(rankMove(1, 3, true)).toEqual({ kind: 'up', places: 2 })
  })

  it('fell when it stood higher', () => {
    expect(rankMove(3, 1, true)).toEqual({ kind: 'down', places: 2 })
  })

  it('held when it stood in the same place', () => {
    expect(rankMove(2, 2, true)).toEqual({ kind: 'same' })
  })

  it('is new when it was not on the previous order', () => {
    expect(rankMove(5, 0, true)).toEqual({ kind: 'new' })
  })

  it('has not moved at all when there is no previous order to compare with', () => {
    expect(rankMove(5, 0, false)).toEqual({ kind: 'untracked' })
    expect(rankMove(1, 3, false)).toEqual({ kind: 'untracked' })
  })
})
