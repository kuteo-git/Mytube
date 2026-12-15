import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  hashCue,
  loadNarrationCache,
  saveNarrationCache,
  setCachePartition,
  toVideoTranslation,
} from './narration-cache'

// Translations are filed under the model that produced them, so a partition has
// to be chosen before any of these calls mean anything.
beforeEach(() => setCachePartition('m1'))

afterEach(() => vi.unstubAllGlobals())

describe('hashCue', () => {
  it('is stable and differs on different text', async () => {
    const a = await hashCue('Hello there.')
    const b = await hashCue('Hello there.')
    const c = await hashCue('Hello there!')
    expect(a).toBe(b)
    expect(a).not.toBe(c)
    expect(a).toMatch(/^[0-9a-f]{40}$/)
  })

  it('works where crypto.subtle does not exist', async () => {
    // Plain HTTP on a LAN address is not a secure context, so crypto.subtle is
    // undefined there. Depending on it took the whole translation pass down on
    // the first cue, while localhost — exempt from the rule — passed every test.
    vi.stubGlobal('crypto', {})
    expect(await hashCue('abc')).toBe('a9993e364706816aba3e25717850c26c9cd0d89d')
  })
})

describe('loadNarrationCache', () => {
  it('returns the entries as a map', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({
        ok: true,
        json: async () => ({ entries: { h1: 'xin chào' } }),
      }),
    )
    const got = await loadNarrationCache('vid', 'draft')
    expect(got.get('h1')).toBe('xin chào')
  })

  it('returns an empty map when the request fails', async () => {
    // MEDIA_ROOT can be an unmounted SSD. Narration must still work.
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('offline')))
    const got = await loadNarrationCache('vid', 'draft')
    expect(got.size).toBe(0)
  })
})

describe('saveNarrationCache', () => {
  it('posts the engine and entries', async () => {
    const f = vi.fn().mockResolvedValue({ ok: true, json: async () => ({}) })
    vi.stubGlobal('fetch', f)
    await saveNarrationCache('vid', new Map([['h1', 'chào']]), 'draft')
    const [url, init] = f.mock.calls[0]
    expect(url).toBe('/api/videos/vid/narration-cache')
    expect(JSON.parse(init.body)).toEqual({
      engine: 'omniroute:m1',
      entries: { h1: 'chào' },
    })
  })

  it('does not throw when the write fails', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('no disk')))
    await expect(
      saveNarrationCache('vid', new Map([['h', 'x']]), 'draft'),
    ).resolves.toBeUndefined()
  })

  it('skips the request entirely when there is nothing to write', async () => {
    const f = vi.fn()
    vi.stubGlobal('fetch', f)
    await saveNarrationCache('vid', new Map(), 'draft')
    expect(f).not.toHaveBeenCalled()
  })
})

describe('a style partition', () => {
  it('reads and writes a voice under its own name, beside the draft', async () => {
    const f = vi.fn().mockResolvedValue({ ok: true, json: async () => ({ entries: {} }) })
    vi.stubGlobal('fetch', f)
    await loadNarrationCache('vid', 'bua')
    await saveNarrationCache('vid', new Map([['h1', 'đm']]), 'lay')
    expect(f.mock.calls[0][0]).toBe('/api/videos/vid/narration-cache?engine=style:bua')
    expect(JSON.parse(f.mock.calls[1][1].body).engine).toBe('style:lay')
  })
})

describe('toVideoTranslation', () => {
  it('reads the gateway answer', () => {
    expect(
      toVideoTranslation({
        style: 'lay',
        translates: true,
        configured: true,
        styles: [
          { id: 'draft', partition: 'omniroute:m1', translated: 10, total: 10 },
          { id: 'lay', partition: 'style:lay', translated: 4, total: 10 },
        ],
      }),
    ).toEqual({
      style: 'lay',
      translates: true,
      styles: [
        { id: 'draft', translated: 10, total: 10 },
        { id: 'lay', translated: 4, total: 10 },
      ],
    })
  })

  it('takes an unknown style for the draft and leaves unknown rows out', () => {
    expect(
      toVideoTranslation({ style: 'loud', styles: [{ id: 'loud', translated: 1, total: 2 }] }),
    ).toEqual({ style: 'draft', translates: false, styles: [] })
    expect(toVideoTranslation(null)).toEqual({ style: 'draft', translates: false, styles: [] })
  })
})
