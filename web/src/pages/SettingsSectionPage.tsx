import type { ReactNode } from 'react'
import { AdvancedSettings } from '@/features/settings/ui/AdvancedSettings'
import { ProfileSettings } from '@/features/identity/ui/ProfileSettings'
import { YouTubeAccountSettings } from '@/features/settings/ui/YouTubeAccountSettings'
import { FeedMixSettings } from '@/features/settings/ui/FeedMixSettings'
import { usePlayer } from '@/features/watch/application/player-context'
import { ColdTranslateSettings, NarrationSettings, TranslationSettings } from './SettingsPage'
import { ProxySettings } from '@/features/settings/ui/ProxySettings'
import { SettingsBackButton } from '@/features/settings/ui/SettingsBackButton'
import { PlexSettings } from '@/features/films/ui/PlexSettings'
import { AgentSettings } from '@/features/settings/ui/AgentSettings'
import { AgentToolsSettings } from '@/features/settings/ui/AgentToolsSettings'
import { HaSettings } from '@/features/settings/ui/HaSettings'

/**
 * One screen of Settings, opened from its menu.
 *
 * On a phone the shell draws the back bar and names the screen (bare-screens.ts),
 * so the panels go headless. A desktop has no such bar, so the screen draws its
 * own back arrow and the panels keep their headings.
 */
function SettingsScreen({ children }: { children: ReactNode }) {
  const { isMobile } = usePlayer()
  if (isMobile) return <div className="px-4 pb-16">{children}</div>
  return (
    <div className="mx-auto max-w-3xl px-4 py-6 min-[700px]:px-6">
      <SettingsBackButton />
      {children}
    </div>
  )
}

export function FeedSettingsPage() {
  const { isMobile } = usePlayer()
  return (
    <SettingsScreen>
      <FeedMixSettings headless={isMobile} />
    </SettingsScreen>
  )
}

export function NarrationSettingsPage() {
  const { isMobile } = usePlayer()
  return (
    <SettingsScreen>
      <NarrationSettings headless={isMobile} />
    </SettingsScreen>
  )
}

/** Hot and cold together: two ways the same Vietnamese track gets written. */
export function TranslationSettingsPage() {
  const { isMobile } = usePlayer()
  return (
    <SettingsScreen>
      <TranslationSettings headless={isMobile} />
      {/* Always with its heading: on a phone it is the second panel on a
          screen the back bar names after the first. */}
      <ColdTranslateSettings />
    </SettingsScreen>
  )
}

export function ProxySettingsPage() {
  const { isMobile } = usePlayer()
  return (
    <SettingsScreen>
      <ProxySettings headless={isMobile} />
    </SettingsScreen>
  )
}

export function PlexSettingsPage() {
  const { isMobile } = usePlayer()
  return (
    <SettingsScreen>
      <PlexSettings headless={isMobile} />
    </SettingsScreen>
  )
}

export function AdvancedSettingsPage() {
  const { isMobile } = usePlayer()
  return (
    <SettingsScreen>
      <AdvancedSettings headless={isMobile} />
    </SettingsScreen>
  )
}

/**
 * The two account screens, which are reached on a desktop as well as a phone.
 *
 * `headless` follows the device, and that is not a style choice: the back bar
 * that names a bare screen is drawn only when the phone chrome is hidden
 * (`chromeHidden` is mobile-only), so a desktop rendering these headless gets a
 * panel with no title on it at all. The four /settings/* siblings can stay
 * unconditionally headless — the desktop reaches those through the Settings
 * page, which shows them under its own headings. These two are on the rail.
 */
export function ProfileSettingsPage() {
  const { isMobile } = usePlayer()
  return (
    <div className="mx-auto max-w-3xl px-4 pb-16">
      <ProfileSettings headless={isMobile} />
    </div>
  )
}

export function YouTubeAccountPage() {
  const { isMobile } = usePlayer()
  return (
    <div className="mx-auto max-w-3xl px-4 pb-16">
      <YouTubeAccountSettings headless={isMobile} />
    </div>
  )
}

export function SearchSettingsPage() {
  const { isMobile } = usePlayer()
  return (
    <SettingsScreen>
      <AgentSettings headless={isMobile} />
      <AgentToolsSettings headless={isMobile} />
      <HaSettings headless={isMobile} />
    </SettingsScreen>
  )
}
