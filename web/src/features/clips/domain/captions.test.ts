import { describe, expect, it } from 'vitest'
import { clipSubtitles, storedSubtitles } from './captions'
import { cueAt, readCues } from './cues'

const foreign = { videoId: 'clip-1', url: '/o.vtt', vietnameseUrl: '/v.vtt' }
const vietnamese = { videoId: 'clip-2', url: '/o.vtt', vietnameseUrl: '' }

describe('the caption language a video and a clip share', () => {
  it('means a track of the clip', () => {
    expect(clipSubtitles(null, foreign)).toBe('off')
    expect(clipSubtitles('en', foreign)).toBe('original')
    expect(clipSubtitles('vi-x-mt', foreign)).toBe('vietnamese')
    expect(clipSubtitles('vi', vietnamese)).toBe('original')
  })

  it('stays as it is when it means what was chosen already', () => {
    expect(storedSubtitles('vietnamese', 'vi', foreign)).toBe('vi')
    expect(storedSubtitles('original', 'vi-x-mt', vietnamese)).toBe('vi-x-mt')
  })

  it('is one a video understands when it changes', () => {
    expect(storedSubtitles('off', 'vi', foreign)).toBeNull()
    expect(storedSubtitles('vietnamese', 'en', foreign)).toBe('vi-x-mt')
    expect(storedSubtitles('original', 'vi', foreign)).toBe('en')
    expect(storedSubtitles('original', null, vietnamese)).toBe('vi')
  })
})

describe('readCues', () => {
  it('keeps the lines as they are written', () => {
    const cues = readCues(
      'WEBVTT\r\n\r\n1\r\n00:00:01.000 --> 00:00:02.500 align:start\r\nFirst <b>line</b>\r\nand second\r\n\r\n00:03.000 --> 00:04.000\r\nThird.',
    )
    expect(cues).toEqual([
      { start: 1, end: 2.5, text: 'First line\nand second' },
      { start: 3, end: 4, text: 'Third.' },
    ])
    expect(cueAt(cues, 2)).toBe('First line\nand second')
    expect(cueAt(cues, 2.7)).toBe('')
  })
})
