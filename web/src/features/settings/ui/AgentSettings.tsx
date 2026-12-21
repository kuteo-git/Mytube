import { Eye, EyeOff, Sparkles } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  useAgentConfig,
  useAgentModels,
  useSaveAgentConfig,
  useTestAgent,
} from '@/features/settings/application/queries'
import { useSearchesByAgent } from '@/features/agent/application/search-mode'
import { withoutCues } from '@/features/agent/domain/agent'
import { ActionBar } from '@/features/settings/ui/ActionBar'
import { ToggleRow } from '@/features/settings/ui/ToggleRow'
import { ModelPicker } from '@/features/settings/ui/ModelPicker'
import { SettingRow, SettingsSection } from '@/features/settings/ui/SettingsSection'

/**
 * The model the apps' search agent asks, the same three fields as the
 * translator's. Only here: the phone keeps one choice (agent or plain search)
 * and leaves where the agent points to the computer.
 */
export function AgentSettings({ headless = false }: { headless?: boolean } = {}) {
  const { t } = useTranslation()
  const { data: config } = useAgentConfig()
  const save = useSaveAgentConfig()
  const models = useAgentModels()
  const test = useTestAgent()
  const [byAgent, setByAgent] = useSearchesByAgent()

  const [baseUrl, setBaseUrl] = useState('')
  const [model, setModel] = useState('')
  const [apiKey, setApiKey] = useState('')
  const [showKey, setShowKey] = useState(false)

  // Seeded once the server answers. The key never leaves the server, so its
  // input starts empty and an empty input means "keep the stored one".
  useEffect(() => {
    if (!config) return
    setBaseUrl(config.baseUrl)
    setModel(config.model)
  }, [config])

  const form = { baseUrl, model, apiKey }
  const result = test.data

  return (
    <SettingsSection
      headless={headless}
      icon={<Sparkles size={18} />}
      title={t('agentSettings.title')}
      description={t('agentSettings.description')}
    >
      <ToggleRow
        label={t('agentSettings.searchByAgent')}
        hint={t('agentSettings.searchByAgentHint')}
        on={byAgent}
        onChange={setByAgent}
      />
      <SettingRow label={t('translationSettings.baseURL')} hint={t('translationSettings.openaiFormat')}>
        <input
          className="min-w-0 flex-1 rounded-lg bg-surface-input px-3 py-2 text-sm outline-none ring-1 ring-line focus:ring-2 focus:ring-ring"
          value={baseUrl}
          placeholder="http://host:port"
          aria-label={t('translationSettings.baseURL')}
          onChange={(e) => setBaseUrl(e.target.value)}
        />
      </SettingRow>

      <SettingRow
        label={t('translationSettings.apiKey')}
        hint={
          config?.hasKey
            ? t('ui.keyStored', { hint: config.keyHint })
            : t('translationSettings.noKeyStored')
        }
      >
        <input
          className="min-w-0 flex-1 rounded-lg bg-surface-input px-3 py-2 text-sm outline-none ring-1 ring-line focus:ring-2 focus:ring-ring"
          type={showKey ? 'text' : 'password'}
          value={apiKey}
          placeholder={config?.hasKey ? '••••••••' : 'sk-…'}
          aria-label={t('translationSettings.apiKey')}
          onChange={(e) => setApiKey(e.target.value)}
        />
        <button
          type="button"
          aria-label={showKey ? t('translationSettings.hideKey') : t('translationSettings.showKey')}
          onClick={() => setShowKey((v) => !v)}
          className="grid h-11 w-11 shrink-0 place-items-center rounded-lg bg-surface-hover text-text-2 transition-colors duration-150 ease-out hover:text-text"
        >
          {showKey ? <EyeOff size={16} /> : <Eye size={16} />}
        </button>
      </SettingRow>

      <SettingRow label={t('ui.model')}>
        <ModelPicker
          value={model}
          models={models.data ?? []}
          loading={models.isPending && models.isPaused === false && !models.data}
          onChange={setModel}
          onRefresh={() => models.mutate({ baseUrl, apiKey })}
        />
      </SettingRow>

      <ActionBar>
        <button
          type="button"
          onClick={() => test.mutate(form)}
          disabled={test.isPending}
          className="h-11 rounded-lg bg-surface-hover px-5 text-sm font-medium transition-colors duration-150 ease-out hover:bg-white/15 disabled:opacity-50"
        >
          {test.isPending ? t('ui.testing') : t('ui.test')}
        </button>
        <button
          type="button"
          onClick={() => save.mutate(form)}
          disabled={save.isPending}
          className="h-11 rounded-lg bg-invert-bg px-5 text-sm font-medium text-invert-text transition-opacity duration-150 ease-out hover:opacity-90 disabled:opacity-50"
        >
          {save.isPending ? t('ui.saving') : t('common.save')}
        </button>
      </ActionBar>

      {models.isError && (
        <p className="text-xs text-brand">{t('translationSettings.couldNotLoadModels')}</p>
      )}
      {models.data && (
        <p className="text-xs text-text-2">{t('more.modelsAvailable', { count: models.data.length })}</p>
      )}

      {/* The same question every time, so Test on one model and then another
          compares like with like. */}
      {result && (
        <div className="rounded-lg bg-surface-input p-3 text-sm">
          {result.error ? (
            <p className="text-brand">{result.error}</p>
          ) : (
            <>
              <p className="text-xs text-text-2">{result.question}</p>
              <p className="mt-1">{withoutCues(result.reply ?? '')}</p>
              <p className="mt-1 text-xs text-text-2">
                {t('agentSettings.searched', { query: result.query ?? '' })} ·{' '}
                {t('more.milliseconds', { ms: result.ms ?? 0 })}
              </p>
            </>
          )}
        </div>
      )}
      {test.isError && <p className="text-xs text-brand">{t('translationSettings.testFailed')}</p>}
      {save.isSuccess && !save.isPending && (
        <p className="text-xs text-text-2">{t('agentSettings.savedNextQuestion')}</p>
      )}
    </SettingsSection>
  )
}
