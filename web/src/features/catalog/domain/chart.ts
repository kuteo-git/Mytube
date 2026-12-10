import type { ExternalVideo } from '@/features/catalog/infrastructure/catalogRepository'

/** One of YouTube's music charts, as the gateway names it, in the order the page shows them. */
export const CHART_KINDS = ['top-videos', 'daily-videos', 'top-songs'] as const
export type ChartKind = (typeof CHART_KINDS)[number]

/** Whose chart: the household's country, everyone's, or one more country's. */
export const CHART_REGIONS = ['vn', 'global', 'us'] as const
export type ChartRegion = (typeof CHART_REGIONS)[number]

export interface ChartEntry {
  rank: number
  /** Where the row stood on the previous order; 0 when it was not on it. */
  previousRank: number
  video: ExternalVideo
}

export interface Chart {
  chart: ChartKind
  region: ChartRegion
  title: string
  /** ISO 8601: when the gateway last confirmed this order with YouTube. */
  checkedAt: string
  /** Whether the gateway has an earlier order to compare with at all. */
  hasPrevious: boolean
  entries: ChartEntry[]
}

/**
 * Where a row stood before, as something the page can draw.
 *
 * A union rather than a signed number: "new on the chart" and "nothing to
 * compare with" are not distances, and a zero would have to mean one of them.
 */
export type RankMove =
  | { kind: 'up'; places: number }
  | { kind: 'down'; places: number }
  | { kind: 'same' }
  | { kind: 'new' }
  | { kind: 'untracked' }

/**
 * The movement of one row, decided once.
 *
 * The same rule as the phone's `rankMove`: a chart the gateway has seen only
 * once has nothing to compare with, so every row there is untracked rather
 * than new.
 */
export function rankMove(rank: number, previousRank: number, hasPrevious: boolean): RankMove {
  if (!hasPrevious) return { kind: 'untracked' }
  if (previousRank <= 0) return { kind: 'new' }
  if (previousRank > rank) return { kind: 'up', places: previousRank - rank }
  if (previousRank < rank) return { kind: 'down', places: rank - previousRank }
  return { kind: 'same' }
}
