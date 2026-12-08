import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import {
  cancelTranslationPass,
  loadViSubtitles,
  narrationProgress,
  resetNarration,
  startTranslationPass,
} from './narration'
import { setCachePartition } from '@/features/watch/infrastructure/narration-cache'

/**
 * A translator that is down for a while is waited for, not given up on.
 *
 * The pass stopped after three batches failed back to back, about twelve
 * seconds, and restarting the stack takes the translator away for about two
 * minutes. The voice then went silent at the last translated line for the rest
 * of the video, until narration was switched off and on again.
 */

const CUES = 40
const VTT = [
  'WEBVTT',
  '',
  ...Array.from({ length: CUES }, (_, i) => [
    `00:00:${String(i).padStart(2, '0')}.000 --> 00:00:${String(i).padStart(2, '0')}.900`,
    `line ${i} here.`,
    '',
  ]).flat(),
].join('\n')

/** When the translator comes back. */
let downUntil = 0

beforeEach(() => {
  vi.useFakeTimers()
  resetNarration()
  cancelTranslationPass()
  setCachePartition('m1')
  vi.stubGlobal('fetch', async (url: string, init?: { body?: string }) => {
    if (url === '/subs.vtt') return { ok: true, text: async () => VTT }
    if (url.includes('/translate/batch')) {
      if (Date.now() < downUntil) throw new TypeError('Failed to fetch')
      const { cues } = JSON.parse(init?.body ?? '{}') as { cues: string[] }
      return { ok: true, json: async () => ({ translations: cues.map((c) => 'VI:' + c) }) }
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

it('finishes the pass once a translator that was down for two minutes is back', async () => {
  downUntil = Date.now() + 2 * 60_000
  loadViSubtitles('/subs.vtt', 'en')
  startTranslationPass('abc', 0)

  await vi.advanceTimersByTimeAsync(5 * 60_000)

  expect(narrationProgress().phase).toBe('done')
  expect(narrationProgress().done).toBe(CUES)
})
