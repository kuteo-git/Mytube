import { afterEach, describe, expect, it, vi } from 'vitest'
import { setCurrentProfileID } from '@/features/identity/infrastructure/current-profile'
import { clipsRepository, toClip, toNarration } from './clipsRepository'

afterEach(() => {
  vi.unstubAllGlobals()
  setCurrentProfileID('')
})

describe('what the gateway says of a clip', () => {
  it('is read whole', () => {
    // As the running gateway answered it, its text shortened.
    const clip = toClip({
      id: '7723241063153995022',
      handle: 'wired',
      channelName: 'WIRED.COM',
      text: 'Originally published on July 5 ',
      width: 720,
      height: 1280,
      durationSeconds: 177.6,
      likes: 67400,
      viewCount: 1200000,
      publishedAt: '2026-12-29T01:02:03Z',
      reaction: 'none',
      saved: false,
      followed: false,
      captions: {
        videoId: 'clip-7723241063153995022',
        url: '/media/clip-7723241063153995022/clip.en.vtt',
        vietnameseUrl: '/media/clip-7723241063153995022/clip.vi-mt.vtt',
      },
    })
    expect(clip).toEqual({
      id: '7723241063153995022',
      handle: 'wired',
      channelName: 'WIRED.COM',
      text: 'Originally published on July 5',
      aspect: 0.5625,
      durationSeconds: 177.6,
      likes: 67400,
      viewCount: 1200000,
      publishedAt: '2026-12-29T01:02:03Z',
      reaction: 'none',
      saved: false,
      followed: false,
      captions: {
        videoId: 'clip-7723241063153995022',
        url: '/media/clip-7723241063153995022/clip.en.vtt',
        vietnameseUrl: '/media/clip-7723241063153995022/clip.vi-mt.vtt',
      },
    })
  })

  it('has no captions when nobody speaks in it, and a name when it has none', () => {
    expect(toClip({ id: '1', handle: 'cot' })).toMatchObject({ captions: null, channelName: 'cot', aspect: 0 })
  })
})

it('reads a narration from its cues, and a pass forgotten as one to ask for again', () => {
  expect(
    toNarration({
      status: 'running',
      done: 2,
      cues: [{ startSeconds: 1, durationSeconds: 2.5, clipUrl: '/api/videos/clip-1/narration/a.mp3' }],
    }),
  ).toEqual({
    status: 'working',
    done: 2,
    lines: [{ startSeconds: 1, durationSeconds: 2.5, url: '/api/videos/clip-1/narration/a.mp3' }],
  })
  expect(toNarration({ status: 'idle' }).status).toBe('idle')
  expect(toNarration({ status: 'failed' }).status).toBe('over')
})

it('files a watch under whoever watched, not under whoever has the browser now', async () => {
  const fetched = vi.fn(async (_url: string, _init: RequestInit) => new Response(null, { status: 204 }))
  vi.stubGlobal('fetch', fetched)
  setCurrentProfileID('u_next')
  await clipsRepository.watched({ clipId: '7', seconds: 12, loops: 1 }, 'u_before')
  const [url, init] = fetched.mock.calls[0]
  expect(url).toBe('/api/clips/7/view')
  expect(new Headers(init.headers).get('X-User-Id')).toBe('u_before')
  expect(init.keepalive).toBe(true)
  expect(init.body).toBe('{"watchedSeconds":12,"loops":1}')
})
