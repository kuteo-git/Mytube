import { describe, expect, it } from 'vitest'
import {
  narratesOnOpen,
  narratingNow,
  spokenLanguageOf,
} from './narration-language'

describe('spokenLanguageOf', () => {
  it('reads Vietnamese from its primary subtag, in any case', () => {
    expect(spokenLanguageOf('vi')).toBe('vietnamese')
    expect(spokenLanguageOf('VI')).toBe('vietnamese')
  })

  it('calls any other language another language', () => {
    expect(spokenLanguageOf('en')).toBe('other')
    expect(spokenLanguageOf('ja')).toBe('other')
  })

  it('calls an empty or missing answer unknown', () => {
    expect(spokenLanguageOf('')).toBe('unknown')
    expect(spokenLanguageOf(undefined)).toBe('unknown')
  })
})

describe('narratesOnOpen', () => {
  it('opens a Vietnamese video silent even when the preference is on', () => {
    expect(narratesOnOpen(true, spokenLanguageOf('vi'))).toBe(false)
  })

  it('narrates an English video when the preference is on', () => {
    expect(narratesOnOpen(true, spokenLanguageOf('en'))).toBe(true)
  })

  it('narrates a video whose language is not known when the preference is on', () => {
    expect(narratesOnOpen(true, spokenLanguageOf(''))).toBe(true)
  })

  it('narrates nothing when the preference is off, whatever the language', () => {
    expect(narratesOnOpen(false, spokenLanguageOf('vi'))).toBe(false)
    expect(narratesOnOpen(false, spokenLanguageOf('en'))).toBe(false)
    expect(narratesOnOpen(false, spokenLanguageOf(''))).toBe(false)
  })
})

describe('narratingNow', () => {
  it('follows narratesOnOpen once the language is known and nothing was pressed', () => {
    expect(narratingNow(true, 'none', 'other')).toBe(true)
    expect(narratingNow(true, 'none', 'unknown')).toBe(true)
    expect(narratingNow(true, 'none', 'vietnamese')).toBe(false)
    expect(narratingNow(false, 'none', 'other')).toBe(false)
  })

  it('waits for the answer rather than start a voice it might have to cut', () => {
    expect(narratingNow(true, 'none', undefined)).toBe(false)
  })

  it('lets a press on narrate a Vietnamese video', () => {
    expect(narratingNow(true, 'on', 'vietnamese')).toBe(true)
  })

  it('lets a press off silence a video that would have been narrated', () => {
    expect(narratingNow(true, 'off', 'other')).toBe(false)
  })

  it('lets a press made while the language is still being asked for win', () => {
    expect(narratingNow(false, 'on', undefined)).toBe(true)
    expect(narratingNow(true, 'off', undefined)).toBe(false)
  })
})
