import { QueryClient, QueryClientProvider, focusManager } from '@tanstack/react-query'
import { act, fireEvent, render, renderHook, screen, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ToastProvider } from '@/shared/ui/toast'
import {
  IDLE_POLL_MS,
  REMOTE_POLL_MS,
  useCastSessions,
  useFilmEndsCast,
  useMySpeaker,
  useSayWhyCastEnded,
  useStartCast,
} from './application/queries'
import { indexAfterEdit, moveItem, type CastSession } from './domain/cast'
import { CastError } from './infrastructure/cast-repository'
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
      { videoId: 'a', title: 'Song A', channel: 'Chan', thumbnailUrl: '', durationSeconds: 200 },
      { videoId: 'b', title: 'Song B', channel: 'Chan', thumbnailUrl: '', durationSeconds: 180 },
      { videoId: 'c', title: 'Song C', channel: 'Chan', thumbnailUrl: '', durationSeconds: 150 },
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
    act(() => result.current.mutate({ device: R1, videoIds: ['a', 'b'], startPositionSeconds: 89.6 }))
    await waitFor(() => expect(result.current.isSuccess).toBe(true))
    expect(repo.start).toHaveBeenCalledWith({ deviceId: 'r1-living', videoIds: ['a', 'b'], startIndex: 0, startPositionSeconds: 90 })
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
    fireEvent.click(await screen.findByRole('button', { name: 'Move Song C up' }))
    // a, [b], c -> a, c, [b]: the song playing is now third.
    await waitFor(() => expect(repo.replaceQueue).toHaveBeenCalledWith('s1', 4, ['a', 'c', 'b'], 2))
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
