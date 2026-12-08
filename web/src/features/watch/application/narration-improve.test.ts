import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import {
  cancelTranslationPass,
  improveTranslation,
  loadViSubtitles,
  narrationProgress,
  resetNarration,
  startTranslationPass,
  translatedCue,
} from './narration'
import { setCachePartition } from '@/features/watch/infrastructure/narration-cache'

/**
 * Asking for a better translation translates every line again, though the
 * lines are already translated.
 *
 * The background sweep translates with a local model into the cache this pass
 * reads, and a pass only asks for lines it lacks, so a line the local model got
 * wrong was never asked for again.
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

let prefix = 'OLD:'

beforeEach(() => {
  vi.useFakeTimers()
  resetNarration()
  cancelTranslationPass()
  setCachePartition('m1')
  vi.stubGlobal('fetch', async (url: string, init?: { body?: string }) => {
    if (url === '/subs.vtt') return { ok: true, text: async () => VTT }
    if (url.includes('/translate/batch')) {
      const { cues } = JSON.parse(init?.body ?? '{}') as { cues: string[] }
      return { ok: true, json: async () => ({ translations: cues.map((c) => prefix + c) }) }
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

it('translates every line again when a better translation is asked for', async () => {
  loadViSubtitles('/subs.vtt', 'en')
  startTranslationPass('abc', 0)
  await vi.advanceTimersByTimeAsync(60_000)
  expect(translatedCue('line 3 here.')).toBe('OLD:line 3 here.')

  prefix = 'NEW:'
  startTranslationPass('abc', 0)
  await vi.advanceTimersByTimeAsync(60_000)
  expect(translatedCue('line 3 here.'), 'an ordinary pass asked again').toBe('OLD:line 3 here.')

  improveTranslation('abc', 5)
  await vi.advanceTimersByTimeAsync(60_000)

  expect(narrationProgress().phase).toBe('done')
  for (let i = 0; i < CUES; i++) {
    expect(translatedCue(`line ${i} here.`)).toBe(`NEW:line ${i} here.`)
  }
})
