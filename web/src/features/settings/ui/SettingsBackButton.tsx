import { ArrowLeft } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'
import { navigateBack } from '@/shared/ui/PageLink'
import { usePlayer } from '@/features/watch/application/player-context'

/**
 * A desktop Settings screen's way back to the menu, or to the screen it hangs under. A phone gets the shell's
 * back bar instead (bare-screens.ts).
 */
export function SettingsBackButton({ fallback = '/settings' }: { fallback?: string }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const { isMobile } = usePlayer()
  if (isMobile) return null
  return (
    <button
      type="button"
      onClick={() => navigateBack(navigate, fallback)}
      className="-ml-2 flex h-10 items-center gap-2 rounded-full px-2 text-sm text-text-2
                 transition-colors duration-150 ease-out hover:bg-surface-hover hover:text-text"
    >
      <ArrowLeft size={20} />
      {t('common.back')}
    </button>
  )
}
