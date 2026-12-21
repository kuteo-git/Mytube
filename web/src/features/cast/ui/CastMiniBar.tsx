import { Cast } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { mediaURL } from '@/shared/lib/media'
import { currentItem } from '../domain/cast'
import { useCast } from '../application/cast-context'
import { useLocation, useNavigate } from 'react-router-dom'
import { useProfileScope } from '@/features/identity/application/use-profile-scope'
import { useCastSessions } from '../application/queries'

/**
 * "Something is playing on a speaker", on every page, for whoever is in the
 * house: a session started on another phone is just as much this one's to
 * pause. Pressing it opens the remote.
 *
 * Above the page's bottom edge by `bottomOffset`, which the shell computes from
 * the tab bar and the miniplayer so the three never overlap.
 */
export function CastMiniBar({ bottomOffset }: { bottomOffset: number }) {
  const { t } = useTranslation()
  const { remoteSessionId, openRemote } = useCast()
  const { data: sessions } = useCastSessions()
  const me = useProfileScope()
  const navigate = useNavigate()
  const { pathname } = useLocation()
  const session = sessions?.[0]
  if (!session || remoteSessionId) return null
  const item = currentItem(session)
  // Gone on the watch page of the song it plays: that page is the remote.
  const mine = session.startedBy === me
  if (mine && item && decodeURIComponent(pathname) === `/watch/${item.videoId}`) return null
  // This profile's own cast opens the watch page, which is its remote, as the
  // phone's capsule does; another profile's opens the remote over the page.
  const open = () => (mine && item ? navigate(`/watch/${encodeURIComponent(item.videoId)}`) : openRemote(session.id))

  return (
    <button
      type="button"
      aria-label={t('cast.openRemote')}
      onClick={open}
      style={{ bottom: bottomOffset }}
      // Lit in the brand's red, its glow breathing, so a glance says the
      // house's speaker is playing and not this browser.
      className="cast-glow fixed left-1/2 z-[45] flex h-12 w-[min(28rem,calc(100%-2rem))] -translate-x-1/2 items-center gap-3 rounded-full border-[0.5px] border-brand/70 bg-surface px-3 text-left hover:bg-surface-hover"
    >
      <Cast size={18} className="shrink-0 text-brand" />
      {item && mediaURL(item.thumbnailUrl) && (
        <img src={mediaURL(item.thumbnailUrl)} alt="" className="h-8 w-14 shrink-0 rounded object-cover" />
      )}
      <span className="min-w-0 flex-1">
        <span className="block truncate text-sm text-text">{item?.title}</span>
        <span className="block truncate text-xs text-text-2">
          {session.state === 'paused'
            ? t('cast.pausedOn', { device: session.device.name })
            : t('cast.playingOn', { device: session.device.name })}
        </span>
      </span>
    </button>
  )
}
