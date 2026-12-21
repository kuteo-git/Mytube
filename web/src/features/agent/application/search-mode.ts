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

/**
 * Where the search button goes: what is typed, asked or searched; with
 * nothing typed, the agent's conversation, as the phone's search button opens
 * it, so the questions asked before are one press away. Nowhere when the
 * search box searches words: there is nothing to look for.
 */
export function searchButtonPath(query: string, byAgent: boolean): string | undefined {
  const term = query.trim()
  if (term) return searchPath(term, byAgent)
  return byAgent ? '/ask' : undefined
}

