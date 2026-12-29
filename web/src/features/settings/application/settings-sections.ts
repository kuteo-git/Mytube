import type { TranslationKey } from '@/shared/i18n/en'

/**
 * Every screen Settings opens onto, in menu order.
 *
 * One table because three places read it and must agree: the Settings menu
 * (desktop and phone), the route list, and the phone's back bar, which names
 * each screen. Proxy was once missing from the back bar's own copy, so on a
 * phone it opened untitled.
 *
 * The order is what you watch and hear first (the feed, the voice, the
 * translation), then the machinery behind it (disk, network), then what that
 * machinery has been doing, and the ranker's raw constants last.
 */
export const SETTINGS_SECTIONS = [
  { path: '/settings/feed', label: 'settings.feedMix.title', description: 'settingsMenu.feed' },
  { path: '/settings/narration', label: 'phoneSettings.narration', description: 'settingsMenu.narration' },
  { path: '/settings/translation', label: 'phoneSettings.translation', description: 'settingsMenu.translation' },
  { path: '/settings/search', label: 'agentSettings.title', description: 'settingsMenu.search' },
  { path: '/settings/tiktok', label: 'clips.settingsTitle', description: 'clips.settingsMenu' },
  { path: '/settings/plex', label: 'plexSettings.title', description: 'settingsMenu.plex' },
  { path: '/settings/storage', label: 'nav.storage', description: 'settingsMenu.storage' },
  { path: '/settings/proxy', label: 'proxySettings.title', description: 'settingsMenu.proxy' },
  { path: '/settings/activity', label: 'nav.activity', description: 'settingsMenu.activity' },
  { path: '/settings/advanced', label: 'phoneSettings.advanced', description: 'settingsMenu.advanced' },
] as const satisfies ReadonlyArray<{
  path: `/settings/${string}`
  label: TranslationKey
  description: TranslationKey
}>

export type SettingsPath = (typeof SETTINGS_SECTIONS)[number]['path']
