import type { ChartKind, ChartRegion } from '@/features/catalog/domain/chart'

/**
 * What each chart and country is called on screen, as translation keys.
 *
 * Not the gateway's title ("Top 100 Songs Vietnam"): that is YouTube's English
 * name for a playlist, and the page is read in two languages.
 */
export const CHART_LABEL = {
  'top-videos': 'charts.topVideos',
  'daily-videos': 'charts.daily',
  'top-songs': 'charts.topSongs',
} as const satisfies Record<ChartKind, `charts.${string}`>

export const REGION_LABEL = {
  vn: 'charts.vn',
  global: 'charts.global',
  us: 'charts.us',
} as const satisfies Record<ChartRegion, `charts.${string}`>
