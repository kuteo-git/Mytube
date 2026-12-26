import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderHook, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'

import {
  chartQueueSearch,
  keepList,
  openedAt,
  savedQueueSearch,
  playlistQueueSearch,
  useQueue,
  watchLaterQueueSearch,
} from '@/features/watch/application/queue'
import type { Video } from '@/features/catalog/domain/video'

function video(id: string, title: string): Video {
  return {
    id,
    title,
    channel: {
      id: 'UCc',
      name: 'A channel',
      handle: '',
      avatarPath: '',
      bannerPath: '',
      subscriberCount: 0,
      verified: false,
      subscribed: false,
    },
    durationSeconds: 10,
    viewCount: 0,
    publishedAt: '2026-01-01T00:00:00Z',
    addedAt: '2026-01-01T00:00:00Z',
    thumbnailPath: '',
    description: '',
    hashtags: [],
    topics: [],
    mediaState: 'READY',
    mediaPath: '',
    sizeBytes: 0,
    pinned: false,
    sourceUrl: '',
    likeCount: 0,
    subtitles: [],
  }
}

const playlistPage = {
  playlist: {
    id: 'pl_1',
    title: 'Luke Music',
    description: '',
    itemCount: 3,
    updatedAt: '',
    itemsSynced: true,
    unavailable: false,
    thumbnails: [],
  },
  videos: [video('a', 'One'), video('b', 'Two'), video('c', 'Three')],
}

vi.mock('@/features/catalog/infrastructure/catalogRepository', () => ({
  httpCatalogRepository: {
    getPlaylist: vi.fn(async () => playlistPage),
    listWatchLater: vi.fn(async () => ({
      videos: [video('x', 'Later one'), video('y', 'Later two')],
    })),
    listChannelVideos: vi.fn(async () => ({ videos: [] })),
    listPinned: vi.fn(async (token?: string) =>
      token ? { videos: [video('s3', 'Third'), video('s4', 'Fourth')] } : { videos: [video('s1', 'First'), video('s2', 'Second')], nextPageToken: 'p2' },
    ),
    getChannel: vi.fn(async () => ({ channel: {}, videoCount: 0 })),
    listTopPlayed: vi.fn(async () => []),
    getChart: vi.fn(async (chart: string, region: string) => ({
      chart,
      region,
      title: 'Top 100 Songs Vietnam',
      checkedAt: '2026-12-10T04:19:32Z',
      hasPrevious: false,
      entries: ['a', 'b', 'c'].map((id, i) => ({
        rank: i + 1,
        previousRank: 0,
        video: {
          id,
          title: `Song ${id}`,
          channelName: 'Artist',
          durationSeconds: 200,
          viewCount: 0,
          thumbnailUrl: `https://i.ytimg.com/vi/${id}/hqdefault.jpg`,
          sourceUrl: `https://www.youtube.com/watch?v=${id}`,
          inLibrary: false,
        },
      })),
    })),
  },
}))

function renderQueue(search: string, videoId: string) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return renderHook(() => useQueue(videoId), {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={[`/watch/${videoId}${search}`]}>{children}</MemoryRouter>
      </QueryClientProvider>
    ),
  })
}

// A playlist that cannot be played through is only a way of finding something
// to leave it by: next has to be the next entry, not a recommendation.
describe('playing through a playlist', () => {
  it('makes the next entry the next video', async () => {
    const { result } = renderQueue(playlistQueueSearch('pl_1'), 'b')

    await waitFor(() => expect(result.current.items).toHaveLength(3))
    expect(result.current.currentIndex).toBe(1)
    expect(result.current.next?.id).toBe('c')
    // And the link the rail builds keeps the list, or the queue would end after
    // one hop.
    expect(result.current.search).toBe('?list=playlist%3Apl_1')
  })

  it('names the playlist rather than saying "queue"', async () => {
    const { result } = renderQueue(playlistQueueSearch('pl_1'), 'a')
    await waitFor(() => expect(result.current.label).toBe('Luke Music'))
  })

  it('has no next after the last entry', async () => {
    const { result } = renderQueue(playlistQueueSearch('pl_1'), 'c')
    await waitFor(() => expect(result.current.items).toHaveLength(3))
    expect(result.current.next).toBeUndefined()
  })
})

// A chart is played through in rank order, as the phone does with its rest of
// the chart as up next.
describe('playing through a chart', () => {
  it('makes the next rank the next video and keeps the chart in the link', async () => {
    const { result } = renderQueue(chartQueueSearch('top-songs', 'vn'), 'b')

    await waitFor(() => expect(result.current.items).toHaveLength(3))
    expect(result.current.currentIndex).toBe(1)
    expect(result.current.next?.id).toBe('c')
    expect(result.current.search).toBe('?list=chart%3Atop-songs%3Avn')
  })

  it('plays the United States chart too', async () => {
    const { result } = renderQueue(chartQueueSearch('top-videos', 'us'), 'a')
    await waitFor(() => expect(result.current.items).toHaveLength(3))
    expect(result.current.next?.id).toBe('b')
    expect(result.current.label).toBe('Top videos · United States')
  })

  it("names the chart and its country in the reader's language", async () => {
    const { result } = renderQueue(chartQueueSearch('top-songs', 'vn'), 'a')
    await waitFor(() => expect(result.current.label).toBe('Top songs · Vietnam'))
  })

  it('is no queue at all for a chart the gateway does not have', async () => {
    const { result } = renderQueue('?list=chart%3Atop-artists%3Avn', 'a')
    expect(result.current.items).toHaveLength(0)
    expect(result.current.label).toBe('')
  })

  it('is no queue at all for a country the gateway does not have', async () => {
    const { result } = renderQueue('?list=chart%3Atop-songs%3Akr', 'a')
    expect(result.current.items).toHaveLength(0)
    expect(result.current.label).toBe('')
  })
})

// Watch later is a list like any other, and was the one that behaved like a
// page of unrelated links.
describe('playing through Watch later', () => {
  it('plays the list in order', async () => {
    const { result } = renderQueue(watchLaterQueueSearch(), 'x')

    await waitFor(() => expect(result.current.items).toHaveLength(2))
    expect(result.current.next?.id).toBe('y')
    expect(result.current.label).toBe('Watch later')
  })
})

// A video opened on its own still has no queue, which is what keeps the
// recommendation rail on the pages that want it.
describe('a video opened on its own', () => {
  it('has no queue at all', async () => {
    const { result } = renderQueue('', 'a')
    expect(result.current.items).toHaveLength(0)
    expect(result.current.next).toBeUndefined()
    expect(result.current.search).toBe('')
  })
})

describe("a list kept in this tab (an agent answer's videos)", () => {
  const item = (id: string) => ({
    id,
    title: id,
    channelName: 'J97',
    thumbnailUrl: '',
    durationSeconds: 200,
    publishedAt: '',
  })
  const list = { label: 'nhạc J97 hay nhất', items: [item('one'), item('two'), item('three')] }

  it("plays through in the answer's order, named by its question", () => {
    const search = keepList(list)
    const { result } = renderQueue(search, 'one')
    expect(result.current.label).toBe('nhạc J97 hay nhất')
    expect(result.current.currentIndex).toBe(0)
    expect(result.current.next?.id).toBe('two')
    expect(result.current.search).toBe(search.replace(':', '%3A'))
  })

  it('is the same name for the same list, so keeping it again changes nothing', () => {
    expect(keepList(list)).toBe(keepList({ ...list, items: [...list.items] }))
    expect(keepList(list)).not.toBe(keepList({ ...list, items: list.items.slice(0, 2) }))
  })

  it('is no queue once this tab has forgotten it', () => {
    const { result } = renderQueue('?list=kept:nothing', 'one')
    expect(result.current.items).toEqual([])
  })
})

// "bấm bất kì 1 item trong collection": pressed in the middle, the list plays
// on to its end and then the rows above, as Play all would have played them.
describe('any row of a list pressed', () => {
  it('plays the rest of the list, then the rows above it', async () => {
    const { result } = renderQueue(openedAt(playlistQueueSearch('pl_1'), 'b'), 'b')
    await waitFor(() => expect(result.current.items.map((i) => i.id)).toEqual(['b', 'c', 'a']))
    expect(result.current.currentIndex).toBe(0)
    expect(result.current.next?.id).toBe('c')
  })

  it('stays the same list as it moves on', async () => {
    const search = openedAt(playlistQueueSearch('pl_1'), 'b')
    const { result } = renderQueue(search, 'c')
    await waitFor(() => expect(result.current.next?.id).toBe('a'))
    expect(result.current.search).toBe(search)
  })

  it('names no row for a video opened alone, a second said or not', () => {
    expect(openedAt('', 'a')).toBe('')
    expect(openedAt('?t=90', 'a')).toBe('?t=90')
    expect(openedAt('?list=kept%3Ax&t=90', 'a')).toBe('?list=kept%3Ax&t=90&from=a')
  })

  it('reads Saved whole before what follows is known', async () => {
    const { result } = renderQueue(openedAt(savedQueueSearch(), 's2'), 's2')
    expect(result.current.pending).toBe(true)
    await waitFor(() => expect(result.current.pending).toBe(false))
    expect(result.current.items.map((i) => i.id)).toEqual(['s2', 's3', 's4', 's1'])
    expect(result.current.label).toBe('Saved videos')
  })
})
