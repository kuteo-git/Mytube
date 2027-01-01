import { vi } from 'vitest'
import type { Clip } from '../domain/clip'
import type { ClipsRepository } from '../infrastructure/clipsRepository'

export function clip(id: string, over: Partial<Clip> = {}): Clip {
  return {
    id,
    handle: `h${id}`,
    channelName: `Channel ${id}`,
    text: `Clip ${id}`,
    aspect: 0.5625,
    durationSeconds: 10,
    likes: 1200,
    viewCount: 157000,
    publishedAt: '',
    reaction: 'none',
    saved: false,
    followed: false,
    captions: null,
    ...over,
  }
}

type Fake = { [K in keyof ClipsRepository]: ReturnType<typeof vi.fn<ClipsRepository[K]>> }

/** A server that takes everything and has nothing. */
export function fakeServer(): Fake {
  const taken = () => vi.fn(async () => undefined)
  return {
    next: vi.fn(async () => []),
    saved: vi.fn(async () => []),
    watched: taken(),
    react: taken(),
    save: taken(),
    follow: taken(),
    followed: vi.fn(async () => []),
    genres: vi.fn(async () => []),
    chooseGenres: taken(),
    regions: vi.fn(async () => []),
    chooseRegions: taken(),
    captions: vi.fn(async () => ''),
    prepareSpeech: taken(),
    startNarration: taken(),
    narration: vi.fn(async () => ({ status: 'over' as const, done: 0, lines: [] })),
    stopNarration: taken(),
  }
}

/** Every answer already on its way has arrived. */
export const settled = () => vi.advanceTimersByTimeAsync(0)
