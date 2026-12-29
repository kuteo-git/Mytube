import { Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { ClipsEnd } from '../application/clip-feed'

const SAYS = {
  asking: 'clips.asking',
  'all-seen': 'clips.allSeen',
  'that-is-all': 'clips.thatIsAll',
  unreachable: 'clips.unreachable',
} as const satisfies Record<ClipsEnd, string>

/** The page after the last clip. */
export function ClipsEndPage({ end, onRetry }: { end: ClipsEnd; onRetry: () => void }) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-col items-center gap-3 px-8 text-center">
      {(end === 'asking' || end === 'all-seen') && <Loader2 size={28} className="animate-spin text-text-2" />}
      <p className="text-base font-medium">{t(SAYS[end])}</p>
      {end === 'all-seen' && <p className="text-sm text-text-2">{t('clips.allSeenDetail')}</p>}
      {end === 'unreachable' && (
        <button
          type="button"
          onClick={onRetry}
          className="pointer-events-auto rounded-full bg-surface px-4 py-2 text-sm font-medium hover:bg-surface-hover"
        >
          {t('common.retry')}
        </button>
      )}
    </div>
  )
}
