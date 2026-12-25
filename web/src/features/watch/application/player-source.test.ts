import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import {
  DEFAULT_LIVE_HEIGHT,
  PINNED_HEIGHT,
  availableTiers,
  cappedHLSURL,
  openingTier,
  tierLabel,
} from './player-source'

/**
 * The source decisions, asked directly.
 *
 * Until now the only way to ask any of this was to render a watch page against
 * a mocked repository and read the answer off a `<video>` element — about a
 * second per question, and every question mixed up with autoplay, narration and
 * the audio graph. The five files of tier tests in this directory are all that
 * shape. These take a millisecond and say what they mean.
 */

/** A desktop: MediaSource, no native HLS. jsdom claims to be a Safari otherwise. */
function asDesktop() {
  Object.defineProperty(window.navigator, 'vendor', { configurable: true, get: () => 'Google Inc.' })
  Object.defineProperty(window.navigator, 'userAgent', {
    configurable: true,
    get: () => 'Mozilla/5.0 Chrome/140.0.0.0',
  })
  ;(window as unknown as Record<string, unknown>).MediaSource = function () {}
}

/** A browser with neither path — no native HLS and no MediaSource. */
function asAncientBrowser() {
  Object.defineProperty(window.navigator, 'vendor', { configurable: true, get: () => 'Google Inc.' })
  Object.defineProperty(window.navigator, 'userAgent', {
    configurable: true,
    get: () => 'Mozilla/5.0 Chrome/40.0.0.0',
  })
  delete (window as unknown as Record<string, unknown>).MediaSource
  delete (window as unknown as Record<string, unknown>).ManagedMediaSource
}

const hls = { url: '/api/videos/a/hls/master.m3u8', height: 720, seekable: true }

beforeEach(asDesktop)
afterEach(() => {
  delete (window as unknown as Record<string, unknown>).MediaSource
})

describe('availableTiers', () => {
  it('offers HLS', () => {
    expect(availableTiers({ hls }, 'auto').map((t) => t.name)).toEqual(['hls'])
  })

  it('ignores a file on disk even when the server still offers one', () => {
    const local = { url: '/media/a/1080p.mp4', seekable: true }
    expect(availableTiers({ hls, local } as never, 'auto').map((t) => t.name)).toEqual(['hls'])
  })

  /** What the gateway answers for a downloaded video: the file, and nothing beside it. */
  it('plays the file on disk when it is the only source', () => {
    const local = { url: '/media/KIvToUOc2Tc/1080p.mp4', mimeType: 'video/mp4', seekable: true }
    expect(openingTier(availableTiers({ local }, 'auto', 720))).toEqual({ name: 'local', url: local.url })
  })

  it('does not call a file on disk live', () => {
    expect(tierLabel({ name: 'local', url: '/media/a/1080p.mp4' })).toBe('')
  })

  it('is empty when the answer carries nothing', () => {
    expect(availableTiers(undefined, 'auto')).toEqual([])
    expect(availableTiers({}, 'auto')).toEqual([])
  })

  /**
   * The muxed stream is no longer a tier at all, so a server still offering one
   * changes nothing here. That is what lets the offsets, marks and handover
   * timing go — a tier that cannot seek is the only reason any of it existed.
   */
  it('ignores a muxed stream even when the server still offers one', () => {
    const tiers = availableTiers(
      { hls, remux: { url: '/api/videos/a/remux', height: 720, seekable: false } },
      'auto',
    )
    expect(tiers.map((t) => t.name)).toEqual(['hls'])
  })

  /**
   * A browser that can play neither gets no tier — the same answer §4 already
   * gives when upstream has nothing playable. Offering an unseekable stream to
   * reach it would bring back every mechanism this change removes.
   */
  it('offers nothing to a browser that can play neither', () => {
    asAncientBrowser()
    expect(availableTiers({ hls }, 'auto')).toEqual([])
  })

  it('asks for the high rendition only when it was pinned', () => {
    expect(availableTiers({ hls }, 'auto')[0].height).toBe(DEFAULT_LIVE_HEIGHT)
    expect(availableTiers({ hls }, 1080)[0].height).toBe(PINNED_HEIGHT)
  })
})

describe('openingTier', () => {
  it('opens on HLS', () => {
    expect(openingTier(availableTiers({ hls }, 'auto'))?.name).toBe('hls')
  })

  it('opens on nothing when there is nothing', () => {
    expect(openingTier([])).toBeUndefined()
  })
})

describe('tierLabel', () => {
  it('says the height, and says when the picture is coming off the network', () => {
    expect(tierLabel({ name: 'hls', url: '', height: 720 })).toBe('720p live')
    expect(tierLabel({ name: 'hls', url: '', height: 1080 })).toBe('1080p live')
    expect(tierLabel(undefined)).toBe('')
  })

  it('prefers the rung the player reports over the one the ladder started on', () => {
    expect(tierLabel({ name: 'hls', url: '', height: 1080 }, 360)).toBe('360p live')
  })
})

describe('the ceiling a device is given', () => {
  const hls = { url: '/api/videos/abc/hls/master.m3u8', height: 720, seekable: true }

  it('travels on the URL, because on an iPhone it cannot travel anywhere else', () => {
    // Native HLS gives a page no way to pin or limit a level — Safari picks from
    // whatever ladder it is handed. So the rungs above the cap must simply not
    // be written into the master playlist, and the only way to say so is here.
    const [tier] = availableTiers({ hls }, 'auto', 720)
    expect(tier.url).toBe('/api/videos/abc/hls/master.m3u8?max=720')
  })

  it('is absent on a desktop', () => {
    const [tier] = availableTiers({ hls }, 'auto')
    expect(tier.url).toBe('/api/videos/abc/hls/master.m3u8')
  })

  it('appends rather than assuming there is no query yet', () => {
    expect(cappedHLSURL('/hls/master.m3u8?v=2', 720)).toBe('/hls/master.m3u8?v=2&max=720')
  })
})
