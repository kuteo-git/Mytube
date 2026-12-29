import { useEffect, useMemo, useState } from 'react'

const HIDE_AFTER_MS = 5_000

/**
 * Whether the title, the pause button and the seek line are up.
 *
 * A pointer over the clip keeps them; what a finger brought goes by itself.
 * `standing` holds them while the clip is paused, late, or has a menu open:
 * never a dead screen with nothing on it.
 */
export function useClipControls(standing: boolean) {
  const [state, setState] = useState({ shown: true, leaves: true })

  useEffect(() => {
    if (!state.shown || !state.leaves || standing) return
    const timer = window.setTimeout(() => setState((s) => ({ ...s, shown: false })), HIDE_AFTER_MS)
    return () => window.clearTimeout(timer)
  }, [state, standing])

  const acts = useMemo(
    () => ({
      /** A finger's: up, and gone again in a while. */
      show: () => setState({ shown: true, leaves: true }),
      /** The pointer's: up for as long as it is there. */
      hold: () => setState((s) => (s.shown && !s.leaves ? s : { shown: true, leaves: false })),
      hide: () => setState((s) => (s.shown ? { ...s, shown: false } : s)),
      toggle: () => setState((s) => ({ shown: !s.shown, leaves: true })),
      /** One of them was used: they stay a while longer, if they are up. */
      touched: () => setState((s) => ({ ...s })),
    }),
    [],
  )
  return { shown: state.shown || standing, ...acts }
}
