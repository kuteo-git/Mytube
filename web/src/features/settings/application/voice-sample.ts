import { foldForSearch } from '@/features/catalog/application/subscription-list'

/** Sent just before a voice's sample is heard; the player pauses on it. */
export const VOICE_SAMPLE_EVENT = 'yt-voice-sample'

/** One choice in the voice list. `voice` empty is the household's default. */
export interface VoiceRow {
  voice: string
  listed: boolean
}

/**
 * The rows, in the order they are offered: the household's default, then a
 * chosen voice the service no longer lists (so the tick has a row to sit on),
 * then the service's voices alphabetically, tones ignored. The app orders them
 * the same way (`voiceRows` in VoicePickerViewModel.kt).
 */
export function voiceRows(voices: string[], chosen: string): VoiceRow[] {
  const rows: VoiceRow[] = [{ voice: '', listed: true }]
  if (chosen && !voices.includes(chosen)) rows.push({ voice: chosen, listed: false })
  const sorted = [...voices].sort((a, b) => foldForSearch(a).localeCompare(foldForSearch(b)))
  for (const voice of sorted) rows.push({ voice, listed: true })
  return rows
}
