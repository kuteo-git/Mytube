import { beforeEach, describe, expect, it } from 'vitest'

import type { StreamSources } from '@/features/catalog/infrastructure/catalogRepository'
import {
  chosenAudio,
  playingLanguage,
  filmStreamOf,
  filmStreamURL,
  isFilmStreamURL,
  loadFilmChoice,
  saveFilmChoice,
} from './film-stream'

// Copied from the running gateway, /api/videos/plex-921/stream, 2026-12-16, trimmed.
const answer = {
  local: { url: '/api/films/plex-921/file', mimeType: 'video/x-matroska', seekable: true },
  cacheDisabled: true,
  film: {
    transcode: '/api/films/plex-921/hls/start.m3u8',
    audio: [
      { id: 8280, position: 0, language: 'en', label: 'English (EAC3 5.1 + Atmos)', codec: 'eac3' },
      { id: 8536, position: 1, language: 'vi', label: 'Thuyết minh (TTS)', codec: 'opus' },
    ],
    audioId: 8536,
  },
} as unknown as StreamSources

describe('filmStreamOf', () => {
  it('reads the stream, the tracks and the default track', () => {
    const s = filmStreamOf(answer)!
    expect(s.transcode).toBe('/api/films/plex-921/hls/start.m3u8')
    expect(s.audio.map((a) => a.label)).toEqual(['English (EAC3 5.1 + Atmos)', 'Thuyết minh (TTS)'])
    expect(s.defaultAudioId).toBe(8536)
  })

  it('is null for a YouTube video', () => {
    expect(filmStreamOf({ hls: { url: '/x.m3u8' } } as unknown as StreamSources)).toBeNull()
  })
})

describe('filmStreamURL', () => {
  const s = filmStreamOf(answer)!

  it('asks for the original with the chosen track and HEVC when the browser has it', () => {
    expect(filmStreamURL(s, { quality: 'original', audioId: 8280 }, true)).toBe(
      '/api/films/plex-921/hls/start.m3u8?quality=original&audio=8280&hevc=1',
    )
  })

  // "bản web trên chrome ko đọc thuyết minh khi xem phim": the gateway names
  // the default track's language, and a film played in English was taken for
  // one speaking Vietnamese, so it opened with narration off.
  it('speaks the language of the track that plays, not of the default', () => {
    expect(playingLanguage(s, { quality: 'original', audioId: 8280 })).toBe('en')
    expect(playingLanguage(s, { quality: 'original', audioId: 0 })).toBe('vi')
  })

  it('falls back to the film default for a track the file no longer has', () => {
    expect(chosenAudio(s, { quality: 720, audioId: 99 })).toBe(8536)
    expect(filmStreamURL(s, { quality: 720, audioId: 99 }, false)).toBe(
      '/api/films/plex-921/hls/start.m3u8?quality=720&audio=8536',
    )
  })

  it('is recognised as a film stream, and a YouTube playlist is not', () => {
    expect(isFilmStreamURL(filmStreamURL(s, { quality: 'original', audioId: 0 }, true))).toBe(true)
    expect(isFilmStreamURL('/api/videos/abc/hls/master.m3u8')).toBe(false)
  })
})

describe('the choice per film', () => {
  beforeEach(() => window.localStorage.clear())

  it('is the original with the default track until one is saved, then that one', () => {
    expect(loadFilmChoice('plex-921')).toEqual({ quality: 'original', audioId: 0 })
    saveFilmChoice('plex-921', { quality: 720, audioId: 8280 })
    saveFilmChoice('plex-868', { quality: 1080, audioId: 0 })
    expect(loadFilmChoice('plex-921')).toEqual({ quality: 720, audioId: 8280 })
    expect(loadFilmChoice('plex-868')).toEqual({ quality: 1080, audioId: 0 })
  })

  it('ignores a stored quality this page no longer offers', () => {
    window.localStorage.setItem('yt-film-choice-v1', JSON.stringify({ 'plex-1': { quality: 480, audioId: -3 } }))
    expect(loadFilmChoice('plex-1')).toEqual({ quality: 'original', audioId: 0 })
  })
})
