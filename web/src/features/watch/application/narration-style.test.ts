import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import {
  cancelTranslationPass,
  chooseTranslationStyle,
  loadViSubtitles,
  narrationProgress,
  resetNarration,
  startTranslationPass,
  translatedCue,
} from './narration'
import { setCachePartition } from '@/features/watch/infrastructure/narration-cache'

/**
 * A video is read in the style chosen for it.
 *
 * The background sweep's draft is the local model's work, and a pass only
 * asks for lines it lacks, so a line the local model got wrong was never asked
 * for again. Choosing a voice translates into that voice's own partition, the
 * draft showing beneath whatever it has not reached.
 */

const CUES = 12
const VTT = [
  'WEBVTT',
  '',
  ...Array.from({ length: CUES }, (_, i) => [
    `00:00:${String(i).padStart(2, '0')}.000 --> 00:00:${String(i).padStart(2, '0')}.900`,
    `line ${i} here.`,
    '',
  ]).flat(),
].join('\n')

let stored = 'draft'
let saved: Array<{ engine: string; count: number }> = []
let askedStyles: string[] = []
let failBatches = false

beforeEach(() => {
  vi.useFakeTimers()
  resetNarration()
  cancelTranslationPass()
  setCachePartition('m1')
  stored = 'draft'
  saved = []
  askedStyles = []
  failBatches = false
  vi.stubGlobal('fetch', async (url: string, init?: { method?: string; body?: string }) => {
    if (url === '/subs.vtt') return { ok: true, text: async () => VTT }
    if (url.includes('/translate/batch')) {
      const { cues, style } = JSON.parse(init?.body ?? '{}') as { cues: string[]; style: string }
      askedStyles.push(style)
      if (failBatches) return { ok: false, status: 400, json: async () => ({}) }
      return { ok: true, json: async () => ({ translations: cues.map((c) => `${style}:${c}`) }) }
    }
    if (url.endsWith('/translation')) {
      if (init?.method === 'PUT') stored = (JSON.parse(init.body ?? '{}') as { style: string }).style
      return { ok: true, json: async () => ({ style: stored, translates: true, styles: [] }) }
    }
    if (url.includes('/narration-cache') && init?.method === 'POST') {
      const body = JSON.parse(init.body ?? '{}') as { engine: string; entries: object }
      saved.push({ engine: body.engine, count: Object.keys(body.entries).length })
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

it('translates every line into a chosen voice and files it under that voice', async () => {
  loadViSubtitles('/subs.vtt', 'en')
  startTranslationPass('abc', 0)
  await vi.advanceTimersByTimeAsync(60_000)
  expect(translatedCue('line 3 here.')).toBe('draft:line 3 here.')

  startTranslationPass('abc', 0)
  await vi.advanceTimersByTimeAsync(60_000)
  expect(translatedCue('line 3 here.'), 'an ordinary pass asked again').toBe('draft:line 3 here.')

  await chooseTranslationStyle('abc', 'lay', 5)
  await vi.advanceTimersByTimeAsync(60_000)

  expect(stored, 'the choice is recorded for the video').toBe('lay')
  expect(narrationProgress().phase).toBe('done')
  for (let i = 0; i < CUES; i++) {
    expect(translatedCue(`line ${i} here.`)).toBe(`lay:line ${i} here.`)
  }
  expect(saved.filter((s) => s.engine === 'style:lay').reduce((n, s) => n + s.count, 0)).toBe(CUES)
  expect(askedStyles.at(-1)).toBe('lay')
})

it('reads a video in the voice chosen for it before, on any device', async () => {
  stored = 'bua'
  loadViSubtitles('/subs.vtt', 'en')
  startTranslationPass('abc', 0)
  await vi.advanceTimersByTimeAsync(60_000)

  expect(translatedCue('line 0 here.')).toBe('bua:line 0 here.')
  expect(new Set(askedStyles)).toEqual(new Set(['bua']))
})

it('shows the draft under lines the chosen voice has not reached', async () => {
  loadViSubtitles('/subs.vtt', 'en')
  startTranslationPass('abc', 0)
  await vi.advanceTimersByTimeAsync(60_000)

  // The draft is on disk now; the voice's translator refuses every batch.
  const draftOnDisk = new Map(
    Array.from({ length: CUES }, (_, i) => [`line ${i} here.`, `draft:line ${i} here.`]),
  )
  vi.stubGlobal('fetch', async (url: string, init?: { method?: string; body?: string }) => {
    if (url === '/subs.vtt') return { ok: true, text: async () => VTT }
    if (url.includes('/translate/batch')) return { ok: false, status: 400, json: async () => ({}) }
    if (url.endsWith('/translation')) {
      return { ok: true, json: async () => ({ style: 'chuan', translates: true, styles: [] }) }
    }
    if (url.includes('engine=omniroute:m1')) {
      const { hashCue } = await import('@/features/watch/infrastructure/narration-cache')
      const entries: Record<string, string> = {}
      for (const [text, vi] of draftOnDisk) entries[await hashCue(text)] = vi
      return { ok: true, json: async () => ({ entries }) }
    }
    void init
    return { ok: true, json: async () => ({ entries: {} }) }
  })

  await chooseTranslationStyle('abc', 'chuan', 0)
  await vi.advanceTimersByTimeAsync(5_000)

  expect(translatedCue('line 4 here.')).toBe('draft:line 4 here.')
})
