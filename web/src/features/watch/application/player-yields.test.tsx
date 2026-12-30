import { beforeEach, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { pageRoutes } from '@/app/routes'
import { AppShell } from '@/app/AppShell'

vi.mock('@/features/catalog/infrastructure/catalogRepository', () => {
  const channel = {
    id: 'c1', name: 'A channel', handle: '@a', avatarPath: '', bannerPath: '',
    subscriberCount: 0, verified: false, subscribed: false,
  }
  const video = {
    id: 'abc', title: 'A video', channel, durationSeconds: 240, viewCount: 10,
    publishedAt: '2026-12-01T00:00:00Z', addedAt: '2026-12-01T00:00:00Z', thumbnailPath: '',
    description: '', hashtags: [], topics: [], mediaState: 'READY' as const, mediaPath: '',
    sizeBytes: 0, pinned: false, sourceUrl: '', likeCount: 0, subtitles: [],
    userState: { watchProgress: 0, watchPositionSeconds: 0, reaction: 'NONE' as const, inWatchLater: false },
  }
  const url = '/api/videos/abc/hls/master.m3u8'
  const page = async () => ({ videos: [], nextPageToken: '' })
  const none = async () => []
  return {
    httpCatalogRepository: {
      getVideo: async () => video,
      getVideoEnsuring: async () => video,
      getStream: async () => ({
        hls: { url, height: 360, name: 'hls' },
        sources: [{ name: 'hls', url, height: 360, seekable: true }],
      }),
      listUpNext: page, listFeed: page, listHistory: page, listPinned: page,
      listPopular: none, listTopics: none, listSubscriptions: none, listTopPlayed: none, discover: none,
      listComments: async () => ({ comments: [], nextPageToken: '' }),
      recordProgress: async () => {},
      getStorage: async () => ({ usedBytes: 0, budgetBytes: 1 }),
    },
  }
})

const video = () => document.querySelector<HTMLVideoElement>('video:not([data-testid=clip-stage] video)')!
const isSeen = () => getComputedStyle(video()).visibility !== 'hidden'
const goTo = async (name: string) => {
  await act(async () => { fireEvent.click(screen.getAllByRole('link', { name })[0]) })
}

beforeEach(async () => {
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
  await waitFor(() => expect(video()).not.toBeNull())
  await act(async () => { await video().play() })
  await goTo('Short videos')
})

it('stops the video and puts it out of sight while TikTok has the screen', () => {
  expect(video().paused).toBe(true)
  expect(isSeen()).toBe(false)
})

it('is not started by a key pressed for the clip, or by anything else', async () => {
  fireEvent.keyDown(document.body, { key: ' ' })
  fireEvent.keyDown(document.body, { key: 'k' })
  expect(video().paused).toBe(true)
  await act(async () => { await video().play() })
  expect(video().paused).toBe(true)
})

it('is back in the corner after TikTok, still paused, and its viewer can play it', async () => {
  await goTo('History')
  expect(isSeen()).toBe(true)
  expect(video().paused).toBe(true)
  await act(async () => { await video().play() })
  expect(video().paused).toBe(false)
})
