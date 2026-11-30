import { useCallback, useState } from 'react'
import type { NarrationPress } from './narration-language'

/**
 * The viewer's last press on the narration switch, for the video it was made on.
 *
 * Moving to another video forgets it, and coming back to the first does not
 * bring it back: a video reopened opens as the switch says. Held together with
 * its video and reset while rendering, not in an effect, so no render ever sees
 * one video with another's press.
 */
export function useNarrationPress(
  videoId: string | undefined,
): [NarrationPress, (press: NarrationPress) => void] {
  const [pressed, setPressed] = useState<{ videoId: string | undefined; press: NarrationPress }>({
    videoId,
    press: 'none',
  })
  if (pressed.videoId !== videoId) setPressed({ videoId, press: 'none' })
  const record = useCallback(
    (press: NarrationPress) => setPressed({ videoId, press }),
    [videoId],
  )
  return [pressed.videoId === videoId ? pressed.press : 'none', record]
}
