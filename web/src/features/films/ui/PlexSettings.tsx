import { CheckCircle2, Clapperboard, TriangleAlert } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { useForgetPlex, usePlexStatus, useSavePlex } from '@/features/films/application/queries'
import type { PlexRefusal } from '@/features/films/domain/film'
import { plexRefusalOf } from '@/features/films/infrastructure/filmsRepository'
import { ActionBar } from '@/features/settings/ui/ActionBar'
import { SettingRow, SettingsSection } from '@/features/settings/ui/SettingsSection'
import type { TranslationKey } from '@/shared/i18n/en'

const INPUT =
  'min-w-0 flex-1 rounded-lg bg-surface-input px-3 py-2 font-mono text-sm outline-none ring-1 ring-line focus:ring-2 focus:ring-ring'

const REFUSAL: Record<PlexRefusal, TranslationKey> = {
  address: 'plexSettings.refusedAddress',
  token: 'plexSettings.refusedToken',
  unreachable: 'plexSettings.unreachable',
  other: 'plexSettings.failed',
}

/**
 * The household's Plex, kept by the gateway (data/plex.json). The gateway asks
 * Plex before it saves, and never sends the token back: an empty token field
 * keeps the one saved.
 */
export function PlexSettings({ headless = false }: { headless?: boolean } = {}) {
  const { t } = useTranslation()
  const { data: status } = usePlexStatus()
  const save = useSavePlex()
  const forget = useForgetPlex()
  const [url, setURL] = useState('')
  const [token, setToken] = useState('')

  useEffect(() => {
    if (status) setURL(status.url)
  }, [status])

  const statusLine = !status?.url
    ? t('plexSettings.notSet')
    : status.connected
      ? t('plexSettings.connected')
      : t('plexSettings.notAnswering')

  return (
    <SettingsSection
      headless={headless}
      icon={<Clapperboard size={18} />}
      title={t('plexSettings.title')}
      description={t('plexSettings.description')}
    >
      <p className="flex items-center gap-2 text-sm" role="status">
        {status?.connected ? (
          <CheckCircle2 size={16} className="text-green-400" aria-hidden="true" />
        ) : (
          <TriangleAlert size={16} className="text-text-2" aria-hidden="true" />
        )}
        {statusLine}
      </p>

      <SettingRow label={t('plexSettings.address')} hint={t('plexSettings.addressHint')}>
        <input
          className={INPUT}
          value={url}
          placeholder="http://127.0.0.1:32400"
          aria-label={t('plexSettings.address')}
          spellCheck={false}
          autoComplete="off"
          onChange={(e) => setURL(e.target.value)}
        />
      </SettingRow>

      <SettingRow label={t('plexSettings.token')} hint={t('plexSettings.tokenHint')}>
        <input
          className={INPUT}
          type="password"
          value={token}
          placeholder={status?.hasToken ? t('plexSettings.tokenSaved') : ''}
          aria-label={t('plexSettings.token')}
          spellCheck={false}
          autoComplete="off"
          onChange={(e) => setToken(e.target.value)}
        />
      </SettingRow>

      {save.isError && (
        <p className="text-sm text-brand" role="alert">
          {t(REFUSAL[plexRefusalOf(save.error)])}
        </p>
      )}

      <ActionBar>
        <button
          type="button"
          disabled={save.isPending || url.trim() === ''}
          onClick={() => save.mutate({ url, token }, { onSuccess: () => setToken('') })}
          className="h-11 rounded-lg bg-invert-bg px-5 text-sm font-medium text-invert-text transition-opacity duration-150 ease-out hover:opacity-90 disabled:opacity-50"
        >
          {save.isPending ? t('ui.saving') : t('common.save')}
        </button>
        {status?.url && (
          <button
            type="button"
            disabled={forget.isPending}
            onClick={() =>
              forget.mutate(undefined, {
                onSuccess: () => {
                  setURL('')
                  setToken('')
                  save.reset()
                },
              })
            }
            className="h-11 rounded-lg bg-surface-hover px-5 text-sm font-medium transition-colors duration-150 ease-out hover:bg-white/15 disabled:opacity-50"
          >
            {t('plexSettings.disconnect')}
          </button>
        )}
      </ActionBar>
    </SettingsSection>
  )
}
