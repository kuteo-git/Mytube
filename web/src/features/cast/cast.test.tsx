import { QueryClient, QueryClientProvider, focusManager } from '@tanstack/react-query'
import { act, fireEvent, render, renderHook, screen, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ToastProvider } from '@/shared/ui/toast'
import {
  castSongs,
  IDLE_POLL_MS,
  REMOTE_POLL_MS,
  useCastSessions,
  useFilmEndsCast,
  useKeepSpeakersList,
  useMySpeaker,
  useSayWhyCastEnded,
  useStartCast,
} from './application/queries'
import { fromExternalVideo, type KeptList } from '@/features/watch/application/queue'
import type { ExternalVideo } from '@/features/catalog/infrastructure/catalogRepository'
import { indexAfterEdit, moveItem, type CastSession } from './domain/cast'
import { CastError, toSession } from './infrastructure/cast-repository'
import { CastButton } from './ui/CastButton'
import { QueueList } from './ui/SpeakerControls'
import { SpeakerStage } from './ui/SpeakerStage'

const repo = vi.hoisted(() => ({
  devices: vi.fn(),
  sessions: vi.fn(),
  session: vi.fn(),
  start: vi.fn(),
  pause: vi.fn(),
  resume: vi.fn(),
  next: vi.fn(),
  stop: vi.fn(),
  seek: vi.fn(),
  volume: vi.fn(),
  jump: vi.fn(),
  replaceQueue: vi.fn(),
}))

vi.mock('./infrastructure/cast-repository', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./infrastructure/cast-repository')>()),
  castRepository: repo,
}))

function session(over: Partial<CastSession> = {}): CastSession {
  return {
    id: 's1',
    device: { id: 'r1-living', name: 'Loa R1', kind: 'r1' },
    state: 'playing',
    endedReason: null,
    queue: [
      { videoId: 'a', title: 'Song A', channel: 'Chan', thumbnailUrl: '', durationSeconds: 200, viewCount: 1200, publishedAt: '2026-12-01T08:00:00Z' },
      { videoId: 'b', title: 'Song B', channel: 'Chan', thumbnailUrl: '', durationSeconds: 180, viewCount: 0, publishedAt: '' },
      { videoId: 'c', title: 'Song C', channel: 'Chan', thumbnailUrl: '', durationSeconds: 150, viewCount: 66000, publishedAt: '2026-12-20T09:00:00Z' },
    ],
    currentIndex: 0,
    positionSeconds: 30,
    durationSeconds: 200,
    volume: 0,
    version: 4,
    startedBy: 'u1',
    ...over,
  }
}

const R1 = { id: 'r1-living', name: 'Loa R1', kind: 'r1' as const, model: 'R1' }

let client: QueryClient
function Providers({ children, path = '/' }: { children: ReactNode; path?: string }) {
  return (
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <ToastProvider>
          <Routes>
            <Route path="/watch/:id" element={<p>watch page</p>} />
            <Route path="*" element={children} />
          </Routes>
        </ToastProvider>
      </MemoryRouter>
    </QueryClientProvider>
  )
}

beforeEach(() => {
  client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  for (const fn of Object.values(repo)) fn.mockReset()
  repo.devices.mockResolvedValue([R1])
  repo.sessions.mockResolvedValue([])
  repo.session.mockResolvedValue(session())
  // This browser's profile is the one that started the sessions above.
  localStorage.setItem('yt-profile-id-v1', 'u1')
})

afterEach(() => {
  vi.useRealTimers()
  focusManager.setFocused(undefined)
})

describe('the cast button', () => {
  it('is not drawn when no speaker answers', async () => {
    repo.devices.mockResolvedValue([])
    render(<CastButton className="" onPick={() => {}} />, { wrapper: Providers })
    await waitFor(() => expect(repo.devices).toHaveBeenCalled())
    expect(screen.queryByRole('button', { name: 'Cast to a speaker' })).not.toBeInTheDocument()
  })

  it('is drawn when one does, and picking a speaker hands it over', async () => {
    const onPick = vi.fn()
    render(<CastButton className="" onPick={onPick} />, { wrapper: Providers })
    fireEvent.click(await screen.findByRole('button', { name: 'Cast to a speaker' }))
    fireEvent.click(await screen.findByRole('button', { name: /Loa R1/ }))
    expect(onPick).toHaveBeenCalledWith(R1)
  })
})

describe('starting a cast', () => {
  it('sends the whole seconds the viewer was at and the items in order', async () => {
    repo.start.mockResolvedValue(session())
    const { result } = renderHook(() => useStartCast(), { wrapper: Providers })
    act(() => result.current.mutate({ device: R1, songs: [{ videoId: 'a' }, { videoId: 'b' }], startPositionSeconds: 89.6 }))
    await waitFor(() => expect(result.current.isSuccess).toBe(true))
    expect(repo.start).toHaveBeenCalledWith({ deviceId: 'r1-living', songs: [{ videoId: 'a' }, { videoId: 'b' }], startIndex: 0, startPositionSeconds: 90 })
  })
})

describe('the songs a speaker is handed', () => {
  // The household's recording: an agent's playlist of ten was seven on the
  // speaker, the three missing never having been in the library.
  it('say what their rows need, so the server can write the ones it lacks', async () => {
    const { castRepository } = await vi.importActual<typeof import('./infrastructure/cast-repository')>(
      './infrastructure/cast-repository',
    )
    const fetched = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify({ device: {} })))
    const found: ExternalVideo = {
      id: 'zGcx7tW8q1A', title: 'Bật Tình Yêu Lên', channelId: 'UChm', channelName: 'Hòa Minzy', durationSeconds: 221,
      viewCount: 90, thumbnailUrl: '', sourceUrl: '', publishedAt: '2026-03-02T00:00:00Z', inLibrary: false,
    }
    await castRepository.start({ deviceId: 'r1', songs: castSongs([fromExternalVideo(found)]), startIndex: 0, startPositionSeconds: 0 })
    expect(JSON.parse(String(fetched.mock.calls[0][1]?.body)).items).toEqual([
      {
        video_id: 'zGcx7tW8q1A', title: 'Bật Tình Yêu Lên', channel_id: 'UChm', channel: 'Hòa Minzy',
        duration_s: 221, view_count: 90, published_at: '2026-03-02T00:00:00Z',
      },
    ])
    fetched.mockRestore()
  })
})

describe("the speaker's list is the page's", () => {
  const at = (path: string, upcoming: string[] | undefined, stage: CastSession | undefined) =>
    renderHook(
      () => {
        useKeepSpeakersList(stage, upcoming?.map((videoId) => ({ videoId })), 'Tăng Duy Tân')
        return useLocation()
      },
      { wrapper: ({ children }) => <MemoryRouter initialEntries={[path]}>{children}</MemoryRouter> },
    )
  const keptAt = (search: string) =>
    JSON.parse(localStorage.getItem('yt-kept-list:' + search.split('kept:')[1]) ?? '{}') as KeptList

  it('is taken up by a browser restarted while casting, its page knowing none', () => {
    const { result } = at('/watch/a', ['x', 'y'], session())
    expect(result.current.pathname).toBe('/watch/a')
    const kept = keptAt(result.current.search)
    expect(kept.items.map((it) => it.id)).toEqual(['a', 'b', 'c'])
    expect(kept.label).toBe('Tăng Duy Tân')
  })

  it('leaves the page its own list when the same songs follow', () => {
    expect(at('/watch/a?list=playlist:p1', ['b', 'c'], session()).result.current.search).toBe('?list=playlist:p1')
  })

  it('waits for a list still being read, and is nothing without a speaker', () => {
    expect(at('/watch/a?list=playlist:p1', undefined, session()).result.current.search).toBe('?list=playlist:p1')
    expect(at('/watch/a', ['x'], undefined).result.current.search).toBe('')
  })
})

describe('a film opened while casting', () => {
  it("ends this profile's cast once, so the film plays here", async () => {
    repo.sessions.mockResolvedValue([session()])
    repo.session.mockResolvedValue(session())
    repo.stop.mockResolvedValue(session({ state: 'ended', endedReason: 'stopped' }))
    const { rerender } = renderHook(({ id }) => useFilmEndsCast(id), {
      wrapper: Providers,
      initialProps: { id: 'plex-922' as string | undefined },
    })
    await waitFor(() => expect(repo.stop).toHaveBeenCalledTimes(1))
    rerender({ id: 'plex-922' })
    await act(() => Promise.resolve())
    expect(repo.stop).toHaveBeenCalledTimes(1)
  })

  it('leaves the speaker alone for a video', async () => {
    repo.sessions.mockResolvedValue([session()])
    repo.session.mockResolvedValue(session())
    renderHook(() => useFilmEndsCast(undefined), { wrapper: Providers })
    await waitFor(() => expect(repo.sessions).toHaveBeenCalled())
    await act(() => Promise.resolve())
    expect(repo.stop).not.toHaveBeenCalled()
  })
})

describe('polling', () => {
  it("asks every second while the speaker's stage shows, and stops in a hidden tab", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    repo.sessions.mockResolvedValue([session()])
    renderHook(() => useMySpeaker(true), { wrapper: Providers })
    await waitFor(() => expect(repo.session).toHaveBeenCalled())
    const before = repo.session.mock.calls.length
    await act(() => vi.advanceTimersByTimeAsync(REMOTE_POLL_MS * 3 + 50))
    expect(repo.session.mock.calls.length - before).toBeGreaterThanOrEqual(3)

    focusManager.setFocused(false)
    const hidden = repo.session.mock.calls.length
    await act(() => vi.advanceTimersByTimeAsync(REMOTE_POLL_MS * 5))
    expect(repo.session.mock.calls.length).toBe(hidden)
  })

  it('asks about running sessions every five seconds otherwise', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    renderHook(() => useCastSessions(), { wrapper: Providers })
    await waitFor(() => expect(repo.sessions).toHaveBeenCalledTimes(1))
    await act(() => vi.advanceTimersByTimeAsync(IDLE_POLL_MS + 50))
    expect(repo.sessions).toHaveBeenCalledTimes(2)
    await act(() => vi.advanceTimersByTimeAsync(IDLE_POLL_MS - 500))
    expect(repo.sessions).toHaveBeenCalledTimes(2)
  })
})

function stage() {
  const onClose = vi.fn()
  render(<SpeakerStage session={session()} variant="mini" onExpand={() => {}} onClose={onClose} />, {
    wrapper: Providers,
  })
  return onClose
}

describe('the speaker stage', () => {
  it('pauses and seeks the speaker, the seek sent when let go', async () => {
    repo.pause.mockResolvedValue(session({ state: 'paused' }))
    repo.seek.mockResolvedValue(session({ positionSeconds: 120 }))
    stage()
    fireEvent.click(await screen.findByRole('button', { name: 'Pause' }))
    await waitFor(() => expect(repo.pause).toHaveBeenCalledWith('s1'))

    const bar = screen.getByRole('slider', { name: 'Position' })
    fireEvent.change(bar, { target: { value: '120' } })
    expect(repo.seek).not.toHaveBeenCalled()
    fireEvent.pointerUp(bar)
    await waitFor(() => expect(repo.seek).toHaveBeenCalledWith('s1', 120))
  })

  it("closes the miniplayer only once the speaker has stopped, as the phone's X does", async () => {
    let stopped: (s: CastSession) => void = () => {}
    repo.stop.mockReturnValue(new Promise<CastSession>((resolve) => (stopped = resolve)))
    const onClose = stage()
    fireEvent.click(screen.getByRole('button', { name: 'Close player' }))
    await waitFor(() => expect(repo.stop).toHaveBeenCalledWith('s1'))
    expect(onClose).not.toHaveBeenCalled()
    act(() => stopped(session({ state: 'ended', endedReason: 'stopped' })))
    await waitFor(() => expect(onClose).toHaveBeenCalled())
  })
})

describe('the speaker queue', () => {
  it('moves a song up keeping the one playing where it is in the queue', async () => {
    repo.replaceQueue.mockResolvedValue(session())
    render(<QueueList session={session({ currentIndex: 1 })} />, { wrapper: Providers })
    fireEvent.keyDown(await screen.findByRole('button', { name: 'Drag Song C' }), { key: 'ArrowUp' })
    // a, [b], c -> a, c, [b]: the song playing is now third.
    await waitFor(() => expect(repo.replaceQueue).toHaveBeenCalledWith('s1', 4, ['a', 'c', 'b'], 2))
  })

  it('moves a song dragged by its handle to where it is let go', async () => {
    repo.replaceQueue.mockResolvedValue(session())
    render(<QueueList session={session()} />, { wrapper: Providers })
    const handle = await screen.findByRole('button', { name: 'Drag Song A' })
    // jsdom lays nothing out: every row is as tall as this one says.
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ height: 80, top: 0, bottom: 80 } as DOMRect)
    handle.setPointerCapture = () => {}
    fireEvent.pointerDown(handle, { button: 0, clientY: 100, pointerId: 1 })
    fireEvent.pointerMove(handle, { clientY: 270, pointerId: 1 })
    fireEvent.pointerUp(handle, { clientY: 270, pointerId: 1 })
    // [a], b, c -> b, c, [a]: two rows down and a bit.
    await waitFor(() => expect(repo.replaceQueue).toHaveBeenCalledWith('s1', 4, ['b', 'c', 'a'], 2))
  })

  it('shows each song with its length, views and age', async () => {
    render(<QueueList session={session()} />, { wrapper: Providers })
    expect(await screen.findByText('2:30')).toBeInTheDocument()
    expect(screen.getByText(/66K views/)).toBeInTheDocument()
  })

  it('reloads and says so when somebody else edited the queue first', async () => {
    repo.replaceQueue.mockRejectedValue(new CastError('stale_version', 409))
    render(<QueueList session={session()} />, { wrapper: Providers })
    const invalidate = vi.spyOn(client, 'invalidateQueries')
    fireEvent.click(await screen.findByRole('button', { name: 'Remove Song B' }))
    expect(await screen.findByText('Someone else changed the queue. It has been reloaded.')).toBeInTheDocument()
    // Asked for at once, not left to the next poll.
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ['cast', 'session', 's1'] })
  })
})

describe('a cast that ends', () => {
  function Said() {
    useSayWhyCastEnded()
    return null
  }

  it('says the speaker was taken', async () => {
    repo.sessions.mockResolvedValue([session()])
    render(<Said />, { wrapper: Providers })
    await waitFor(() => expect(repo.session).toHaveBeenCalled())
    repo.sessions.mockResolvedValue([session({ state: 'ended', endedReason: 'taken_over' })])
    await act(() => client.invalidateQueries({ queryKey: ['cast'] }))
    expect(await screen.findByText('The speaker switched to another source.')).toBeInTheDocument()
  })

  it('says nothing when the viewer stopped it', async () => {
    repo.sessions.mockResolvedValue([session()])
    render(<Said />, { wrapper: Providers })
    await waitFor(() => expect(repo.session).toHaveBeenCalled())
    repo.sessions.mockResolvedValue([session({ state: 'ended', endedReason: 'stopped' })])
    await act(() => client.invalidateQueries({ queryKey: ['cast'] }))
    await waitFor(() => expect(repo.sessions.mock.calls.length).toBeGreaterThan(1))
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
  })
})

describe('the wire', () => {
  // As the gateway sends it (services/gateway/internal/api/cast.go).
  const wire = (item: Record<string, unknown>) =>
    toSession({
      id: 's1',
      device: { id: 'r1-living', name: 'Loa R1', kind: 'r1', online: true },
      state: 'playing',
      ended_reason: null,
      queue: [{ video_id: 'a', title: 'Song A', channel: 'Chan', thumbnail_url: '/t/a.jpg', duration_s: 245, ...item }],
      current_index: 0,
      position_s: 0,
      duration_s: 245,
      volume: 20,
      version: 1,
      started_by: 'u1',
    } as unknown as Parameters<typeof toSession>[0]).queue[0]

  it("reads a queued song's views and upload date", () => {
    const item = wire({ view_count: 66000, published_at: '2026-12-20T09:00:00Z' })
    expect(item.viewCount).toBe(66000)
    expect(item.publishedAt).toBe('2026-12-20T09:00:00Z')
    expect(item.durationSeconds).toBe(245)
  })

  it('says nothing of them from a gateway that does not send them', () => {
    const item = wire({})
    expect(item.viewCount).toBe(0)
    expect(item.publishedAt).toBe('')
    expect(wire({ view_count: 3, published_at: '' }).publishedAt).toBe('')
  })
})

describe('queue edits', () => {
  it('moves an item', () => {
    expect(moveItem(['a', 'b', 'c'], 2, 0)).toEqual(['c', 'a', 'b'])
    expect(moveItem(['a', 'b'], 5, 0)).toEqual(['a', 'b'])
  })

  it('keeps the current song when it survives the edit, and the place when it does not', () => {
    const s = session({ currentIndex: 1 })
    expect(indexAfterEdit(s, [s.queue[2], s.queue[1]])).toBe(1)
    expect(indexAfterEdit(s, [s.queue[0], s.queue[2]])).toBe(1)
    expect(indexAfterEdit(s, [s.queue[0]])).toBe(0)
  })
})
