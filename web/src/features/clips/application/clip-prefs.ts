import { useSyncExternalStore } from 'react'
import { isTranslationStyle, type TranslationStyle } from '@/features/watch/domain/translation-style'

const TAB_KEY = 'yt-tiktok-tab-v1'
const FILL_KEY = 'yt-clips-fill-v1'
const STYLE_KEY = 'yt-clips-style-v1'

const listeners = new Set<() => void>()
const tabOffered = () => window.localStorage.getItem(TAB_KEY) !== 'off'

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

/** Whether TikTok has its entry in the navigation, in this browser. */
export function useClipsTab(): [boolean, (offered: boolean) => void] {
  return [
    useSyncExternalStore(subscribe, tabOffered),
    (offered) => {
      window.localStorage.setItem(TAB_KEY, offered ? 'on' : 'off')
      listeners.forEach((listener) => listener())
    },
  ]
}

/** Whether a clip fills a phone's screen, as two fingers last left one. */
export const loadFill = () => window.localStorage.getItem(FILL_KEY) !== 'whole'
export const saveFill = (fill: boolean) => window.localStorage.setItem(FILL_KEY, fill ? 'fill' : 'whole')

/** The voice every clip's translation is read in: the draft until one is chosen. */
export function loadClipStyle(): TranslationStyle {
  const stored = window.localStorage.getItem(STYLE_KEY)
  return isTranslationStyle(stored) ? stored : 'draft'
}
export const saveClipStyle = (style: TranslationStyle) => window.localStorage.setItem(STYLE_KEY, style)
