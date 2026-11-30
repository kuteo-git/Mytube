/**
 * Whether a video opens narrated, given the language it speaks.
 *
 * Narration reads the Vietnamese captions aloud over the video's own sound. On
 * a video already spoken in Vietnamese that is two voices saying the same
 * thing, so such a video opens with narration off even when the viewer's
 * preference is on. The preference is not touched: it is where a video starts,
 * not what the viewer chose.
 *
 * Mirrors the mobile app's `narratesOnOpen`, so the two clients agree about
 * which videos open silent.
 */

/**
 * The language spoken in a video, as far as narration cares: Vietnamese, or
 * anything else, or not known. The gateway answers with a primary subtag and
 * leaves it empty when upstream had no automatic captions and the title gave
 * nothing away.
 */
export type SpokenLanguage = 'vietnamese' | 'other' | 'unknown'

/** What the viewer's last press on the narration switch said for this video. */
export type NarrationPress = 'none' | 'on' | 'off'

/** Only Vietnamese matters; any other word is another language. */
export function spokenLanguageOf(language: string | undefined): SpokenLanguage {
  switch ((language ?? '').toLowerCase()) {
    case '':
      return 'unknown'
    case 'vi':
      return 'vietnamese'
    default:
      return 'other'
  }
}

/**
 * Whether a video starts narrated: the preference on, and the video not
 * speaking Vietnamese. Not known is narrated, as the switch says.
 */
export function narratesOnOpen(preferred: boolean, spoken: SpokenLanguage): boolean {
  return preferred && spoken !== 'vietnamese'
}

/**
 * Whether this video is narrated right now.
 *
 * A press decides outright, including one made while the language is still
 * being asked for. With no press the preference decides, through
 * `narratesOnOpen`; until the answer is in (`spoken` undefined) nothing is
 * narrated, because starting a voice that the answer would then silence is
 * worse than starting it a moment late.
 */
export function narratingNow(
  preferred: boolean,
  press: NarrationPress,
  spoken: SpokenLanguage | undefined,
): boolean {
  if (press !== 'none') return press === 'on'
  if (!preferred || spoken === undefined) return false
  return narratesOnOpen(preferred, spoken)
}
