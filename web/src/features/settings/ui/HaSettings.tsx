import { CheckCircle2, House, Plus, Search, Trash2, TriangleAlert } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { useHaEntities, useHaSettings, useSaveHaSettings } from '@/features/settings/application/queries'
import { entityMatches, withDevice, type HaDevice } from '@/features/settings/domain/agent-tools'
import { ActionBar } from '@/features/settings/ui/ActionBar'
import { SettingRow, SettingsSection } from '@/features/settings/ui/SettingsSection'
import { ToggleRow } from '@/features/settings/ui/ToggleRow'

const INPUT =
  'min-w-0 flex-1 rounded-lg bg-surface-input px-3 py-2 text-sm outline-none ring-1 ring-line focus:ring-2 focus:ring-ring'
const BUTTON =
  'h-11 rounded-lg bg-surface-hover px-5 text-sm font-medium transition-colors duration-150 ease-out hover:bg-white/15 disabled:opacity-50'
const PICKED_AT_MOST = 50

/**
 * The household's Home Assistant for the search agent, set as R1 Control sets
 * it: the address and a token, the entities fetched and searched, and the
 * devices named as the house calls them. The agent sets a named device at
 * once; any other entity it can still find. The token never comes back from
 * the gateway: an empty field keeps the one stored.
 */
export function HaSettings({ headless = false }: { headless?: boolean } = {}) {
  const { t } = useTranslation()
  const { data: stored } = useHaSettings()
  const save = useSaveHaSettings()
  const fetchEntities = useHaEntities()

  const [url, setURL] = useState('')
  const [token, setToken] = useState('')
  const [asksFirst, setAsksFirst] = useState(false)
  const [devices, setDevices] = useState<HaDevice[]>([])
  const [query, setQuery] = useState('')
  const [picking, setPicking] = useState(false)
  const [typed, setTyped] = useState<HaDevice>({ location: '', name: '', entityId: '' })

  useEffect(() => {
    if (!stored) return
    setURL(stored.url)
    setAsksFirst(stored.configured && !stored.actsAtOnce)
    setDevices(stored.devices)
  }, [stored])

  const named = useMemo(() => new Map(devices.map((d) => [d.entityId, d.name])), [devices])
  const entities = fetchEntities.data?.entities ?? []
  const matches = useMemo(
    () => entities.filter((e) => entityMatches(e, query, named.get(e.entityId))),
    [entities, query, named],
  )

  const ask = (open: boolean) => {
    setPicking(open)
    fetchEntities.mutate({ url, token })
  }
  const edit = (i: number, change: Partial<HaDevice>) =>
    setDevices((all) => all.map((d, at) => (at === i ? { ...d, ...change } : d)))
  const addTyped = () => {
    if (!typed.entityId.includes('.') || !typed.name.trim()) return
    setDevices((all) => (all.some((d) => d.entityId === typed.entityId.trim()) ? all : [...all, { ...typed, entityId: typed.entityId.trim() }]))
    setTyped({ location: '', name: '', entityId: '' })
  }

  const result = fetchEntities.data
  return (
    <SettingsSection
      headless={headless}
      icon={<House size={18} />}
      title={t('haSettings.title')}
      description={t('haSettings.description')}
    >
      <SettingRow label={t('haSettings.address')}>
        <input
          className={`${INPUT} font-mono`}
          value={url}
          placeholder="http://10.25.113.113:8123"
          aria-label={t('haSettings.address')}
          spellCheck={false}
          autoComplete="off"
          onChange={(e) => setURL(e.target.value)}
        />
      </SettingRow>
      <SettingRow
        label={t('haSettings.token')}
        hint={stored?.hasToken ? t('ui.keyStored', { hint: stored.tokenHint }) : t('haSettings.tokenHint')}
      >
        <input
          className={`${INPUT} font-mono`}
          type="password"
          value={token}
          placeholder={stored?.hasToken ? '••••••••' : 'eyJ…'}
          aria-label={t('haSettings.token')}
          spellCheck={false}
          autoComplete="off"
          onChange={(e) => setToken(e.target.value)}
        />
      </SettingRow>
      <ToggleRow
        label={t('haSettings.asksFirst')}
        hint={t('haSettings.asksFirstHint')}
        on={asksFirst}
        onChange={setAsksFirst}
      />

      <ActionBar>
        <button type="button" className={BUTTON} disabled={fetchEntities.isPending || !url.trim()} onClick={() => ask(false)}>
          {fetchEntities.isPending && !picking ? t('ui.testing') : t('ui.test')}
        </button>
        <button type="button" className={BUTTON} disabled={fetchEntities.isPending || !url.trim()} onClick={() => ask(true)}>
          {fetchEntities.isPending && picking ? t('haSettings.fetching') : t('haSettings.fetch')}
        </button>
      </ActionBar>

      {fetchEntities.isError && (
        <p className="flex items-center gap-2 text-sm text-brand" role="alert">
          <TriangleAlert size={16} aria-hidden="true" />
          {t('haSettings.notAnswering', { error: fetchEntities.error.message })}
        </p>
      )}
      {result && (
        <p className="flex items-center gap-2 text-sm" role="status">
          <CheckCircle2 size={16} className="text-green-400" aria-hidden="true" />
          {t('haSettings.answered', { count: result.entities.length, ms: result.ms })}
        </p>
      )}

      {picking && result && (
        <div className="flex flex-col gap-2 rounded-lg bg-surface-input p-3">
          <label className="flex items-center gap-2">
            <Search size={16} className="text-text-2" aria-hidden="true" />
            <input
              className={INPUT}
              value={query}
              placeholder={t('haSettings.searchPlaceholder')}
              aria-label={t('haSettings.searchPlaceholder')}
              onChange={(e) => setQuery(e.target.value)}
            />
          </label>
          <ul className="flex max-h-80 flex-col overflow-y-auto">
            {matches.slice(0, PICKED_AT_MOST).map((entity) => {
              const has = named.has(entity.entityId)
              return (
                <li key={entity.entityId} className="flex items-center gap-3 border-b border-line py-2 last:border-0">
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-sm">{entity.name}</span>
                    <span className="block truncate font-mono text-xs text-text-2">
                      {entity.entityId} · {entity.state}
                      {entity.area && ` · ${entity.area}`}
                    </span>
                  </span>
                  <button
                    type="button"
                    disabled={has}
                    onClick={() => setDevices((all) => withDevice(all, entity))}
                    className="h-9 shrink-0 rounded-lg bg-surface-hover px-3 text-sm transition-colors duration-150 ease-out hover:bg-white/15 disabled:opacity-50"
                  >
                    {has ? t('haSettings.added') : t('haSettings.add')}
                  </button>
                </li>
              )
            })}
          </ul>
          {matches.length > PICKED_AT_MOST && (
            <p className="text-xs text-text-2">{t('haSettings.more', { count: matches.length - PICKED_AT_MOST })}</p>
          )}
        </div>
      )}

      <h3 className="pt-2 text-sm font-medium">{t('haSettings.devices', { count: devices.length })}</h3>
      <p className="text-xs text-text-2">{t('haSettings.devicesHint')}</p>
      <ul className="flex flex-col gap-2">
        {devices.map((device, i) => (
          <li key={device.entityId} className="flex flex-wrap items-center gap-2">
            <input
              className={`${INPUT} max-w-40`}
              value={device.location}
              placeholder={t('haSettings.location')}
              aria-label={t('haSettings.location')}
              onChange={(e) => edit(i, { location: e.target.value })}
            />
            <input
              className={INPUT}
              value={device.name}
              placeholder={t('haSettings.name')}
              aria-label={t('haSettings.name')}
              onChange={(e) => edit(i, { name: e.target.value })}
            />
            <span className="w-full truncate font-mono text-xs text-text-2 min-[700px]:w-56">{device.entityId}</span>
            <button
              type="button"
              aria-label={t('haSettings.remove', { name: device.name })}
              onClick={() => setDevices((all) => all.filter((_, at) => at !== i))}
              className="grid h-11 w-11 shrink-0 place-items-center rounded-lg bg-surface-hover text-text-2 transition-colors duration-150 ease-out hover:text-text"
            >
              <Trash2 size={16} />
            </button>
          </li>
        ))}
      </ul>

      <div className="flex flex-wrap items-center gap-2">
        <input
          className={`${INPUT} max-w-40`}
          value={typed.location}
          placeholder={t('haSettings.location')}
          aria-label={t('haSettings.location')}
          onChange={(e) => setTyped({ ...typed, location: e.target.value })}
        />
        <input
          className={INPUT}
          value={typed.name}
          placeholder={t('haSettings.name')}
          aria-label={t('haSettings.name')}
          onChange={(e) => setTyped({ ...typed, name: e.target.value })}
        />
        <input
          className={`${INPUT} font-mono`}
          value={typed.entityId}
          placeholder="switch.kit_light_1"
          aria-label={t('haSettings.entity')}
          spellCheck={false}
          onChange={(e) => setTyped({ ...typed, entityId: e.target.value })}
        />
        <button
          type="button"
          aria-label={t('haSettings.addTyped')}
          disabled={!typed.entityId.includes('.') || !typed.name.trim()}
          onClick={addTyped}
          className="grid h-11 w-11 shrink-0 place-items-center rounded-lg bg-surface-hover text-text-2 transition-colors duration-150 ease-out hover:text-text disabled:opacity-50"
        >
          <Plus size={16} />
        </button>
      </div>

      <ActionBar>
        <button
          type="button"
          disabled={save.isPending || !url.trim()}
          onClick={() =>
            save.mutate({ url, token, actsAtOnce: !asksFirst, devices }, { onSuccess: () => setToken('') })
          }
          className="h-11 rounded-lg bg-invert-bg px-5 text-sm font-medium text-invert-text transition-opacity duration-150 ease-out hover:opacity-90 disabled:opacity-50"
        >
          {save.isPending ? t('ui.saving') : t('common.save')}
        </button>
      </ActionBar>
      {save.isError && <p className="text-xs text-brand">{save.error.message}</p>}
      {save.isSuccess && !save.isPending && <p className="text-xs text-text-2">{t('haSettings.saved')}</p>}
    </SettingsSection>
  )
}
