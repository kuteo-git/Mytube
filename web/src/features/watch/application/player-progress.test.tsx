import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { pageRoutes } from '@/app/routes'
import { AppShell } from '@/app/AppShell'

const recordProgress = vi.hoisted(() => vi.fn(async () => {}))

vi.mock('@/features/catalog/infrastructure/catalogRepository', () => {
  const now = new Date().toISOString()
  const video = {
    id: 'abc',
    title: 'A video',
    channel: {
      id: 'c1', name: 'A channel', handle: '@a', avatarPath: '', bannerPath: '',
      subscriberCount: 0, verified: false, subscribed: false,
    },
    durationSeconds: 240,
    viewCount: 10,
    publishedAt: now,
    addedAt: now,
    thumbnailPath: '',
    description: '',
    hashtags: [],
    topics: [],
    mediaState: 'READY' as const,
    mediaPath: '',
    sizeBytes: 0,
    pinned: false,
    sourceUrl: '',
    likeCount: 0,
    subtitles: [],
    userState: {
      watchProgress: 0, watchPositionSeconds: 0, reaction: 'NONE' as const, inWatchLater: false,
    },
  }
  const url = '/api/videos/abc/hls/master.m3u8'
  return {
    httpCatalogRepository: {
      getVideo: vi.fn(async () => video),
      getVideoEnsuring: vi.fn(async () => video),
      getStream: vi.fn(async () => ({
        hls: { url, height: 360, name: 'hls' },
        sources: [{ name: 'hls', url, height: 360, seekable: true }],
      })),
      listUpNext: vi.fn(async () => ({ videos: [], nextPageToken: '' })),
      listPopular: vi.fn(async () => []),
      listComments: vi.fn(async () => ({ comments: [], nextPageToken: '' })),
      listTopics: vi.fn(async () => []),
      listSubscriptions: vi.fn(async () => []),
      listFeed: vi.fn(async () => ({ videos: [], nextPageToken: '' })),
      recordProgress,
      getStorage: vi.fn(async () => ({ usedBytes: 0, budgetBytes: 1 })),
      listHistory: vi.fn(async () => ({ videos: [], nextPageToken: '' })),
      listPinned: vi.fn(async () => ({ videos: [], nextPageToken: '' })),
      listTopPlayed: vi.fn(async () => []),
      discover: vi.fn(async () => []),
    },
  }
})

async function openedVideo() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } })
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/watch/abc']}>
        <Routes>
          <Route element={<AppShell />}>{pageRoutes}</Route>
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return waitFor(() => {
    const el = document.querySelector('video')
    expect(el).not.toBeNull()
    return el!
  })
}

// In steps, because the player starts its timers when React commits, which is
// at the end of each act.
async function wait(ms: number) {
  for (let passed = 0; passed < ms; passed += 5_000) {
    await act(async () => { await vi.advanceTimersByTimeAsync(5_000) })
  }
}

async function reported(seconds: number) {
  await wait(30_000)
  expect(recordProgress).toHaveBeenLastCalledWith('abc', seconds, expect.any(Number))
}

/**
 * A tab left open on a paused video told the server it was being watched four
 * times a minute for as long as it stayed open. About a quarter of all reports
 * were the same place said again, and each one kept the sitting alive.
 */
describe('progress reports', () => {
  beforeEach(() => {
    recordProgress.mockClear()
    vi.useFakeTimers({ shouldAdvanceTime: true })
  })
  afterEach(() => { vi.useRealTimers() })

  it('says where a paused video stopped once, and is quiet after', async () => {
    const element = await openedVideo()
    element.currentTime = 40
    await reported(40)

    const said = recordProgress.mock.calls.length
    await wait(10 * 60_000)
    expect(recordProgress).toHaveBeenCalledTimes(said)
  })

  it('goes on reporting a video that moves', async () => {
    const element = await openedVideo()
    element.currentTime = 40
    await reported(40)
    element.currentTime = 55
    await reported(55)
  })
})
