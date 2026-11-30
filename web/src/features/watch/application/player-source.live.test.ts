import { describe, expect, it } from 'vitest'

import { availableTiers, openingTier } from './player-source'
import type { StreamSources } from '@/features/catalog/infrastructure/catalogRepository'

/**
 * A broadcast still on air stands alone.
 *
 * HLS describes a finished file, and a broadcast has no end to describe, so
 * nothing sits beneath this tier to fall back to.
 */
const liveOnly: StreamSources = {
  live: { url: '/api/live/abc/master.m3u8', seekable: true },
} as StreamSources

describe('the live tier', () => {
  it('is the only tier offered, even when others are somehow present', () => {
    // The guard has to hold against a server that answers with both. It should
    // not, but "should not" is not a thing the player can rely on.
    const contradictory = {
      ...liveOnly,
      hls: { url: '/api/videos/abc/hls', seekable: true },
    } as StreamSources

    const tiers = availableTiers(contradictory, 'auto')

    expect(tiers.map((t) => t.name)).toEqual(['live'])
  })

  it('is what the player opens on', () => {
    expect(openingTier(availableTiers(liveOnly, 'auto'))?.name).toBe('live')
  })

  it('is not pushed to 1080p by pinning the high rendition', () => {
    // The ladder is YouTube's own, read from the playlist by the player. There
    // is no height to ask the server for here, and inventing one would put a
    // number in a URL that means nothing on this route.
    const tiers = availableTiers(liveOnly, 1080)

    expect(tiers).toHaveLength(1)
    expect(tiers[0].height).toBeUndefined()
  })
})
