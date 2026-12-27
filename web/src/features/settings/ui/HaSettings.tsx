import clsx from 'clsx'
import { ChevronRight, Plus, Search, Trash2 } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  useHaEntities,
  useHaSettings,
  useSaveHaDevices,
  useSaveHaSettings,
  useSwitchHa,
  useTryHa,
} from '@/features/settings/application/queries'
import { healthOf, type ServiceFailure } from '@/features/settings/domain/agent-services'
import {
  devicesChanged,
  entityMatches,
  withDevice,
  type HaDevice,
  type HaSettings as Settings,
} from '@/features/settings/domain/ha-devices'
import { useDraft } from '@/features/settings/application/useDraft'
import { ActionBar } from '@/features/settings/ui/ActionBar'
import { ActionButton, BareSwitch, Dot, Field, HealthLine, Problem } from '@/features/settings/ui/service-parts'
import { useErrorWords, useFailureWords } from '@/features/settings/ui/service-words'

const INPUT = 'min-w-0 rounded-lg bg-surface-input px-3 py-2 text-sm field'
const ICON_BUTTON =
  'grid h-11 w-11 shrink-0 place-items-center rounded-lg text-text-2 transition-colors duration-150 ease-out hover:bg-surface-hover hover:text-text disabled:opacity-50'
const PICKED_AT_MOST = 50

/** One switch for all of Home Assistant, in the page's title row. */
export function HaSwitch() {
  const { t } = useTranslation()
  const { data } = useHaSettings()
  const turn = useSwitchHa()
  return (
    <BareSwitch
      label={t('smartHome.use')}
      on={data?.enabled ?? false}
      disabled={!data?.configured || turn.isPending}
      onChange={(next) => turn.mutate(next)}
    />
  )
}

/**
 * The household's Home Assistant: where it is, what is sent with each
 * request, and the devices named as the house calls them, the only ones the
 * agent reads or changes.
 */
export function HaSettings() {
  const { t } = useTranslation()
  const { data, isError, checking } = useHaSettings()
  if (isError) {
    return (
      <div className="mt-4">
        <Problem>{t('agentServices.couldNotLoad')}</Problem>
      </div>
    )
  }
  if (!data) return <div className="mt-4 h-64 animate-pulse rounded-xl bg-surface" />
  return <Loaded kept={data} checking={checking} />
}

function Loaded({ kept, checking }: { kept: Settings; checking: boolean }) {
  const { t } = useTranslation()
  const [{ url, headers }, setAddress] = useDraft({ url: kept.url, headers: kept.headers })
  const save = useSaveHaSettings()
  const test = useTryHa()
  const { fix } = useFailureWords()
  const wrong = (failure: ServiceFailure) =>
    failure.status === 401 || failure.status === 403 ? t('smartHome.wrongToken', { status: failure.status }) : fix(failure)
  const errorWords = useErrorWords()
  const busy = save.isPending || test.isPending
  const error = save.error ?? test.error

  return (
    <>
      <p className="mt-1 text-sm leading-relaxed text-text-2">{t('smartHome.description')}</p>
      <section className="mt-4 flex flex-col gap-4 rounded-xl bg-surface p-4">
        {kept.enabled && kept.failure && <Problem>{wrong(kept.failure)}</Problem>}
        <Field
          label={t('smartHome.address')}
          mono
          inputMode="url"
          value={url}
          readOnly={save.isPending}
          placeholder="http://homeassistant.local:8123"
          onChange={(e: { target: { value: string } }) => setAddress((now) => ({ ...now, url: e.target.value }))}
        />
        <Field
          label={t('agentServices.header')}
          rows={2}
          mono
          value={headers}
          readOnly={save.isPending}
          placeholder={t('smartHome.headerExample')}
          hint={t('smartHome.headerHint')}
          onChange={(e: { target: { value: string } }) => setAddress((now) => ({ ...now, headers: e.target.value }))}
        />
        <ActionBar>
          <ActionButton
            label={t('ui.test')}
            busyLabel={t('agentServices.trying')}
            busy={test.isPending}
            disabled={busy || !url.trim()}
            onClick={() => {
              save.reset()
              test.mutate({ url, headers })
            }}
          />
          <ActionButton
            tone="main"
            label={t('common.save')}
            busyLabel={t('ui.saving')}
            busy={save.isPending}
            disabled={busy || !url.trim()}
            onClick={() => {
              test.reset()
              save.mutate({ url, headers }, {
                onSuccess: (saved) => setAddress({ url: saved.url, headers: saved.headers }),
              })
            }}
          />
          {save.isSuccess && !busy && <p className="text-xs text-text-2">{t('agentServices.saved')}</p>}
        </ActionBar>
        {error && <Problem>{errorWords(error)}</Problem>}
        {test.data?.failure && <Problem>{wrong(test.data.failure)}</Problem>}
        {test.data && !test.data.failure && (
          <p role="status" className="flex items-center gap-1.5 text-sm">
            <Dot health="good" />
            {t('smartHome.answered', { ms: test.data.ms })}
          </p>
        )}
        {kept.configured && (
          <HealthLine health={healthOf(kept)} failure={kept.failure} checkedAt={kept.checkedAt} checking={checking} />
        )}
      </section>
      <Devices kept={kept.devices} ready={kept.configured} address={{ url, headers }} />
    </>
  )
}

function Devices({
  kept,
  ready,
  address,
}: {
  kept: HaDevice[]
  /** Whether an address was saved: devices are picked from it. */
  ready: boolean
  address: { url: string; headers: string }
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [devices, setDevices] = useDraft(kept)
  const [picking, setPicking] = useState(false)
  const save = useSaveHaDevices()
  const errorWords = useErrorWords()
  const edit = (entityId: string, change: Partial<HaDevice>) =>
    setDevices((all) => all.map((d) => (d.entityId === entityId ? { ...d, ...change } : d)))
  const changed = devicesChanged(devices, kept)
  const nameless = devices.some((d) => !d.name.trim())

  return (
    <section className="mt-4 overflow-hidden rounded-xl bg-surface">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((o) => !o)}
        className="flex min-h-16 w-full items-center gap-1 py-2.5 pl-1.5 pr-4 text-left transition-colors duration-150 ease-out hover:bg-surface-hover"
      >
        <ChevronRight
          size={20}
          aria-hidden="true"
          className={clsx('mx-1.5 shrink-0 text-text-2 transition-transform duration-150 ease-out', open && 'rotate-90')}
        />
        <span className="min-w-0 flex-1">
          <span className="block text-[15px]">{t('smartHome.devices')}</span>
          <span className="block text-xs text-text-2">
            {kept.length > 0 ? t('smartHome.onlyThese', { count: kept.length }) : t('smartHome.noDevices')}
          </span>
        </span>
      </button>

      {open && (
        <div className="px-4 pb-5">
          <fieldset disabled={save.isPending} className="min-w-0">
            <ul>
              {devices.map((device) => (
                <li
                  key={device.entityId}
                  className="grid grid-cols-[7.5rem_1fr_2.75rem] items-center gap-x-2 gap-y-1.5 border-t border-line py-2.5 min-[700px]:grid-cols-[9rem_1fr_15rem_2.75rem]"
                >
                  <input
                    className={INPUT}
                    value={device.location}
                    placeholder={t('smartHome.location')}
                    aria-label={t('smartHome.location')}
                    onChange={(e) => edit(device.entityId, { location: e.target.value })}
                  />
                  <input
                    className={INPUT}
                    value={device.name}
                    placeholder={t('smartHome.name')}
                    aria-label={t('smartHome.name')}
                    onChange={(e) => edit(device.entityId, { name: e.target.value })}
                  />
                  <span className="col-span-2 col-start-1 row-start-2 truncate font-mono text-xs text-text-2 min-[700px]:col-span-1 min-[700px]:col-start-3 min-[700px]:row-start-1">
                    {device.entityId}
                  </span>
                  <button
                    type="button"
                    aria-label={t('smartHome.remove', { name: device.name })}
                    onClick={() => setDevices((all) => all.filter((d) => d.entityId !== device.entityId))}
                    className={clsx(ICON_BUTTON, 'col-start-3 row-start-1 min-[700px]:col-start-4')}
                  >
                    <Trash2 size={18} />
                  </button>
                </li>
              ))}
            </ul>
            {picking && <DevicePicker address={address} devices={devices} onChange={setDevices} />}
          </fieldset>
          <div className="mt-4">
            <ActionBar>
              <ActionButton
                label={t('smartHome.addDevice')}
                icon={<Plus size={16} aria-hidden="true" />}
                disabled={!ready || picking || save.isPending}
                onClick={() => setPicking(true)}
              />
              <ActionButton
                tone="main"
                label={t('common.save')}
                busyLabel={t('ui.saving')}
                busy={save.isPending}
                disabled={!ready || !changed || nameless || save.isPending}
                onClick={() =>
                  save.mutate(devices, {
                    onSuccess: (saved) => {
                      setDevices(saved.devices)
                      setPicking(false)
                    },
                  })
                }
              />
              {changed ? (
                <p className="text-xs text-text-2">{t(nameless ? 'smartHome.nameless' : 'smartHome.unsaved')}</p>
              ) : (
                save.isSuccess && <p className="text-xs text-text-2">{t('agentServices.saved')}</p>
              )}
            </ActionBar>
          </div>
          {save.isError && (
            <div className="mt-3">
              <Problem>{errorWords(save.error)}</Problem>
            </div>
          )}
          <p className="mt-3 text-xs text-text-2">{ready ? t('smartHome.emptyMeansNone') : t('smartHome.addressFirst')}</p>
        </div>
      )}
    </section>
  )
}

/** Home Assistant's own entities to choose from, and a row for one typed. */
function DevicePicker({
  address,
  devices,
  onChange,
}: {
  address: { url: string; headers: string }
  devices: HaDevice[]
  onChange: (next: HaDevice[]) => void
}) {
  const { t } = useTranslation()
  const entities = useHaEntities()
  const errorWords = useErrorWords()
  const [query, setQuery] = useState('')
  const [typed, setTyped] = useState<HaDevice>({ location: '', name: '', entityId: '' })

  const { mutate } = entities
  // Asked for as the picker opens, not again as the address is typed over.
  useEffect(() => {
    mutate(address)
    // oxlint-disable-next-line react-hooks/exhaustive-deps
  }, [mutate])

  const named = useMemo(() => new Map(devices.map((d) => [d.entityId, d.name])), [devices])
  const matches = useMemo(
    () => (entities.data ?? []).filter((e) => entityMatches(e, query, named.get(e.entityId))),
    [entities.data, query, named],
  )
  const entityId = typed.entityId.trim()
  const canAdd = entityId.includes('.') && Boolean(typed.name.trim()) && !named.has(entityId)

  return (
    <div className="mt-3 flex flex-col gap-3 rounded-lg bg-surface-input p-3">
      {entities.isPending && <p className="text-sm text-text-2">{t('smartHome.fetching')}</p>}
      {entities.isError && <Problem>{errorWords(entities.error)}</Problem>}
      {entities.data && (
        <>
          <label className="flex items-center gap-2">
            <Search size={16} className="shrink-0 text-text-2" aria-hidden="true" />
            <input
              className={clsx(INPUT, 'flex-1')}
              value={query}
              placeholder={t('smartHome.search')}
              aria-label={t('smartHome.search')}
              onChange={(e) => setQuery(e.target.value)}
            />
          </label>
          <ul className="flex max-h-80 flex-col overflow-y-auto overscroll-y-contain">
            {matches.slice(0, PICKED_AT_MOST).map((entity) => {
              const has = named.has(entity.entityId)
              return (
                <li key={entity.entityId} className="flex items-center gap-3 border-b border-line py-2 last:border-0">
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-sm">{entity.name}</span>
                    <span className="block truncate font-mono text-xs text-text-2">
                      {[entity.entityId, entity.state, entity.area].filter(Boolean).join(' · ')}
                    </span>
                  </span>
                  <ActionButton
                    small
                    label={has ? t('smartHome.added') : t('smartHome.add')}
                    disabled={has}
                    onClick={() => onChange(withDevice(devices, entity))}
                  />
                </li>
              )
            })}
          </ul>
          {matches.length > PICKED_AT_MOST && (
            <p className="text-xs text-text-2">{t('smartHome.more', { count: matches.length - PICKED_AT_MOST })}</p>
          )}
          {matches.length === 0 && <p className="text-sm text-text-2">{t('smartHome.noMatch')}</p>}
        </>
      )}
      <div className="grid grid-cols-[7.5rem_1fr_2.75rem] items-center gap-2 border-t border-line pt-3 min-[700px]:grid-cols-[9rem_1fr_14rem_2.75rem]">
        <input
          className={INPUT}
          value={typed.location}
          placeholder={t('smartHome.location')}
          aria-label={t('smartHome.newLocation')}
          onChange={(e) => setTyped({ ...typed, location: e.target.value })}
        />
        <input
          className={INPUT}
          value={typed.name}
          placeholder={t('smartHome.name')}
          aria-label={t('smartHome.newName')}
          onChange={(e) => setTyped({ ...typed, name: e.target.value })}
        />
        <input
          className={clsx(INPUT, 'col-span-2 col-start-1 row-start-2 font-mono text-[13px] min-[700px]:col-span-1 min-[700px]:col-start-3 min-[700px]:row-start-1')}
          value={typed.entityId}
          placeholder="switch.kitchen_light"
          aria-label={t('smartHome.entity')}
          spellCheck={false}
          autoCapitalize="off"
          onChange={(e) => setTyped({ ...typed, entityId: e.target.value })}
        />
        <button
          type="button"
          aria-label={t('smartHome.addTyped')}
          disabled={!canAdd}
          onClick={() => {
            onChange([...devices, { ...typed, entityId }])
            setTyped({ location: '', name: '', entityId: '' })
          }}
          className={clsx(ICON_BUTTON, 'col-start-3 row-start-2 min-[700px]:col-start-4 min-[700px]:row-start-1')}
        >
          <Plus size={18} />
        </button>
      </div>
    </div>
  )
}
