import { useEffect, useState } from 'react'
import type { ClipDeck } from './clip-deck'

const LOOK_MS = 100

/** Where the clip is, read ten times a second: an element's own word comes four times, late for a subtitle. */
export function useClipPosition(deck: ClipDeck): number {
  const [seconds, setSeconds] = useState(() => deck.positionSeconds)
  useEffect(() => {
    const timer = window.setInterval(() => setSeconds(deck.positionSeconds), LOOK_MS)
    return () => window.clearInterval(timer)
  }, [deck])
  return seconds
}
