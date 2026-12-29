/** The caption language this browser shows, or null for none: a video's and a TikTok clip's alike. */
const KEY = 'yt-player-captions'

export function loadCaptions(): string | null {
  return window.localStorage.getItem(KEY) || null
}

export function saveCaptions(language: string | null) {
  if (language) window.localStorage.setItem(KEY, language)
  else window.localStorage.removeItem(KEY)
}
