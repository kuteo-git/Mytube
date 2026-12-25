import { useEffect, useState } from 'react'
import { Gauge } from 'lucide-react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { apiJSON } from '@/shared/api/http'
import { ActionBar } from './ActionBar'
import { SettingsSection } from './SettingsSection'

const GB = 1024 ** 3

interface CacheSettings {
  budgetBytes: number
}

/** The one limit on everything kept on the disk. The catalog reads it as it
 *  sweeps, so it needs no restart. */
export function CacheBudgetSettings() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [stored, setStored] = useState<number | null>(null)
  const [size, setSize] = useState('')
  const [status, setStatus] = useState<{ ok: boolean; text: string } | null>(null)

  const show = (s: CacheSettings) => {
    const gb = Math.round((s.budgetBytes / GB) * 10) / 10
    setStored(gb)
    setSize(String(gb))
  }

  useEffect(() => {
    apiJSON<CacheSettings>('/api/settings/storage')
      .then(show)
      .catch(() => setStatus({ ok: false, text: t('settings.storage.couldNotRead') }))
  }, [t])

  const gb = Number(size)
  const valid = size.trim() !== '' && Number.isFinite(gb) && gb >= 1

  const save = async () => {
    setStatus(null)
    try {
      show(
        await apiJSON<CacheSettings>('/api/settings/storage', {
          method: 'POST',
          body: JSON.stringify({ budgetBytes: Math.round(gb * GB) }),
        }),
      )
      setStatus({ ok: true, text: t('settings.storage.budgetSaved') })
      void queryClient.invalidateQueries({ queryKey: ['storage'] })
    } catch {
      setStatus({ ok: false, text: t('settings.storage.budgetFailed') })
    }
  }

  return (
    <SettingsSection
      icon={<Gauge size={18} />}
      title={t('settings.storage.budgetTitle')}
      description={t('settings.storage.budgetDescription')}
    >
      <div>
        <label className="block text-sm text-text-2" htmlFor="cache-budget">
          {t('settings.storage.budgetSize')}
        </label>
        <input
          id="cache-budget"
          type="number"
          inputMode="decimal"
          min={1}
          value={size}
          disabled={stored === null}
          onChange={(e) => {
            setSize(e.target.value)
            setStatus(null)
          }}
          className="mt-1 w-32 rounded-lg bg-surface-input p-3 text-sm tabular-nums field"
        />
        {stored !== null && !valid && (
          <p role="alert" className="pt-2 text-sm text-brand">
            {t('settings.storage.budgetInvalid')}
          </p>
        )}
      </div>
      <ActionBar>
        <button
          type="button"
          onClick={() => void save()}
          disabled={!valid || gb === stored}
          className="rounded-full bg-brand px-4 py-2 text-sm font-medium text-white transition-colors duration-150 ease-out disabled:opacity-60"
        >
          {t('common.save')}
        </button>
        {status && (
          <span
            role={status.ok ? 'status' : 'alert'}
            className={status.ok ? 'text-sm text-text-2' : 'text-sm text-brand'}
          >
            {status.text}
          </span>
        )}
      </ActionBar>
    </SettingsSection>
  )
}
