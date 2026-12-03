import { describe, expect, it } from 'vitest'
import { castBarBottomOffset } from './mini-bar-offset'

describe('castBarBottomOffset', () => {
  it('lifts the bar above the reserved bottom chrome on a phone', () => {
    // The tab bar / full-width miniplayer bar span the width, so the centred
    // bar clears them.
    expect(castBarBottomOffset(true, 120)).toBe(128)
    expect(castBarBottomOffset(true, undefined)).toBe(8)
  })

  it('keeps the bar at the bottom on a wide screen', () => {
    // The regression: casting pauses the video into a corner miniplayer, which
    // reserves its own height at the foot of the page. That reserve must not
    // lift the horizontally-centred cast bar into the middle of the page — the
    // corner window is off to the side and does not sit under the bar.
    expect(castBarBottomOffset(false, 262)).toBe(8)
    expect(castBarBottomOffset(false, undefined)).toBe(8)
  })
})
