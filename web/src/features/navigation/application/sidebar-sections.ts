import { useCallback, useState } from 'react'

/** The sidebar's long lists, each folded away on its own. */
export type SidebarSection = 'subscriptions' | 'topics'

const key = (section: SidebarSection) => `mytube:sidebar-open:${section}`

function readOpen(section: SidebarSection): boolean {
  try {
    return localStorage.getItem(key(section)) === '1'
  } catch {
    return false
  }
}

/**
 * Whether a sidebar list is unfolded, remembered in this browser. Folded until
 * somebody opens it: five hundred subscriptions pushed Topics off the bottom of
 * the rail.
 */
export function useSidebarSectionOpen(section: SidebarSection): [boolean, () => void] {
  const [open, setOpen] = useState(() => readOpen(section))
  const toggle = useCallback(() => {
    const next = !open
    try {
      localStorage.setItem(key(section), next ? '1' : '0')
    } catch {
      /* quota or private mode: the fold still works for this visit */
    }
    setOpen(next)
  }, [open, section])
  return [open, toggle]
}
