import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import {
  cancelTranslationPass,
  chooseTranslationStyle,
  loadViSubtitles,
  resetNarration,
  startTranslationPass,
  translatedCue,
} from './narration'
import { setCachePartition } from '@/features/watch/infrastructure/narration-cache'

/**
 * The edges of choosing a voice: the pass that is replaced, the video that is
 * left, and what the track written to the gateway holds.
 */

const CUES = 6
const VTT = [
  'WEBVTT',
  '',
  ...Array.from({ length: CUES }, (_, i) => [
    `00:00:${String(i).padStart(2, '0')}.000 --> 00:00:${String(i).padStart(2, '0')}.900`,
    `line ${i} here.`,
    '',
  ]).flat(),
].join('\n')

type Saved = { engine: string; entries: Record<string, string> }
let saved: Saved[] = []
let vtts: string[] = []
/** What the gateway holds, by partition, as hash -> line. */
let disk: Record<string, Record<string, string>> = {}
/** Held batches, released by the test. */
let gate: Promise<void> | null = null
let batchStyles: string[] = []

async function sha1(text: string) {
  const { hashCue } = await import('@/features/watch/infrastructure/narration-cache')
  return hashCue(text)
}

beforeEach(() => {
  vi.useFakeTimers()
  resetNarration()
  cancelTranslationPass()
  setCachePartition('m1')
  saved = []
  vtts = []
  disk = {}
  gate = null
  batchStyles = []
  vi.stubGlobal('fetch', async (url: string, init?: { method?: string; body?: string }) => {
    if (url === '/subs.vtt') return { ok: true, text: async () => VTT }
    if (url.includes('/translate/batch')) {
      const { cues, style } = JSON.parse(init?.body ?? '{}') as { cues: string[]; style: string }
      batchStyles.push(style)
      if (gate) await gate
      return { ok: true, json: async () => ({ translations: cues.map((c) => `${style}:${c}`) }) }
    }
    if (url.endsWith('/translation')) {
      const style = init?.method === 'PUT' ? (JSON.parse(init.body ?? '{}') as { style: string }).style : 'draft'
      return { ok: true, json: async () => ({ style, translates: true, styles: [] }) }
    }
    if (url.endsWith('/narration-vtt')) {
      vtts.push(init?.body ?? '')
      return { ok: true, json: async () => ({}) }
    }
    if (url.includes('/narration-cache') && init?.method === 'POST') {
      const body = JSON.parse(init.body ?? '{}') as Saved
      saved.push(body)
      return { ok: true, json: async () => ({}) }
    }
    if (url.includes('/narration-cache?engine=')) {
      const engine = decodeURIComponent(url.split('engine=')[1])
      return { ok: true, json: async () => ({ entries: disk[engine] ?? {} }) }
    }
    return { ok: true, json: async () => ({ entries: {} }) }
  })
})

afterEach(() => {
  cancelTranslationPass()
  resetNarration()
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

it('does not show the video just left its lines when another video opens', async () => {
  loadViSubtitles('/subs.vtt', 'en')
  startTranslationPass('abc', 0)
  await vi.advanceTimersByTimeAsync(60_000)
  expect(translatedCue('line 2 here.')).toBe('draft:line 2 here.')

  // The next video has the same words and nothing translated yet, and its
  // translator is slow: until it answers, there is nothing to show.
  gate = new Promise(() => {})
  startTranslationPass('xyz', 0)
  await vi.advanceTimersByTimeAsync(5_000)

  expect(translatedCue('line 2 here.'), "abc's line shown over xyz").toBeUndefined()
})

it('does not let the replaced pass land its late batch in the new style', async () => {
  loadViSubtitles('/subs.vtt', 'en')
  let release!: () => void
  gate = new Promise((r) => (release = r))
  startTranslationPass('abc', 0)
  await vi.advanceTimersByTimeAsync(2_000)
  expect(batchStyles, 'the first pass is waiting on its batch').toEqual(['draft'])

  gate = null
  await chooseTranslationStyle('abc', 'lay', 0)
  await vi.advanceTimersByTimeAsync(60_000)
  // Only now does the old pass's batch come back.
  release()
  await vi.advanceTimersByTimeAsync(5_000)

  for (let i = 0; i < CUES; i++) {
    expect(translatedCue(`line ${i} here.`), `line ${i}`).toBe(`lay:line ${i} here.`)
  }
  const intoLay = saved.filter((s) => s.engine === 'style:lay').flatMap((s) => Object.values(s.entries))
  expect(intoLay.length).toBe(CUES)
  expect(intoLay.every((l) => l.startsWith('lay:')), `style:lay holds ${intoLay}`).toBe(true)
  const intoDraft = saved.filter((s) => s.engine === 'omniroute:m1').flatMap((s) => Object.values(s.entries))
  expect(intoDraft.every((l) => l.startsWith('draft:')), `the draft holds ${intoDraft}`).toBe(true)
})

it('writes the track as the chosen style laid over the draft, whole', async () => {
  disk['omniroute:m1'] = {}
  for (let i = 0; i < CUES; i++) disk['omniroute:m1'][await sha1(`line ${i} here.`)] = `D${i}`
  // The voice has only the first two lines, and its translator refuses the last.
  disk['style:chuan'] = {
    [await sha1('line 0 here.')]: 'S0',
    [await sha1('line 1 here.')]: 'S1',
  }
  const fetchWas = globalThis.fetch
  vi.stubGlobal('fetch', async (url: string, init?: { method?: string; body?: string }) => {
    if (!url.includes('/translate/batch')) return fetchWas(url, init as RequestInit)
    const { cues } = JSON.parse(init?.body ?? '{}') as { cues: string[] }
    return {
      ok: true,
      json: async () => ({ translations: cues.map((c) => (c === 'line 5 here.' ? '' : `V:${c}`)) }),
    }
  })
  loadViSubtitles('/subs.vtt', 'en')

  await chooseTranslationStyle('abc', 'chuan', 0)
  await vi.advanceTimersByTimeAsync(30_000)

  expect(vtts.length).toBeGreaterThan(0)
  const track = vtts.at(-1)!
  expect(track).toContain('S0')
  expect(track).toContain('S1')
  expect(track, 'a line the voice translated is the voice\'s').toContain('V:line 3 here.')
  expect(track, 'a line the voice lacks falls back to the draft').toContain('D5')
  expect(track, 'the draft was put back over the voice').not.toMatch(/D[0-4]/)
})

it('shows nothing of the old video after a reset, even for the same words', async () => {
  loadViSubtitles('/subs.vtt', 'en')
  startTranslationPass('abc', 0)
  await vi.advanceTimersByTimeAsync(60_000)

  resetNarration()

  expect(translatedCue('line 1 here.')).toBeUndefined()
})
