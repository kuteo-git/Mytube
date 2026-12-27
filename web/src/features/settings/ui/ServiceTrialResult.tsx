import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { withoutCues } from '@/features/agent/domain/agent'
import type { Health, ServiceTrial } from '@/features/settings/domain/agent-services'
import { Dot } from '@/features/settings/ui/service-parts'
import { useFailureWords } from '@/features/settings/ui/service-words'

/** What a question asked on the page led to: what the agent chose, filled in, was told and said. */
export function ServiceTrialResult({ trial }: { trial: ServiceTrial }) {
  const { t, i18n } = useTranslation()
  const { short, fix } = useFailureWords()

  const toolName = ({ tool, name }: ServiceTrial['chose'][number]) => {
    if (name) return name
    if (tool.startsWith('ha_')) return t('smartHome.title')
    if (tool === 'web_search') return t('agentServices.webSearch')
    return t('agentServices.library')
  }
  const chosen = [...new Set(trial.chose.map(toolName))].join(', ')
  const failure = trial.failure
  const health: Health = trial.error || failure ? 'failing' : trial.used ? 'good' : 'unknown'
  const args = Object.entries(trial.args)
  const seconds = new Intl.NumberFormat(i18n.language, { maximumFractionDigits: 1 }).format(trial.ms / 1000)

  return (
    <div role="status" className="flex flex-col gap-2.5 rounded-lg bg-surface-input p-3 text-sm">
      <p className="flex items-center gap-1.5 text-[13px] text-text-2">
        <Dot health={health} />
        <span className="min-w-0">
          {chosen ? t('agentServices.chose', { name: chosen }) : t('agentServices.choseNothing')} ·{' '}
          {t('agentServices.seconds', { seconds })}
        </span>
      </p>
      {args.length > 0 && (
        <Part title={t('agentServices.filled')}>
          <span className="font-mono text-[13px]">{args.map(([name, value]) => `${name} = ${value}`).join(', ')}</span>
        </Part>
      )}
      {!trial.used && !trial.error && <p>{t('agentServices.notUsed')}</p>}
      {failure && (
        <Part title={short(failure)}>
          <span className="text-red-300">{fix(failure)}</span>
        </Part>
      )}
      {trial.error && <p className="text-red-300">{t('agentServices.agentFailed', { error: trial.error })}</p>}
      {trial.answer && (
        <Part title={t('agentServices.answer')}>
          <span className="text-[15px]">{withoutCues(trial.answer)}</span>
        </Part>
      )}
      {trial.text && (
        <details className="text-[13px] text-text-2">
          <summary className="min-h-7 cursor-pointer">{t('agentServices.raw')}</summary>
          <p className="mt-1 max-h-80 overflow-y-auto whitespace-pre-wrap font-mono [overflow-wrap:anywhere]">{trial.text}</p>
          {trial.cut && <p className="mt-1">{t('agentServices.cut')}</p>}
        </details>
      )}
    </div>
  )
}

function Part({ title, children }: { title: string; children: ReactNode }) {
  return (
    <p className="[overflow-wrap:anywhere]">
      <span className="block text-xs text-text-2">{title}</span>
      {children}
    </p>
  )
}
