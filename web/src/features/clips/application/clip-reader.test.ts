import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { fetchVideoTranslation } from '@/features/watch/infrastructure/narration-cache'
import { ClipReader } from './clip-reader'
import { clip, fakeServer } from './clips.test-kit'

vi.mock('@/features/watch/infrastructure/narration-cache', () => ({
  fetchVideoTranslation: vi.fn(async () => null),
}))

const captions = (id: string) => ({ videoId: `clip-${id}`, url: `/${id}.en.vtt`, vietnameseUrl: `/${id}.vi.vtt` })
const foreign = (id: string) => clip(id, { captions: captions(id) })
const VTT = 'WEBVTT\n\n00:01.000 --> 00:02.000\nXin chào'
const line = { startSeconds: 1, durationSeconds: 1, url: '/a.mp3' }

let server: ReturnType<typeof fakeServer>
const later = (ms: number) => vi.advanceTimersByTimeAsync(ms)

beforeEach(() => {
  vi.useFakeTimers()
  window.localStorage.clear()
  server = fakeServer()
  server.captions.mockResolvedValue(VTT)
})
afterEach(() => vi.useRealTimers())

describe('ClipReader', () => {
  it('asks for nothing with both switches off', async () => {
    new ClipReader(server).show(foreign('1'), [foreign('2')])
    await later(5_000)
    expect(server.captions).not.toHaveBeenCalled()
    expect(server.startNarration).not.toHaveBeenCalled()
    expect(server.prepareSpeech).not.toHaveBeenCalled()
  })

  it('asks for nothing of a clip flicked past', async () => {
    window.localStorage.setItem('yt-narration-speak-v1', '1')
    const reader = new ClipReader(server)
    reader.show(foreign('1'), [])
    await later(200)
    reader.show(foreign('2'), [])
    await later(400)
    expect(server.startNarration.mock.calls.map(([id]) => id)).toEqual(['clip-2'])
  })

  it('follows a narration as it is made, and stops asking when it is over', async () => {
    window.localStorage.setItem('yt-narration-speak-v1', '1')
    server.narration
      .mockResolvedValueOnce({ status: 'working', done: 1, lines: [line] })
      .mockResolvedValue({ status: 'over', done: 2, lines: [line, { ...line, url: '/b.mp3' }] })
    const reader = new ClipReader(server)
    reader.show(foreign('1'), [foreign('2'), clip('3'), foreign('4')])
    await later(300)
    expect(server.startNarration).toHaveBeenCalledWith('clip-1', 'draft', '')
    expect(reader.store.get().lines).toHaveLength(1)
    await later(5_000)
    expect(reader.store.get().lines).toHaveLength(2)
    expect(server.narration).toHaveBeenCalledTimes(2)
    expect(server.prepareSpeech.mock.calls.map(([id]) => id)).toEqual(['2', '4'])
    reader.show(foreign('2'), [])
    expect(server.stopNarration).not.toHaveBeenCalled()
  })

  it('empties what was read of a clip as another is shown, and stops its narration on the server', async () => {
    window.localStorage.setItem('yt-narration-speak-v1', '1')
    server.narration.mockResolvedValue({ status: 'working', done: 1, lines: [line] })
    const reader = new ClipReader(server)
    reader.show(foreign('1'), [])
    await later(400)
    reader.show(foreign('2'), [])
    expect(reader.store.get().lines).toEqual([])
    expect(server.stopNarration).toHaveBeenCalledWith('clip-1', '')
  })

  it('starts again on a server that has restarted', async () => {
    window.localStorage.setItem('yt-narration-speak-v1', '1')
    server.narration
      .mockResolvedValueOnce({ status: 'idle', done: 0, lines: [] })
      .mockResolvedValue({ status: 'over', done: 1, lines: [line] })
    new ClipReader(server).show(foreign('1'), [])
    await later(3_000)
    expect(server.startNarration).toHaveBeenCalledTimes(2)
  })

  it('keeps the words shown when the Vietnamese file is not there yet, and reads it again as it grows', async () => {
    window.localStorage.setItem('yt-player-captions', 'vi-x-mt')
    server.captions.mockRejectedValueOnce(new Error('404'))
    server.narration
      .mockResolvedValueOnce({ status: 'working', done: 0, lines: [] })
      .mockResolvedValue({ status: 'over', done: 3, lines: [line] })
    const reader = new ClipReader(server)
    reader.show(foreign('1'), [])
    await later(3_000)
    expect(reader.store.get().cues).toEqual([{ start: 1, end: 2, text: 'Xin chào' }])
    // Only read, never said.
    expect(reader.store.get().lines).toEqual([])
  })

  it('translates nothing again for subtitles that are all there', async () => {
    window.localStorage.setItem('yt-player-captions', 'vi')
    vi.mocked(fetchVideoTranslation).mockResolvedValueOnce({
      style: 'draft',
      translates: true,
      styles: [{ id: 'draft', translated: 4, total: 4 }],
    })
    const reader = new ClipReader(server)
    reader.show(foreign('1'), [])
    await later(3_000)
    expect(reader.store.get().cues).toHaveLength(1)
    expect(server.startNarration).not.toHaveBeenCalled()
  })

  it('writes the switches where the video player reads them', () => {
    const reader = new ClipReader(server)
    reader.show(foreign('1'), [])
    reader.toggleNarration()
    reader.chooseSubtitles('vietnamese')
    reader.chooseStyle('lay')
    expect(window.localStorage.getItem('yt-narration-speak-v1')).toBe('1')
    expect(window.localStorage.getItem('yt-player-captions')).toBe('vi-x-mt')
    expect(new ClipReader(server).store.get()).toMatchObject({ narrating: true, style: 'lay' })
  })
})
