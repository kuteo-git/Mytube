import { useTranslation } from 'react-i18next'

import type { ServiceFailure, ServiceFault } from '@/features/settings/domain/agent-services'
import { ServiceRefused } from '@/features/settings/infrastructure/settingsRepository'

/** Why something did not answer: in a few words, and with what to do about it. */
export function useFailureWords() {
  const { t } = useTranslation()
  const short = ({ code, status = 0, detail = '' }: ServiceFailure): string => {
    switch (code) {
      case 'status':
        if (status === 401 || status === 403) return t('agentServices.failure.key', { status })
        if (status === 404) return t('agentServices.failure.notFound')
        return t('agentServices.failure.status', { status })
      case 'timeout':
        return t('agentServices.failure.timeout')
      case 'needs':
        return t('agentServices.failure.needs', { name: detail })
      case 'plugin':
        return t('smartHome.pluginDown')
      default:
        return t('agentServices.failure.unreachable')
    }
  }
  const fix = ({ code, status = 0, detail = '' }: ServiceFailure): string => {
    switch (code) {
      case 'status':
        if (status === 401 || status === 403) return t('agentServices.fix.key', { status })
        if (status === 404) return t('agentServices.fix.notFound')
        return t('agentServices.fix.status', { status, detail })
      case 'timeout':
        return t('agentServices.fix.timeout')
      case 'needs':
        return t('agentServices.fix.needs', { name: detail })
      case 'plugin':
        return t('smartHome.pluginFix', { detail })
      default:
        return t('agentServices.fix.unreachable', { detail })
    }
  }
  return { short, fix }
}

/** What a request that failed says on the page. */
export function useErrorWords() {
  const { t } = useTranslation()
  const fault = ({ code, line = 0, name = '' }: ServiceFault): string => t(`agentServices.fault.${code}`, { line, name })
  return (error: Error): string =>
    error instanceof ServiceRefused ? fault(error.fault) : t('agentServices.failed', { error: error.message })
}
