import { SquarePlay } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { SettingsSection } from '@/features/settings/ui/SettingsSection'
import { ToggleRow } from '@/features/settings/ui/ToggleRow'
import { useClipsTab } from '../application/clip-prefs'

export function ClipsSettings({ headless = false }: { headless?: boolean }) {
  const { t } = useTranslation()
  const [offered, offer] = useClipsTab()
  return (
    <SettingsSection
      headless={headless}
      icon={<SquarePlay size={18} />}
      title={t('clips.settingsTitle')}
      description={t('clips.settingsMenu')}
    >
      <ToggleRow label={t('clips.settingsTab')} hint={t('clips.settingsTabHint')} on={offered} onChange={offer} />
    </SettingsSection>
  )
}
