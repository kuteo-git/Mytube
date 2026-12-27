import clsx from 'clsx'
import { ChevronRight, House, Plug } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { useAgentStatus, useHaSettings, useServices } from '@/features/settings/application/queries'
import { healthOf, tally } from '@/features/settings/domain/agent-services'
import { HealthLine } from '@/features/settings/ui/service-parts'
import { PageLink } from '@/shared/ui/PageLink'

/**
 * What the agent may reach beyond the library, each its own page. Shut while
 * the agent's model does not answer: nothing set there would be used, and a
 * service could not be tried.
 */
export function AgentReach() {
  const { t } = useTranslation()
  const agent = useAgentStatus()
  const ready = agent.data?.connected ?? false
  const why = agent.isPending
    ? t('agentReach.checking')
    : agent.data?.error
      ? t('agentReach.failing', { error: agent.data.error })
      : t('agentReach.notConnected')

  return (
    <div className="mt-6">
      {!ready && (
        <p role="status" className="mb-2 px-1 text-sm text-text-2 [overflow-wrap:anywhere]">
          {why}
        </p>
      )}
      <ul className="overflow-hidden rounded-xl bg-surface">
        <Item to="/settings/search/services" icon={<Plug size={18} />} title={t('agentServices.title')} ready={ready}>
          {ready && <ServicesLine />}
        </Item>
        <Item to="/settings/search/home" icon={<House size={18} />} title={t('smartHome.title')} ready={ready}>
          {ready && <HomeLine />}
        </Item>
      </ul>
    </div>
  )
}

function ServicesLine() {
  const { t } = useTranslation()
  const { data } = useServices()
  if (!data) return null
  const { on, failing } = tally(data)
  return (
    <span className="block text-xs text-text-2">
      {data.length === 0 ? t('agentServices.noneYet') : t('agentServices.on', { count: on })}
      {failing > 0 && (
        <>
          {' · '}
          <span className="text-red-300">{t('agentServices.failing', { count: failing })}</span>
        </>
      )}
    </span>
  )
}

function HomeLine() {
  const { t } = useTranslation()
  const { data, checking } = useHaSettings()
  if (!data) return null
  if (!data.configured) return <span className="block text-xs text-text-2">{t('smartHome.notSetUp')}</span>
  return (
    <HealthLine
      name={t('smartHome.product')}
      health={healthOf(data)}
      failure={data.failure}
      checkedAt={data.checkedAt}
      checking={checking}
    />
  )
}

function Item({
  to,
  icon,
  title,
  ready,
  children,
}: {
  to: string
  icon: ReactNode
  title: string
  ready: boolean
  children: ReactNode
}) {
  const row = 'flex min-h-16 w-full items-center gap-3 px-4 py-2.5'
  const inside = (
    <>
      <span className="grid h-9 w-9 shrink-0 place-items-center rounded-full bg-surface-hover text-text-2">{icon}</span>
      <span className="min-w-0 flex-1">
        <span className="block text-[15px]">{title}</span>
        {children}
      </span>
      <ChevronRight size={20} aria-hidden="true" className="shrink-0 text-text-2" />
    </>
  )
  return (
    <li className="border-t border-line first:border-0">
      {ready ? (
        <PageLink to={to} className={clsx(row, 'transition-colors duration-150 ease-out hover:bg-surface-hover')}>
          {inside}
        </PageLink>
      ) : (
        <div aria-disabled="true" className={clsx(row, 'cursor-not-allowed opacity-40')}>
          {inside}
        </div>
      )}
    </li>
  )
}
