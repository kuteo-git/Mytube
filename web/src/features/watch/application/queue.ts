import { useEffect, useMemo } from 'react'
import { useSearchParams } from 'react-router-dom'
import {
  useChannel,
  useChart,
  useChannelVideos,
  usePlaylist,
  useSaved,
  useTopPlayed,
  useWatchLater,
} from '@/features/catalog/application/queries'
import type { Video } from '@/features/catalog/domain/video'
import type { ExternalVideo } from '@/features/catalog/infrastructure/catalogRepository'
import {
  CHART_KINDS,
  CHART_REGIONS,
  type ChartKind,
  type ChartRegion,
} from '@/features/catalog/domain/chart'
import { CHART_LABEL, REGION_LABEL } from '@/features/catalog/application/chart-labels'
import { mediaURL } from '@/shared/lib/media'
import { useTranslation } from 'react-i18next'

/** A catalog video flattened into a queue row. */
export function fromCatalogVideo(v: Video): QueueItem {
  return {
    id: v.id,
    title: v.title,
    channelId: v.channel.id,
    channelName: v.channel.name,
    thumbnailUrl: mediaURL(v.thumbnailPath) ?? '',
    durationSeconds: v.durationSeconds,
    viewCount: v.viewCount,
    publishedAt: v.publishedAt ?? '',
  }
}

/** A row read off YouTube flattened into a queue row. */
export function fromExternalVideo(v: ExternalVideo, channel?: { id: string; name: string }): QueueItem {
  return {
    id: v.id,
    title: v.title,
    channelId: v.channelId || channel?.id,
    channelName: v.channelName || (channel?.name ?? ''),
    thumbnailUrl: v.thumbnailUrl,
    durationSeconds: v.durationSeconds,
    viewCount: v.viewCount,
    publishedAt: v.publishedAt ?? '',
  }
}

/**
 * The playback queue: an ordered list the watch page is playing through.
 *
 * Carried in the URL rather than in memory, the way youtube.com carries `list`.
 * That is what makes a queue survive a reload, a shared link and the back
 * button — none of which a React state would.
 *
 * Two kinds exist so far, and both reuse the query that already fetched the
 * list, so opening a video from a channel costs no extra request:
 *
 *   ?list=channel:<channelId>&sort=<token>   the channel's videos, in the order
 *                                            the channel page was showing them
 *   ?list=top-played                         the most-watched collection
 *   ?list=playlist:<playlistId>              a playlist, in the playlist's order
 *   ?list=watch-later                        the member's Watch later
 *   ?list=saved                              the member's Saved shelf
 *   ?list=chart:<chart>:<region>             one of YouTube's charts, in rank order
 *
 * With `from=<videoId>`, the row it was opened at: the list plays from there to
 * its end, then the rows above it, so any row pressed plays the whole list.
 *
 * The last two are what makes a playlist a playlist rather than a page of
 * links: opening one of its videos and pressing next has to stay inside the
 * list, or the list was only ever a way of finding something to leave it by.
 */
export const CHANNEL_LIST_PREFIX = 'channel:'
export const TOP_PLAYED_LIST = 'top-played'
export const PLAYLIST_LIST_PREFIX = 'playlist:'
export const WATCH_LATER_LIST = 'watch-later'
export const SAVED_LIST = 'saved'
export const CHART_LIST_PREFIX = 'chart:'
export const KEPT_LIST_PREFIX = 'kept:'
const KEPT_KEY = 'yt-kept-list:'

/** Videos left to play before the next page of a channel is pulled in. */
const QUEUE_PREFETCH_MARGIN = 3

/**
 * One row of the queue. Carries what a row has to render — a queue rail that
 * only knew titles would be a wall of text beside a page made of thumbnails.
 *
 * The two list kinds describe a video differently (a channel listing comes
 * straight from YouTube, the top-played collection from the catalog), so both
 * are flattened into this shape at the edge rather than leaking upward.
 */
export interface QueueItem {
  id: string
  title: string
  /** Its channel and views, for the library to write it by when a speaker is handed it. */
  channelId?: string
  viewCount?: number
  channelName: string
  thumbnailUrl: string
  durationSeconds: number
  /** ISO date, or '' when the source did not give one. */
  publishedAt: string
}

export interface Queue {
  /** Empty when the video was not opened from a list. */
  items: QueueItem[]
  /** Position of the video being watched, or -1 when it is not in the list. */
  currentIndex: number
  next?: QueueItem
  /** Query string to append to a link so the next video keeps the queue. */
  search: string
  /**
   * What is being played through, for the rail's heading — the playlist's name,
   * the channel's, "Watch later". "Playing from queue" is true of every list at
   * once and so tells the viewer nothing about the one they are in.
   */
  label: string
  /** Rows taken away by hand before this list was kept: not to be suggested either. */
  removed: readonly string[]
  /** Its rows are still being read: what follows is not known yet. */
  pending: boolean
}

/**
 * The watch page's query without the second a link named: the list a video
 * was opened from, carried wherever the same sitting is opened again (the
 * miniplayer expanded, the page following a speaker), so up next stays it.
 */
export function listQuery(search: string): string {
  const kept = new URLSearchParams(search)
  kept.delete('t')
  const query = kept.toString()
  return query ? `?${query}` : ''
}

/**
 * A list that exists only on the page that showed it (an agent's answer):
 * kept in this tab under a name made from its contents, so the watch page,
 * a reload and the next video all read the same queue.
 */
export interface KeptList {
  label: string
  items: QueueItem[]
  removed?: string[]
}

/** The list's name, the same for the same list, so keeping it twice keeps it once. */
export function keptListToken(list: KeptList): string {
  let hash = 5381
  for (const ch of list.label + '\n' + list.items.map((i) => i.id).join(',')) {
    hash = (hash * 33 + ch.charCodeAt(0)) >>> 0
  }
  return hash.toString(36)
}

/**
 * Kept lists in this browser, oldest first: the newest few outlive the tab,
 * so the video offered back after a reload still plays through its list.
 */
const KEPT_INDEX_KEY = 'yt-kept-lists'
const KEPT_LISTS_HELD = 30

/** The search that plays through a list kept with `keepList`. */
export const keptSearch = (list: KeptList): string => `?list=${KEPT_LIST_PREFIX}${keptListToken(list)}`

/**
 * Keeps the list in this browser and gives the search that plays through it.
 * `instead` is the search of the list it takes the place of, one drag before.
 */
export function keepList(list: KeptList, instead = ''): string {
  const token = keptListToken(list)
  const replaced = keptTokenOf(instead)
  try {
    const held: string[] = JSON.parse(window.localStorage.getItem(KEPT_INDEX_KEY) ?? '[]')
    if (replaced && replaced !== token) window.localStorage.removeItem(KEPT_KEY + replaced)
    const order = [...held.filter((t) => t !== token && t !== replaced), token]
    for (const old of order.splice(0, Math.max(0, order.length - KEPT_LISTS_HELD))) {
      window.localStorage.removeItem(KEPT_KEY + old)
    }
    window.localStorage.setItem(KEPT_KEY + token, JSON.stringify(list))
    window.localStorage.setItem(KEPT_INDEX_KEY, JSON.stringify(order))
  } catch {
    // Storage refused (a private window): the video still opens, alone.
  }
  return keptSearch(list)
}

/** The kept list a search names, or '' when it names none. */
export function keptTokenOf(search: string): string {
  const list = new URLSearchParams(search).get('list') ?? ''
  return list.startsWith(KEPT_LIST_PREFIX) ? list.slice(KEPT_LIST_PREFIX.length) : ''
}

function readKeptList(token: string): KeptList | undefined {
  try {
    const raw = window.localStorage.getItem(KEPT_KEY + token)
    return raw ? (JSON.parse(raw) as KeptList) : undefined
  } catch {
    return undefined
  }
}

/** Builds the `?list=…` search string for a channel's videos. */
export function channelQueueSearch(channelId: string, sortToken?: string): string {
  const params = new URLSearchParams({ list: CHANNEL_LIST_PREFIX + channelId })
  if (sortToken) params.set('sort', sortToken)
  return `?${params.toString()}`
}

export function topPlayedQueueSearch(): string {
  return `?list=${TOP_PLAYED_LIST}`
}

export function playlistQueueSearch(playlistId: string): string {
  return `?list=${PLAYLIST_LIST_PREFIX}${encodeURIComponent(playlistId)}`
}

export function watchLaterQueueSearch(): string {
  return `?list=${WATCH_LATER_LIST}`
}

export function savedQueueSearch(): string {
  return `?list=${SAVED_LIST}`
}

/** A list's search for a link to one of its rows: played from there, all of it. */
export function openedAt(search: string, videoId: string): string {
  const params = new URLSearchParams(search)
  if (!params.has('list')) return search
  params.set('from', videoId)
  return `?${params.toString()}`
}

/** The list as it plays from the row it was opened at: that row on, then the ones above it. */
export function playedFrom<T extends { id: string }>(items: T[], from: string | null): T[] {
  const at = items.findIndex((it) => it.id === from)
  return at > 0 ? [...items.slice(at), ...items.slice(0, at)] : items
}

export function chartQueueSearch(chart: ChartKind, region: ChartRegion): string {
  return `?${new URLSearchParams({ list: `${CHART_LIST_PREFIX}${chart}:${region}` }).toString()}`
}

/** The chart a `list` value names, or undefined when it names none the gateway has. */
function chartOf(list: string): { chart: ChartKind; region: ChartRegion } | undefined {
  if (!list.startsWith(CHART_LIST_PREFIX)) return undefined
  const [chart, region] = list.slice(CHART_LIST_PREFIX.length).split(':')
  const kind = CHART_KINDS.find((k) => k === chart)
  const where = CHART_REGIONS.find((r) => r === region)
  return kind && where ? { chart: kind, region: where } : undefined
}

export function useQueue(currentVideoId: string | undefined): Queue {
  const { t } = useTranslation()
  const [params] = useSearchParams()
  const list = params.get('list') ?? ''
  const sort = params.get('sort') ?? undefined
  const from = params.get('from')

  const channelId = list.startsWith(CHANNEL_LIST_PREFIX)
    ? list.slice(CHANNEL_LIST_PREFIX.length)
    : undefined
  const playlistId = list.startsWith(PLAYLIST_LIST_PREFIX)
    ? list.slice(PLAYLIST_LIST_PREFIX.length)
    : ''
  const chart = useMemo(() => chartOf(list), [list])
  const kept = useMemo(
    () => (list.startsWith(KEPT_LIST_PREFIX) ? readKeptList(list.slice(KEPT_LIST_PREFIX.length)) : undefined),
    [list],
  )

  // Both hooks are called unconditionally — hooks must be — but each is
  // disabled unless its kind of list is the one in the URL, so only the
  // relevant request runs. The channel query shares its cache key with the
  // channel page, so arriving from there costs nothing.
  const channelQuery = useChannelVideos(channelId, sort)
  const topPlayedQuery = useTopPlayed(50, list === TOP_PLAYED_LIST)
  // A channel listing does not repeat the channel name on every entry, so it
  // comes from the channel itself. Shares its cache key with the channel page.
  const channelQueryInfo = useChannel(channelId)
  const channelName = channelQueryInfo.data?.channel.name ?? ''
  // Both share their cache key with the page the viewer came from, so opening a
  // video out of a playlist costs no extra request — the same arrangement the
  // channel queue already has.
  const playlistQuery = usePlaylist(playlistId)
  const watchLaterQuery = useWatchLater(list === WATCH_LATER_LIST)
  const savedQuery = useSaved(list === SAVED_LIST)
  // Shares its cache key with the charts page, so opening a row costs nothing.
  const chartQuery = useChart(chart?.chart ?? 'top-videos', chart?.region ?? 'vn', Boolean(chart))
  // The playlist's own name, which arrives with its first page.
  const playlistTitle = playlistQuery.data?.pages[0]?.playlist.title ?? ''

  const queue = useMemo(() => {
    let items: QueueItem[] = []
    if (channelId) {
      items =
        channelQuery.data?.pages.flatMap((page) =>
          page.videos.map((v) => fromExternalVideo(v, { id: channelId, name: channelName })),
        ) ?? []
    } else if (playlistId) {
      items =
        playlistQuery.data?.pages.flatMap((page) => page.videos.map(fromCatalogVideo)) ?? []
    } else if (list === WATCH_LATER_LIST) {
      items =
        watchLaterQuery.data?.pages.flatMap((page) => page.videos.map(fromCatalogVideo)) ?? []
    } else if (list === SAVED_LIST) {
      items = savedQuery.data?.pages.flatMap((page) => page.videos.map(fromCatalogVideo)) ?? []
    } else if (chart) {
      items = (chartQuery.data?.entries ?? []).map(({ video }) => fromExternalVideo(video))
    } else if (kept) {
      items = kept.items
    } else if (list === TOP_PLAYED_LIST) {
      items = (topPlayedQuery.data ?? []).map(fromCatalogVideo)
    }

    const read = items
    items = playedFrom(read, from)

    const currentIndex = currentVideoId ? items.findIndex((i) => i.id === currentVideoId) : -1
    // Only a video actually found in the list has a next one. A queue that
    // guessed would send the viewer somewhere unrelated.
    const next = currentIndex >= 0 ? items[currentIndex + 1] : undefined

    const search = list
      ? `?${new URLSearchParams({ list, ...(sort && { sort }), ...(from && { from }) }).toString()}`
      : ''

    let label = ''
    if (channelId) label = channelName
    else if (playlistId) label = playlistTitle
    else if (list === WATCH_LATER_LIST) label = t('queue.watchLater')
    else if (list === SAVED_LIST) label = t('pages.saved.title')
    else if (list === TOP_PLAYED_LIST) label = t('queue.topPlayed')
    else if (kept) label = kept.label
    else if (chart) {
      label = t('charts.queueLabel', {
        chart: t(CHART_LABEL[chart.chart]),
        region: t(REGION_LABEL[chart.region]),
      })
    }

    // How far down what has been read the video is: a row above the one
    // opened is far from its end.
    const readTo = currentVideoId ? read.findIndex((i) => i.id === currentVideoId) : -1
    return { items, currentIndex, next, search, label, removed: kept?.removed ?? [], readTo }
  }, [
    t,
    channelId,
    channelName,
    list,
    playlistId,
    playlistTitle,
    sort,
    from,
    currentVideoId,
    channelQuery.data,
    chart,
    chartQuery.data,
    kept,
    topPlayedQuery.data,
    playlistQuery.data,
    watchLaterQuery.data,
    savedQuery.data,
  ])

  // A channel arrives one page at a time, so playing towards the bottom of the
  // loaded part would otherwise run out of queue — "next" would vanish
  // mid-channel and the rail would look like the channel had ended. Pull the
  // following page while there is still something to play from this one.
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = channelQuery
  const remaining = queue.readTo >= 0 ? queue.items.length - queue.readTo - 1 : -1
  useEffect(() => {
    if (!channelId || remaining < 0 || remaining > QUEUE_PREFETCH_MARGIN) return
    if (!hasNextPage || isFetchingNextPage) return
    void fetchNextPage()
  }, [channelId, remaining, hasNextPage, isFetchingNextPage, fetchNextPage])

  // The household's own lists are read whole, or the rows above the one opened
  // would play before the rest of the list, and a speaker be handed a page.
  const own = playlistId
    ? playlistQuery
    : list === WATCH_LATER_LIST
      ? watchLaterQuery
      : list === SAVED_LIST
        ? savedQuery
        : undefined
  const moreOfOwn = Boolean(own?.hasNextPage) && !own?.isFetchNextPageError
  const readOwn = own?.fetchNextPage
  const readingOwn = own?.isFetchingNextPage
  useEffect(() => {
    if (moreOfOwn && !readingOwn) void readOwn?.()
  }, [moreOfOwn, readingOwn, readOwn])

  const first = own ?? (channelId ? channelQuery : chart ? chartQuery : list === TOP_PLAYED_LIST ? topPlayedQuery : undefined)
  return { ...queue, pending: Boolean(first?.isPending) || moreOfOwn }
}
