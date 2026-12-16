import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AppShell } from '@/app/AppShell'
import { WatchPage } from '@/pages/WatchPage'

/**
 * A film from the household's Plex in the web player: Plex's stream for this
 * browser, through hls.js on Safari too (Apple's HLS refuses a copied HEVC film
 * in MPEG-TS), in the quality and track chosen for the film, and ended when the
 * player lets go of it.
 */

const loadSource = vi.fn()
const destroy = vi.fn()

vi.mock('hls.js', () => {
  class FakeHls {
    static isSupported() {
      return true
    }
    static Events = {
      ERROR: 'hlsError',
      MANIFEST_PARSED: 'hlsManifest',
      LEVEL_SWITCHED: 'hlsLevelSwitched',
      SUBTITLE_TRACKS_UPDATED: 'hlsSubtitleTracksUpdated',
    }
    subtitleTracks = []
    subtitleTrack = -1
    subtitleDisplay = false
    levels = []
    currentLevel = -1
    on() {}
    loadSource(url: string) {
      loadSource(url)
    }
    attachMedia(el: HTMLVideoElement) {
      Object.defineProperty(el, 'src', { configurable: true, value: 'blob:fake-hls' })
    }
    destroy() {
      destroy()
    }
  }
  return { default: FakeHls }
})

const film = {
  id: 'plex-921',
  kind: 'movie',
  title: 'How to Train Your Dragon',
  channel: { id: 'plex-library-1', name: 'Films', handle: '', avatarPath: '', bannerPath: '', subscriberCount: 0, verified: false, subscribed: false },
  durationSeconds: 7519,
  viewCount: 0,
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
  subtitles: [],
  userState: { watchProgress: 0, watchPositionSeconds: 0, reaction: 'NONE' as const, inWatchLater: false },
}

vi.mock('@/features/catalog/infrastructure/catalogRepository', () => ({
  httpCatalogRepository: {
    getVideo: vi.fn(async () => film),
    getVideoEnsuring: vi.fn(async () => film),
    // Copied from the running gateway, /api/videos/plex-921/stream, 2026-12-16.
    getStream: vi.fn(async () => ({
      cacheDisabled: true,
      local: { url: '/api/films/plex-921/file', mimeType: 'video/x-matroska', seekable: true },
      film: {
        transcode: '/api/films/plex-921/hls/start.m3u8',
        audio: [
          { id: 8280, position: 0, language: 'en', label: 'English (EAC3 5.1 + Atmos)', codec: 'eac3' },
          { id: 8536, position: 1, language: 'vi', label: 'Thuyết minh (TTS)', codec: 'opus' },
        ],
        audioId: 8536,
      },
    })),
    listUpNext: vi.fn(async () => ({ videos: [], nextPageToken: '' })),
    listPopular: vi.fn(async () => []),
    listComments: vi.fn(async () => ({ comments: [], nextPageToken: '' })),
    listTopics: vi.fn(async () => []),
    listSubscriptions: vi.fn(async () => []),
    listFeed: vi.fn(async () => ({ videos: [], nextPageToken: '' })),
    recordProgress: vi.fn(async () => {}),
    getStorage: vi.fn(async () => ({ usedBytes: 0, budgetBytes: 1 })),
  },
}))

vi.mock('@/features/films/infrastructure/filmsRepository', () => ({
  filmsRepository: {
    plexStatus: vi.fn(async () => ({ url: '', hasToken: false, connected: false })),
    page: vi.fn(() => new Promise(() => {})),
  },
}))

const fetchSpy = vi.fn(async () => new Response(null, { status: 204 }))
const settle = (ms = 30) => act(async () => void (await new Promise((r) => setTimeout(r, ms))))

beforeEach(() => {
  window.localStorage.clear()
  // Safari: Apple's own HLS, and Media Source Extensions for hls.js.
  Object.defineProperty(window.navigator, 'vendor', { configurable: true, get: () => 'Apple Computer, Inc.' })
  Object.defineProperty(window.navigator, 'userAgent', {
    configurable: true,
    get: () => 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15',
  })
  const ms = function () {} as unknown as { isTypeSupported: (t: string) => boolean }
  ms.isTypeSupported = (type) => type.includes('hvc1')
  ;(window as unknown as Record<string, unknown>).MediaSource = ms
  loadSource.mockClear()
  destroy.mockClear()
  fetchSpy.mockClear()
  vi.stubGlobal('fetch', fetchSpy)
})

afterEach(() => {
  delete (window as unknown as Record<string, unknown>).MediaSource
  vi.unstubAllGlobals()
})

function mount() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/watch/plex-921']}>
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

const stops = () =>
  fetchSpy.mock.calls.filter((c) => String((c as unknown[])[0]).includes('/films/hls/stop')).map((c) => String((c as unknown[])[0]))

describe('a film in the web player', () => {
  it('opens Plex stream through hls.js on Safari, in the original with HEVC and the film default track', async () => {
    mount()
    await waitFor(() =>
      expect(loadSource).toHaveBeenCalledWith('/api/films/plex-921/hls/start.m3u8?quality=original&audio=8536&hevc=1'),
    )
  })

  it('opens the quality and track chosen for that film on this device', async () => {
    window.localStorage.setItem('yt-film-choice-v1', JSON.stringify({ 'plex-921': { quality: 720, audioId: 8280 } }))
    mount()
    await waitFor(() =>
      expect(loadSource).toHaveBeenCalledWith('/api/films/plex-921/hls/start.m3u8?quality=720&audio=8280&hevc=1'),
    )
  })

  it('reopens on another quality from the menu and remembers it', async () => {
    mount()
    await waitFor(() => expect(loadSource).toHaveBeenCalledTimes(1))
    await settle()
    await act(async () => {
      fireEvent.click(screen.getByLabelText('Settings'))
    })
    await act(async () => {
      fireEvent.click(screen.getByRole('radio', { name: '1080p' }))
    })
    await waitFor(() =>
      expect(loadSource).toHaveBeenLastCalledWith('/api/films/plex-921/hls/start.m3u8?quality=1080&audio=8536&hevc=1'),
    )
    expect(JSON.parse(window.localStorage.getItem('yt-film-choice-v1')!)).toEqual({ 'plex-921': { quality: 1080, audioId: 0 } })
    expect(stops()).toEqual([])
  })

  it('ends the stream of that film when the player goes away', async () => {
    const { unmount } = mount()
    await waitFor(() => expect(loadSource).toHaveBeenCalled())
    unmount()
    await waitFor(() => expect(stops()).toEqual(['/api/films/hls/stop?film=plex-921']))
  })

  it('ends the stream once the player has given up on it, which leaves its failure on screen', async () => {
    mount()
    await waitFor(() => expect(loadSource).toHaveBeenCalled())
    await settle()
    const video = document.querySelector('video')!
    // The first failure asks for the stream again; the second is reported.
    fireEvent.error(video)
    await settle(60)
    expect(stops()).toEqual([])
    fireEvent.error(video)
    await waitFor(() => expect(stops()).toEqual(['/api/films/hls/stop?film=plex-921']))
  })

  it('reopens a copy this browser cannot decode as 1080p, there and then, and does not remember it', async () => {
    // Plex copies a film's own video, whose segments can open on pictures
    // that lean on the one before; Chromium refuses those where a film
    // begins mid-way (PIPELINE_ERROR_DECODE at 7:18 of plex-1033, 2026-12-16).
    mount()
    await waitFor(() => expect(loadSource).toHaveBeenCalledWith(expect.stringContaining('quality=original')))
    await settle()
    const video = document.querySelector('video')!
    Object.defineProperty(video, 'error', { configurable: true, value: { code: 3, message: 'PIPELINE_ERROR_DECODE' } })
    fireEvent.error(video)
    await waitFor(() => expect(loadSource).toHaveBeenLastCalledWith(expect.stringContaining('quality=1080')))
    expect(stops()).toEqual([])
    expect(localStorage.getItem('yt-film-choice-v1') ?? '').not.toContain('1080')
  })

  it('goes through hls.js on an iPhone too, which has only Apple\'s ManagedMediaSource', async () => {
    // Safari on iOS left to its own HLS stalled or went black when Plex's
    // stream began mid-film (a resume, a seek, a track change), measured in
    // the iOS 26.5 simulator and on the household's iPhone.
    delete (window as unknown as Record<string, unknown>).MediaSource
    const mms = function () {} as unknown as { isTypeSupported: (t: string) => boolean }
    mms.isTypeSupported = (type) => type.includes('hvc1')
    ;(window as unknown as Record<string, unknown>).ManagedMediaSource = mms
    try {
      mount()
      await waitFor(() =>
        expect(loadSource).toHaveBeenCalledWith('/api/films/plex-921/hls/start.m3u8?quality=original&audio=8536&hevc=1'),
      )
    } finally {
      delete (window as unknown as Record<string, unknown>).ManagedMediaSource
    }
  })
})
