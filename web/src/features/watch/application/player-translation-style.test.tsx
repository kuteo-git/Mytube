import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AppShell } from '@/app/AppShell'
import { WatchPage } from '@/pages/WatchPage'

/**
 * The player's translation row: one segmented control, a voice per video,
 * offered only while the translation is in use.
 */

const stream = {
  hls: { url: '/api/videos/abc/hls/master.m3u8', height: 360, name: 'hls' },
  sources: [{ name: 'hls', url: '/api/videos/abc/hls/master.m3u8', height: 360, seekable: true }],
}

const channel = {
  id: 'c1',
  name: 'A channel',
  handle: '@a',
  avatarPath: '',
  bannerPath: '',
  subscriberCount: 0,
  verified: false,
  subscribed: false,
}

const video = {
  id: 'abc',
  title: 'A video',
  channel,
  durationSeconds: 240,
  viewCount: 10,
  publishedAt: new Date().toISOString(),
  addedAt: new Date().toISOString(),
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
  // Captions have to exist for the caption control to exist at all: a menu over
  // a video with no tracks would be a control that cannot do anything.
  subtitles: [{ language: 'en', label: 'English', url: '/media/abc/en.vtt', generated: false }],
  userState: {
    watchProgress: 0,
    watchPositionSeconds: 0,
    reaction: 'NONE' as const,
    inWatchLater: false,
  },
}

/** What the gateway says the video speaks. A promise stands for an answer still on its way. */
let spokenLanguage: Promise<string> = Promise.resolve('')

/** Chips the home page offers. Empty except where a test needs one to click. */
let topicList: Array<{ name: string; videoCount: number }> = []

vi.mock('@/features/settings/application/queries', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  // Narration cannot be turned on without somewhere to synthesise, and these
  // tests are about what the bar reports once it is on.
  useTTSConfig: () => ({
    data: { baseUrl: 'http://tts.test/v1', model: '', voice: '', hasKey: false, keyHint: '' },
  }),
}))

vi.mock('@/features/catalog/infrastructure/catalogRepository', () => ({
  httpCatalogRepository: {
    getVideo: vi.fn(async () => video),
    getVideoEnsuring: vi.fn(async () => video),
    getStream: vi.fn(async () => stream),
    getSpokenLanguage: vi.fn(() => spokenLanguage),
    listUpNext: vi.fn(async () => ({ videos: [], nextPageToken: '' })),
    listPopular: vi.fn(async () => []),
    listComments: vi.fn(async () => ({ comments: [], nextPageToken: '' })),
    listTopics: vi.fn(async () => topicList),
    listSubscriptions: vi.fn(async () => []),
    listFeed: vi.fn(async () => ({ videos: [], nextPageToken: '' })),
    recordProgress: vi.fn(async () => {}),
    getStorage: vi.fn(async () => ({ usedBytes: 0, budgetBytes: 1 })),
  },
}))


let answer: { style: string; translates: boolean; configured: boolean; styles: object[] }
let puts: string[] = []

function stubGateway() {
  vi.stubGlobal('fetch', async (url: string, init?: { method?: string; body?: string }) => {
    if (url.endsWith('/translation')) {
      if (init?.method === 'PUT') {
        const style = (JSON.parse(init.body ?? '{}') as { style: string }).style
        puts.push(style)
        answer = { ...answer, style }
      }
      return { ok: true, status: 200, json: async () => answer }
    }
    if (url.includes('/narration-cache')) return { ok: true, status: 200, json: async () => ({ entries: {} }) }
    if (url.includes('/translate/config')) {
      return { ok: true, status: 200, json: async () => ({ baseUrl: 'http://r/v1', model: 'm1', hasKey: true, keyHint: '' }) }
    }
    return { ok: false, status: 404, json: async () => ({}), text: async () => '' }
  })
}

vi.mock('@/features/settings/application/queries', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  // Narration cannot be turned on without somewhere to synthesise, and these
  // tests are about what the bar reports once it is on.
  useTTSConfig: () => ({
    data: { baseUrl: 'http://tts.test/v1', model: '', voice: '', hasKey: false, keyHint: '' },
  }),
}))

vi.mock('@/features/catalog/infrastructure/catalogRepository', () => ({
  httpCatalogRepository: {
    getVideo: vi.fn(async () => video),
    getVideoEnsuring: vi.fn(async () => video),
    getStream: vi.fn(async () => stream),
    getSpokenLanguage: vi.fn(() => spokenLanguage),
    listUpNext: vi.fn(async () => ({ videos: [], nextPageToken: '' })),
    listPopular: vi.fn(async () => []),
    listComments: vi.fn(async () => ({ comments: [], nextPageToken: '' })),
    listTopics: vi.fn(async () => topicList),
    listSubscriptions: vi.fn(async () => []),
    listFeed: vi.fn(async () => ({ videos: [], nextPageToken: '' })),
    recordProgress: vi.fn(async () => {}),
    getStorage: vi.fn(async () => ({ usedBytes: 0, budgetBytes: 1 })),
  },
}))

function renderWatch() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } })
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/watch/abc']}>
        <Routes>
          <Route element={<AppShell />}>
            <Route path="/" element={<div>home</div>} />
            <Route path="/watch/:videoId" element={<WatchPage />} />
          </Route>
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const settle = (ms = 20) => act(async () => void (await new Promise((r) => setTimeout(r, ms))))

beforeEach(() => {
  window.localStorage.removeItem('yt-narration-speak-v1')
  window.localStorage.setItem('yt-narration-speak-v1', '1')
  puts = []
  answer = {
    style: 'draft',
    translates: true,
    configured: true,
    styles: [
      { id: 'draft', translated: 10, total: 10 },
      { id: 'chuan', translated: 0, total: 10 },
      { id: 'lay', translated: 4, total: 10 },
      { id: 'bua', translated: 0, total: 10 },
    ],
  }
  stubGateway()
  vi.stubGlobal(
    'AudioContext',
    class {
      resume() {
        return Promise.resolve()
      }
      suspend() {
        return Promise.resolve()
      }
      close() {
        return Promise.resolve()
      }
    },
  )
})

afterEach(() => {
  window.localStorage.removeItem('yt-narration-speak-v1')
  vi.unstubAllGlobals()
})

async function openSettings() {
  renderWatch()
  await waitFor(() => expect(document.querySelectorAll('video').length).toBe(1))
  await act(async () => {
    fireEvent.click(screen.getByLabelText('Settings'))
  })
  await settle(50)
}

describe('the translation style row', () => {
  it('offers the four voices, marking one left half done with its percentage', async () => {
    await openSettings()

    const group = await screen.findByRole('radiogroup', { name: 'Translation' })
    expect(within(group).getByRole('radio', { name: 'Draft' })).toHaveAttribute('aria-checked', 'true')
    expect(within(group).getByRole('radio', { name: 'Standard' })).toBeInTheDocument()
    expect(within(group).getByRole('radio', { name: 'Playful · 40%' })).toBeInTheDocument()
    expect(within(group).getByRole('radio', { name: 'Crude' })).toBeInTheDocument()
  })

  it('records the choice and lights the voice at once when one is pressed', async () => {
    await openSettings()
    const group = await screen.findByRole('radiogroup', { name: 'Translation' })

    await act(async () => {
      fireEvent.click(within(group).getByRole('radio', { name: 'Crude' }))
    })
    await settle(50)

    expect(puts).toEqual(['bua'])
    expect(
      within(screen.getByRole('radiogroup', { name: 'Translation' })).getByRole('radio', { name: 'Crude' }),
    ).toHaveAttribute('aria-checked', 'true')
  })

  it('asks for nothing when the voice in use already has every line', async () => {
    await openSettings()
    const group = await screen.findByRole('radiogroup', { name: 'Translation' })

    await act(async () => {
      fireEvent.click(within(group).getByRole('radio', { name: 'Draft' }))
    })
    await settle(50)

    expect(puts).toEqual([])
  })

  it('draws no row for a video with nothing to translate', async () => {
    answer = { ...answer, translates: false }
    await openSettings()

    expect(screen.queryByRole('radiogroup', { name: 'Translation' })).not.toBeInTheDocument()
  })
})
