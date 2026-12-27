import { Plus } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { useServices } from '@/features/settings/application/queries'
import {
  draftOf,
  newService,
  templatesLeft,
  type NewService,
  type ServiceTemplate,
} from '@/features/settings/domain/agent-services'
import { ServiceCard } from '@/features/settings/ui/ServiceCard'
import { Problem } from '@/features/settings/ui/service-parts'

/** The addresses the agent reads, each its own form, and the ready ones nobody has set up. */
export function HouseholdServices({
  added,
  onAdded,
}: {
  added: NewService[]
  onAdded: (change: (now: NewService[]) => NewService[]) => void
}) {
  const { t } = useTranslation()
  const { data: services, isError, checking } = useServices()

  const kept = (services ?? []).filter((s) => !added.some((a) => a.id === s.id))
  const templates = services ? templatesLeft([...services, ...added.map((a) => a.start)]) : []
  const template = (which: ServiceTemplate) => () =>
    onAdded((now) => [
      newService({
        name: t(`agentServices.templates.${which}.name`),
        when: t(`agentServices.templates.${which}.when`),
        read: t(`agentServices.templates.${which}.read`),
      }),
      ...now,
    ])

  return (
    <>
      <p className="mt-1 text-sm leading-relaxed text-text-2">{t('agentServices.description')}</p>
      {isError && (
        <div className="mt-4">
          <Problem>{t('agentServices.couldNotLoad')}</Problem>
        </div>
      )}
      {!services && !isError && <div className="mt-4 h-52 animate-pulse rounded-xl bg-surface" />}
      {services && (added.length > 0 || kept.length > 0) && (
        <ul className="mt-4 overflow-hidden rounded-xl bg-surface">
          {added.map((a) => (
            <ServiceCard
              key={a.key}
              service={services.find((s) => s.id === a.id)}
              start={a.start}
              startsOpen
              checking={checking}
              onSaved={(id) => onAdded((now) => now.map((other) => (other.key === a.key ? { ...other, id } : other)))}
              onGone={() => onAdded((now) => now.filter((other) => other.key !== a.key))}
            />
          ))}
          {kept.map((s) => (
            <ServiceCard key={s.id} service={s} start={draftOf(s)} checking={checking} />
          ))}
        </ul>
      )}
      {services && added.length === 0 && kept.length === 0 && (
        <p className="mt-4 rounded-xl bg-surface p-4 text-sm text-text-2">{t('agentServices.none')}</p>
      )}

      {templates.length > 0 && (
        <>
          <h2 className="mt-8 text-sm font-medium">{t('agentServices.templates.title')}</h2>
          <ul className="mt-2 overflow-hidden rounded-xl bg-surface">
            {templates.map((which) => (
              <li key={which} className="border-t border-line first:border-0">
                <button
                  type="button"
                  onClick={template(which)}
                  className="flex min-h-16 w-full items-center gap-3 px-4 py-2.5 text-left transition-colors duration-150 ease-out hover:bg-surface-hover"
                >
                  <span className="min-w-0 flex-1">
                    <span className="block text-[15px]">{t(`agentServices.templates.${which}.name`)}</span>
                    <span className="block text-xs text-text-2">{t(`agentServices.templates.${which}.where`)}</span>
                    <span className="mt-1 block text-xs text-text-2">{t('agentServices.templates.notSetUp')}</span>
                  </span>
                  <Plus size={20} aria-hidden="true" className="shrink-0 text-text-2" />
                </button>
              </li>
            ))}
          </ul>
        </>
      )}
    </>
  )
}
