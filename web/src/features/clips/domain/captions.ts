import { MACHINE_LANGUAGE } from '@/features/watch/domain/subtitle-language'
import type { ClipCaptions } from './clip'

/** Which of a clip's words are written over it. */
export type ClipSubtitles = 'off' | 'original' | 'vietnamese'

export function isTranslated(captions: ClipCaptions): boolean {
  return captions.vietnameseUrl !== ''
}

/**
 * What the subtitle language chosen on this browser, which a video and a clip
 * share, means for a clip: it has two tracks at most.
 */
export function clipSubtitles(stored: string | null, captions: ClipCaptions): ClipSubtitles {
  if (!stored) return 'off'
  return stored.startsWith('vi') && isTranslated(captions) ? 'vietnamese' : 'original'
}

/**
 * The language to keep for what was chosen. One that means it already stays as
 * it is: a video's own Vietnamese track is not the machine's.
 */
export function storedSubtitles(
  chosen: ClipSubtitles,
  stored: string | null,
  captions: ClipCaptions,
): string | null {
  if (clipSubtitles(stored, captions) === chosen) return stored
  if (chosen === 'off') return null
  if (chosen === 'vietnamese') return MACHINE_LANGUAGE
  return isTranslated(captions) ? 'en' : 'vi'
}
