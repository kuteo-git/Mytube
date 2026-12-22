import { useEffect, useRef, useSyncExternalStore } from 'react'
import { useLocation } from 'react-router-dom'

/**
 * Whether the agent's conversation is open over the page, and a question it
 * was opened with. Not a route, as on the phone: it is asked over whatever
 * is on screen, and closing it leaves that page where it was.
 *
 * A module store rather than a context because the search box in the top
 * bar opens it and the shell draws it; `n` tells a question asked twice
 * from the one asked once.
 */
export interface AgentOverlayState {
  open: boolean
  question: string
  n: number
}

let state: AgentOverlayState = { open: false, question: '', n: 0 }
const listeners = new Set<() => void>()

function set(next: AgentOverlayState) {
  state = next
  listeners.forEach((l) => l())
}

/** Opens the conversation, asking `question` in it when there is one. */
export function openAgent(question = '') {
  set({ open: true, question: question.trim(), n: state.n + 1 })
}

export function closeAgent() {
  if (state.open) set({ ...state, open: false })
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export function useAgentOverlay(): AgentOverlayState {
  return useSyncExternalStore(subscribe, () => state)
}

/**
 * Closes the agent when a page is opened from it (a card, a channel): what
 * is read next. `/ask` is only the old way in, which opens it over Home.
 * By the navigation, not the path: the video already playing under it opens
 * the same path, and the agent stayed over it as if nothing had happened.
 */
export function useClosedByNavigation(close: () => void) {
  const { key, pathname } = useLocation()
  const was = useRef({ key, pathname })
  useEffect(() => {
    if (was.current.key !== key && was.current.pathname !== '/ask') close()
    was.current = { key, pathname }
  }, [key, pathname, close])
}
