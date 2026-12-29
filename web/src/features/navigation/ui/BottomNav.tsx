import clsx from 'clsx'
import { Clapperboard, Clock, Home, Settings, SquarePlay, Users } from 'lucide-react'
import type { ComponentType } from 'react'
import {} from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import type { TranslationKey } from '@/shared/i18n/en'
import { TabLink } from '@/shared/ui/PageLink'
import { useFilmsOffered } from '@/features/films/application/queries'
import { useClipsTab } from '@/features/clips/application/clip-prefs'

/**
 * The mobile shell's navigation, replacing the sidebar rail below the breakpoint.
 *
 * Six entries at most, every one with a real route. youtube's own bar carries Shorts,
 * Subscriptions and You, none of which exist here — putting them in would be
 * exactly the dead button the charter forbids, so the bar reflects this app
 * rather than that one.
 *
 * Six is the ceiling rather than a coincidence: across 390px that leaves each
 * target 65px wide and 56 tall, and a seventh would no longer fit its label on
 * a 360px screen. What is here is what the bar is *for*, the places you move
 * between while browsing. Everything else was moved to the top of Settings
 * rather than being stranded: Storage, Activity, and now Saved.
 *
 * Saved is the one worth justifying, since it is content rather than a
 * diagnostic. It is a list you go to when you have decided to watch something
 * you kept, which is a deliberate act like opening Settings — not a place you
 * pass through on the way to somewhere else, the way Home and Subscriptions
 * and History are.
 *
 * Subscriptions earns its place because a phone has no sidebar, and without it
 * the only route to a channel was to find one of its videos and tap through —
 * a poor way to answer "what has this channel posted", which is the question
 * following a channel is for.
 */
type Item = { icon: ComponentType<{ size?: number }>; label: TranslationKey; to: string }

const ITEMS: Item[] = [
  { icon: Home, label: 'nav.home', to: '/' },
  { icon: Users, label: 'nav.subscriptions', to: '/subscriptions' },
  { icon: Clock, label: 'nav.history', to: '/history' },
  { icon: Settings, label: 'nav.settings', to: '/settings' },
]

/**
 * Films, as on the phone app's bar, only while the server's Plex answers.
 */
const FILMS: Item = { icon: Clapperboard, label: 'nav.films', to: '/films' }

/** TikTok's short clips, after Home; a switch in Settings takes it away. */
const CLIPS: Item = { icon: SquarePlay, label: 'nav.tiktok', to: '/tiktok' }

/**
 * @param opacity 1 normally. Below that only while the watch layer is being
 * dragged away: the bar belongs to the page underneath, so it arrives at the
 * same rate that page is revealed. Hidden from assistive technology and from
 * the pointer while it is on its way in, because a control at a third of its
 * opacity is not yet a control.
 * @param overClip on the TikTok page, where the bar lies on the clip and goes
 * away with the rest of what does.
 */
export function BottomNav({ opacity = 1, overClip }: { opacity?: number; overClip?: { away: boolean } }) {
  const { t } = useTranslation()
  const arriving = opacity < 1
  const filmsOffered = useFilmsOffered()
  const [clipsOffered] = useClipsTab()
  const [home, ...rest] = ITEMS
  const items = [home, ...(clipsOffered ? [CLIPS] : []), ...(filmsOffered ? [FILMS] : []), ...rest]
  return (
    <nav
      className={clsx(
        'fixed inset-x-0 bottom-0 z-50 flex h-14 items-stretch border-t border-white/10 min-[700px]:hidden',
        overClip
          ? 'bg-bg/70 backdrop-blur-md transition-[translate,opacity,visibility] duration-200 ease-out'
          : 'bg-bg',
        overClip?.away && 'invisible translate-y-full opacity-0',
      )}
      // The bar is its own 3.5rem and nothing more.
      //
      // It used to grow by `--safe-bottom` and pad the labels clear of the home
      // indicator — 34pt on this phone, which is most of a second tab bar of
      // empty space below the labels, and it read as a gap under the app rather
      // than as clearance. The indicator is a thin translucent line that the
      // system draws *over* whatever is beneath it; it does not need a band
      // reserved for it, and the icons sit above the line it occupies.
      //
      // What the inset is genuinely for is content that would be *cut off* or
      // made untappable at the very edge. These are 3.5rem tap targets whose
      // labels end well above it, so the trade is the bottom few points of a
      // target against a permanent stripe of nothing on every screen.
      style={{
        opacity,
        pointerEvents: arriving ? 'none' : undefined,
      }}
      aria-hidden={opacity === 0 ? true : undefined}
      aria-label={t('ui.main')}
    >
      {items.map(({ icon: Icon, label, to }) => (
        <TabLink
          key={to}
          to={to}
          end={to === '/'}
          className={({ isActive }) =>
            clsx(
              'flex flex-1 flex-col items-center justify-center gap-1 text-[10px]',
              isActive ? 'text-text-1' : 'text-text-2',
            )
          }
        >
          <Icon size={20} />
          <span>{t(label)}</span>
        </TabLink>
      ))}
    </nav>
  )
}
