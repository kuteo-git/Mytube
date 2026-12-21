const KEY = 'yt-sidebar-expanded-v1'

/**
 * Whether the rail is drawn whole (labels beside icons) or narrow, as the
 * viewer last left it, on every page and across visits. Expanded until it has
 * been collapsed once.
 */
export function readSidebarExpanded(): boolean {
  try {
    return window.localStorage.getItem(KEY) !== '0'
  } catch {
    return true
  }
}

export function writeSidebarExpanded(expanded: boolean): void {
  try {
    window.localStorage.setItem(KEY, expanded ? '1' : '0')
  } catch {
    // A browser that refuses storage keeps the choice for this visit only.
  }
}
