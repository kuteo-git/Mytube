import type { StreamSources } from '@/features/catalog/infrastructure/catalogRepository'
import { labelForHeight, type QualityChoice } from '@/features/watch/application/autoplay'
import { shouldUseHLS } from '@/features/watch/application/hls-source'

/**
 * Which source the player should be on, decided without React and without an
 * element.
 *
 * ## Why this is its own file
 *
 * These decisions — what is available, what to open on, what to call it — lived
 * inside a 4000-line component among 136 hooks, and were reachable only by
 * rendering a whole watch page with a mocked repository. They are pure
 * functions of a server answer and a preference, and every question worth
 * asking about them can be asked in a line.
 *
 * ## Every tier here can seek
 *
 * That is the point of the file, and of the change that produced it. The muxed
 * stream could not: it is fMP4 down a pipe with no index, so "seek" meant
 * reopening the stream at a mark, which meant knowing where the mark really
 * landed, which meant a keyframe probe, an offset carried through every
 * position calculation, a lead measured from a moving playhead, a handover
 * timed to the second, and a reopen budget for when it arrived late. Roughly a
 * thousand lines, all of it in service of one missing index.
 *
 * HLS has an index — a media playlist *is* one — so the browser seeks by
 * itself, and all of that goes. What is left is: pick the source.
 *
 * ## The muxed tier is not offered
 *
 * Every browser this is built for (CLAUDE.md §2 — phone browsers and desktop)
 * plays HLS: natively on Safari and iOS, through hls.js anywhere with
 * MediaSource. And measured 2026-08-20 on iOS 18.7, the mux never worked there
 * at all — it reached `play()` and produced no picture.
 *
 * A browser with neither is given no tier and no error, which is the answer §4
 * already gives when upstream has nothing playable. Offering a stream that
 * cannot be seeked would bring the whole apparatus above back for a browser
 * nobody here owns.
 */

/**
 * `film` is a film from the household's Plex, played through hls.js everywhere;
 * `local` is a downloaded file, an ordinary seekable mp4.
 */
export type TierName = 'hls' | 'live' | 'film' | 'local'

export interface Tier {
  name: TierName
  url: string
  height?: number
}

/**
 * The rendition HLS is built from unless asked otherwise. A copy of ingest's
 * `LIVE_HEIGHT`.
 */
export const DEFAULT_LIVE_HEIGHT = 720

/** The rendition a viewer gets by asking for the high one. */
export const PINNED_HEIGHT = 1080

/** Everything that can play right now. */
export function availableTiers(
  sources: StreamSources | undefined,
  choice: QualityChoice,
  /**
   * The tallest rung this device should be offered, or undefined for no cap.
   *
   * A phone's ceiling (CLAUDE.md §4: an iPhone 16e is 2532x1170, so 720p already
   * exceeds its long edge). Passed in rather than read here so this file stays a
   * pure function of a server answer and two preferences.
   */
  maxHeight?: number,
): Tier[] {
  if (!sources) return []
  const tiers: Tier[] = []

  // A broadcast still on air is exclusive and is checked first.
  //
  // HLS describes a finished file, and a live video publishes none — measured,
  // all seven of its formats are m3u8_native and not one is a plain https file
  // — so there is nothing beneath this tier to fall back to.
  if (sources.live) {
    return [{ name: 'live', url: sources.live.url }]
  }

  // Offered only where the browser can actually play it. `shouldUseHLS` reads
  // the engine rather than `canPlayType`, which answers "maybe" both on the
  // browser that plays a playlist and on the one that refuses it.
  if (sources.hls && shouldUseHLS()) {
    tiers.push({
      name: 'hls',
      // The device ceiling travels on the URL, because on an iPhone it cannot
      // travel anywhere else: HLS plays natively there and a page has no way to
      // limit a level, so the rungs above the cap must simply not be written
      // into the master playlist.
      url: cappedHLSURL(sources.hls.url, maxHeight),
      // What the viewer pinned, or the server's own height under Auto. Under
      // Auto this is only a starting point: the ladder is real, so hls.js moves
      // between its rungs on its own and what is on screen is reported by
      // `LEVEL_SWITCHED` rather than predicted here.
      height: typeof choice === 'number' ? choice : (sources.hls.height ?? DEFAULT_LIVE_HEIGHT),
    })
  }

  // The gateway answers a downloaded video with its file and nothing beside it,
  // so without this the video has no source at all.
  if (tiers.length === 0 && sources.local) {
    tiers.push({ name: 'local', url: sources.local.url })
  }

  return tiers
}

/** What to open on: the first tier available. */
export function openingTier(tiers: Tier[]): Tier | undefined {
  return tiers[0]
}

/**
 * The master playlist URL with the device ceiling on it.
 *
 * `?max=720`, read by ingest when it writes the master. Exported so the one
 * place that builds it is testable without a player.
 */
export function cappedHLSURL(url: string, maxHeight?: number): string {
  if (!maxHeight) return url
  return url + (url.includes('?') ? '&' : '?') + `max=${maxHeight}`
}

/**
 * What to call the tier on screen.
 *
 * The height, because that is the question a viewer is asking. "Live" marks the
 * one being streamed from upstream — the picture can stop if the network does,
 * and that is worth knowing.
 */
export function tierLabel(tier: Tier | undefined, playingHeight?: number): string {
  if (!tier) return ''
  // The rung hls.js reports wins over anything this can work out for itself.
  // Under Auto the tier's own height is where the ladder *started*, not where
  // the player has moved to — so on a connection that dipped, this badge said
  // "1080p live" over a 360p picture. Worse than saying nothing: the badge
  // exists precisely so a viewer can tell a soft picture that will improve from
  // one that is broken.
  // A film's quality is in its menu; a letterboxed film's height (534p) says nothing.
  // A downloaded file is not live, and its answer carries no height.
  if (tier.name === 'film' || tier.name === 'local') return ''
  return `${labelForHeight(playingHeight ?? tier.height ?? DEFAULT_LIVE_HEIGHT)} live`
}
