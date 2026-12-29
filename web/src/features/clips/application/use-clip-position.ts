import { useEffect, useReducer } from 'react'
import type { ClipDeck } from './clip-deck'

const LOOK_MS = 100

/** Where the clip is, read ten times a second: an element's own word comes four times, late for a subtitle. */
export function useClipPosition(deck: ClipDeck): number {
  const [, look] = useReducer((looks: number) => looks + 1, 0)
  useEffect(() => {
    const timer = window.setInterval(look, LOOK_MS)
    return () => window.clearInterval(timer)
  }, [deck])
  // Read as it is drawn, or a line let go of would show the reading from before.
  return deck.positionSeconds
}
