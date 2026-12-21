import { useSyncExternalStore } from 'react'

/**
 * Whether this browser's search box asks the agent or searches the words as
 * typed. Per device, as on the phone (Settings → Search), the agent by
 * default; the plain search page stays one link away either way.
 */
const KEY = 'yt-search-agent-v1'
const listeners = new Set<() => void>()

export function searchesByAgent(): boolean {
  return window.localStorage.getItem(KEY) !== 'off'
}

export function setSearchesByAgent(on: boolean) {
  window.localStorage.setItem(KEY, on ? 'on' : 'off')
  listeners.forEach((l) => l())
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export function useSearchesByAgent(): [boolean, (on: boolean) => void] {
  return [useSyncExternalStore(subscribe, searchesByAgent), setSearchesByAgent]
}

/** Where a question typed in the search box goes. */
export function searchPath(query: string, byAgent: boolean): string {
  return `${byAgent ? '/ask' : '/results'}?q=${encodeURIComponent(query)}`
}

/** What a press of the search box does with what is typed in it. */
export type SearchPress =
  | { kind: 'agent'; question: string }
  | { kind: 'results'; path: string }
  | { kind: 'focus' }

/**
 * What the search button or Enter does: with the agent on, what is typed is
 * asked in its conversation, and nothing typed opens the conversation, as
 * the phone's search button does; with it off, the words are searched, and
 * nothing typed puts the caret in the box.
 */
export function searchPress(query: string, byAgent: boolean): SearchPress {
  const term = query.trim()
  if (byAgent) return { kind: 'agent', question: term }
  return term ? { kind: 'results', path: searchPath(term, false) } : { kind: 'focus' }
}
