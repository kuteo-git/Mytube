import { useCallback, useEffect, useRef, type MouseEvent, type PointerEvent } from 'react'
import type { ClipDeck } from './clip-deck'

const STEP_SECONDS = 5
/** Between the two taps of a double one. */
const DOUBLE_MS = 280

type Acts = {
  /** Something else has the screen, and its keys. */
  covered: boolean
  playOrPause: () => void
  turnBy: (pages: number) => void
  /** A control was used. */
  onUsed: () => void
  /** A finger's one tap on the clip. */
  onTap: () => void
  menuOpen: boolean
  closeMenu: () => void
}

/** What a key, a click and a tap do to the clip showing. */
export function useClipPresses(deck: ClipDeck, { covered, playOrPause, turnBy, onUsed, onTap, menuOpen, closeMenu }: Acts) {
  const seekBy = useCallback(
    (seconds: number) => {
      deck.seekTo(deck.positionSeconds + seconds)
      onUsed()
    },
    [deck, onUsed],
  )

  /** Whether the press being heard is the one that gave sound, which is all it was for. */
  const gaveSound = useRef(false)
  const hear = useCallback(() => {
    const { muted, playing } = deck.store.get()
    gaveSound.current = muted && playing
    deck.unlock()
  }, [deck])

  const pressPlay = useCallback(() => {
    if (!gaveSound.current) playOrPause()
    gaveSound.current = false
    onUsed()
  }, [playOrPause, onUsed])

  useEffect(() => {
    if (covered) return
    const pressed = (event: KeyboardEvent) => {
      if (event.metaKey || event.ctrlKey || event.altKey) return
      const target = event.target as HTMLElement
      if (target.closest('input, textarea, select, [contenteditable]')) return
      // Held down, a key seeks on; a clip turned to is a clip seen, so that takes a press each.
      const once = (act: () => void) => () => !event.repeat && act()
      const acts: Record<string, () => void> = {
        ArrowDown: once(() => turnBy(1)),
        ArrowUp: once(() => turnBy(-1)),
        ArrowRight: () => seekBy(STEP_SECONDS),
        ArrowLeft: () => seekBy(-STEP_SECONDS),
        Escape: closeMenu,
      }
      // On a button it presses that button.
      if (!target.closest('button')) acts[' '] = once(pressPlay)
      hear()
      const act = acts[event.key]
      if (!act) return
      event.preventDefault()
      act()
    }
    document.addEventListener('keydown', pressed)
    return () => document.removeEventListener('keydown', pressed)
  }, [covered, turnBy, seekBy, pressPlay, hear, closeMenu])

  const byTouch = useRef(false)
  const tapped = useRef({ at: -Infinity, alone: 0 })
  const onClick = (event: MouseEvent) => {
    const target = event.target as Element
    if (menuOpen && !target.closest('[data-clip-menu], button')) return closeMenu()
    if (!target.closest('[data-clip]')) return
    if (!byTouch.current) return pressPlay()
    window.clearTimeout(tapped.current.alone)
    if (event.timeStamp - tapped.current.at < DOUBLE_MS) {
      seekBy(event.clientX > window.innerWidth / 2 ? STEP_SECONDS : -STEP_SECONDS)
    } else {
      tapped.current.alone = window.setTimeout(onTap, DOUBLE_MS)
    }
    tapped.current.at = event.timeStamp
  }

  return {
    pressPlay,
    /** Given to the stage. */
    presses: {
      onPointerDownCapture: (event: PointerEvent) => {
        byTouch.current = event.pointerType !== 'mouse'
      },
      onClickCapture: hear,
      onClick,
    },
  }
}
