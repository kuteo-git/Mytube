import clsx from 'clsx'
import { ChevronRight, Undo2, WandSparkles } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  useDeleteService,
  useDraftServiceRead,
  useSaveService,
  useSwitchService,
  useTryService,
} from '@/features/settings/application/queries'
import {
  canSave,
  draftOf,
  healthOf,
  type AgentService,
  type ServiceDraft,
} from '@/features/settings/domain/agent-services'
import { useDraft } from '@/features/settings/application/useDraft'
import { ActionBar } from '@/features/settings/ui/ActionBar'
import { ActionButton, BareSwitch, Field, HealthLine, Problem } from '@/features/settings/ui/service-parts'
import { useErrorWords, useFailureWords } from '@/features/settings/ui/service-words'
import { ServiceTrialResult } from '@/features/settings/ui/ServiceTrialResult'
import { ConfirmDialog } from '@/shared/ui/dialog'

/**
 * One service: a row that says how it stands, and opens onto its form.
 *
 * What is typed is this card's until Save, which sends this service and no
 * other. Try and Write it for me use what is typed, saved or not. One thing
 * runs at a time: every button waits for it.
 */
export function ServiceCard({
  service,
  start,
  startsOpen = false,
  checking,
  onSaved,
  onGone,
}: {
  /** As it is kept; undefined for one not saved yet. */
  service?: AgentService
  start: ServiceDraft
  startsOpen?: boolean
  checking: boolean
  onSaved?: (id: string) => void
  /** Deleted, or thrown away before it was ever saved. */
  onGone?: () => void
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(startsOpen)
  const [draft, setDraft] = useDraft(service ? draftOf(service) : start)
  const card = useRef<HTMLLIElement>(null)
  // A new form is the first on the page; "+" may be pressed from its bottom.
  const [isNew] = useState(startsOpen && !service)
  useEffect(() => {
    if (isNew) card.current?.scrollIntoView?.({ block: 'start' })
  }, [isNew])
  const [question, setQuestion] = useState('')
  const [asking, setAsking] = useState(false)
  // What "how to read" said before the model wrote over it.
  const [before, setBefore] = useState<string | null>(null)
  const { short, fix } = useFailureWords()
  const errorWords = useErrorWords()

  const save = useSaveService()
  const turn = useSwitchService()
  const remove = useDeleteService()
  const trial = useTryService()
  const write = useDraftServiceRead()
  const busy = [save, turn, remove, trial, write].some((m) => m.isPending)

  const enabled = service?.enabled ?? draft.enabled
  const name = service?.name || t('agentServices.newOne')
  const edit = (change: Partial<ServiceDraft>) => {
    // What the last Save said was of what was typed then.
    if (!save.isPending) save.reset()
    setDraft((d) => ({ ...d, ...change }))
  }
  const text = (key: 'name' | 'when' | 'url' | 'headers' | 'params' | 'read') => ({
    value: draft[key],
    // What Save answers replaces the form.
    readOnly: save.isPending || (key === 'read' && write.isPending),
    onChange: (e: { target: { value: string } }) => edit({ [key]: e.target.value }),
  })
  const current = { ...draft, enabled }

  const onSave = () =>
    save.mutate(current, {
      onSuccess: ({ id, services }) => {
        // Its secrets come back masked, and are kept from here on.
        const kept = services.find((s) => s.id === id)
        if (kept) setDraft(draftOf(kept))
        setBefore(null)
        onSaved?.(id)
      },
    })
  const onWrite = () =>
    write.mutate(current, {
      onSuccess: ({ read }) => {
        if (!read) return
        setBefore(draft.read.trim() ? draft.read : null)
        edit({ read })
      },
    })
  const onTry = () => trial.mutate({ draft: current, question: question.trim() })

  const written = write.data
  const failing = service?.enabled ? service.failure : null
  const error = save.error ?? remove.error ?? turn.error
  return (
    <li ref={card} className="scroll-mt-32 border-t border-line first:border-0">
      <div className="flex min-h-16 items-center pr-2 transition-colors duration-150 ease-out hover:bg-surface-hover">
        <button
          type="button"
          aria-expanded={open}
          onClick={() => setOpen((o) => !o)}
          className="flex min-h-16 min-w-0 flex-1 items-center gap-1 py-2.5 pl-1.5 pr-1 text-left"
        >
          <ChevronRight
            size={20}
            aria-hidden="true"
            className={clsx('mx-1.5 shrink-0 text-text-2 transition-transform duration-150 ease-out', open && 'rotate-90')}
          />
          <span className="min-w-0 flex-1">
            <span className="block truncate text-[15px]">{name}</span>
            <span className="block truncate text-xs text-text-2">{service?.when ?? t('agentServices.notSaved')}</span>
            {service && (
              <HealthLine
                health={healthOf(service)}
                failure={service.failure}
                checkedAt={service.checkedAt}
                checking={checking}
              />
            )}
          </span>
        </button>
        <BareSwitch
          label={t('agentServices.use', { name })}
          on={enabled}
          disabled={busy}
          onChange={(next) => {
            if (service) turn.mutate({ id: service.id, enabled: next })
            else edit({ enabled: next })
          }}
        />
      </div>

      {open && (
        <div className="flex flex-col gap-4 px-4 pb-5 pt-1">
          {failing && <Problem>{fix(failing)}</Problem>}
          <Field label={t('agentServices.name')} placeholder={t('agentServices.example.name')} {...text('name')} />
          <Field label={t('agentServices.when')} rows={2} placeholder={t('agentServices.example.when')} {...text('when')} />
          <Field label={t('agentServices.address')} mono inputMode="url" placeholder="https://api.example.com/gold" {...text('url')} />
          <div className="grid gap-4 min-[700px]:grid-cols-2">
            <Field
              label={t('agentServices.header')}
              rows={3}
              mono
              placeholder={t('agentServices.example.header')}
              hint={t('agentServices.headerHint')}
              {...text('headers')}
            />
            <Field
              label={t('agentServices.param')}
              rows={3}
              mono
              placeholder={'apikey=xyz789\ndate={date}'}
              hint={t('agentServices.paramHint')}
              {...text('params')}
            />
          </div>

          <div className="flex flex-col gap-2">
            <Field
              label={t('agentServices.read')}
              rows={5}
              placeholder={t('agentServices.example.read')}
              beside={
                <span className="flex items-center gap-2">
                  {before !== null && (
                    <ActionButton
                      small
                      label={t('agentServices.undo')}
                      icon={<Undo2 size={15} aria-hidden="true" />}
                      disabled={busy}
                      onClick={() => {
                        edit({ read: before })
                        setBefore(null)
                      }}
                    />
                  )}
                  <ActionButton
                    small
                    label={t('agentServices.write')}
                    busyLabel={t('agentServices.writing')}
                    busy={write.isPending}
                    icon={<WandSparkles size={15} aria-hidden="true" />}
                    disabled={busy || !draft.url.trim()}
                    onClick={onWrite}
                  />
                </span>
              }
              {...text('read')}
            />
            {written?.failure && <Problem>{fix(written.failure)}</Problem>}
            {written?.error && <Problem>{t('agentServices.agentFailed', { error: written.error })}</Problem>}
            {write.isError && <Problem>{errorWords(write.error)}</Problem>}
          </div>

          <form
            onSubmit={(e) => {
              e.preventDefault()
              if (!busy && question.trim() && canSave(draft)) onTry()
            }}
          >
            <div className="flex items-end gap-2">
              <div className="min-w-0 flex-1">
                <Field
                  label={t('agentServices.question')}
                  value={question}
                  placeholder={t('agentServices.example.question')}
                  onChange={(e: { target: { value: string } }) => setQuestion(e.target.value)}
                />
              </div>
              <ActionButton
                label={t('ui.test')}
                busyLabel={t('agentServices.trying')}
                busy={trial.isPending}
                disabled={busy || !question.trim() || !canSave(draft)}
                onClick={onTry}
              />
            </div>
          </form>
          {trial.isError && <Problem>{errorWords(trial.error)}</Problem>}
          {trial.data && !trial.isPending && <ServiceTrialResult trial={trial.data} />}

          <ActionBar>
            <ActionButton
              tone="main"
              label={t('common.save')}
              busyLabel={t('ui.saving')}
              busy={save.isPending}
              disabled={busy || !canSave(draft)}
              onClick={onSave}
            />
            <ActionButton
              tone="danger"
              label={t('common.delete')}
              busy={remove.isPending}
              disabled={busy}
              onClick={() => (service ? setAsking(true) : onGone?.())}
            />
            {save.isSuccess && !busy && !failing && <p className="text-xs text-text-2">{t('agentServices.saved')}</p>}
          </ActionBar>
          {save.isSuccess && !busy && failing && (
            <Problem>{t('agentServices.savedFailing', { why: short(failing) })}</Problem>
          )}
          {error && <Problem>{errorWords(error)}</Problem>}
        </div>
      )}
      {!open && error && (
        <div className="px-4 pb-4">
          <Problem>{errorWords(error)}</Problem>
        </div>
      )}

      {asking && service && (
        <ConfirmDialog
          title={t('agentServices.deleteTitle', { name: service.name })}
          detail={t('agentServices.deleteDetail')}
          confirmLabel={t('common.delete')}
          onClose={() => setAsking(false)}
          onConfirm={() => remove.mutate(service.id, { onSuccess: onGone })}
        />
      )}
    </li>
  )
}
