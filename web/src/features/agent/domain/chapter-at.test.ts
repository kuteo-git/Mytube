import { describe, expect, it } from 'vitest'
import { chapterAt } from './agent'

const chapters = [
  { startSeconds: 0, title: 'Opening' },
  { startSeconds: 106, title: 'Silence' },
  { startSeconds: 144, title: 'Dinner' },
]

describe('chapterAt', () => {
  it('is the last chapter begun by the playhead', () => {
    expect(chapterAt(chapters, 120)).toBe(1)
    expect(chapterAt(chapters, 144)).toBe(2)
    expect(chapterAt(chapters, 9_999)).toBe(2)
  })

  it('is the first at the very start', () => {
    expect(chapterAt(chapters, 0)).toBe(0)
  })

  it('is none before a first chapter that starts late, and for no chapters', () => {
    expect(chapterAt([{ startSeconds: 30, title: 'Late' }], 10)).toBe(-1)
    expect(chapterAt([], 10)).toBe(-1)
  })
})
