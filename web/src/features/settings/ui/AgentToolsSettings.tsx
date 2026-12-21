import { Wrench } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { useAgentPlugins, useSaveAgentPlugin } from '@/features/settings/application/queries'
import { disabledTools, type AgentPlugin } from '@/features/settings/domain/agent-tools'
import { SettingsSection } from '@/features/settings/ui/SettingsSection'
import { ToggleRow } from '@/features/settings/ui/ToggleRow'
import type { TranslationKey } from '@/shared/i18n/en'

// The household's own plugins and tools, named in the page's language; any
// other is shown by the name its server gives it.
const PLUGIN_LABEL: Record<string, TranslationKey> = {
  household: 'agentTools.household',
  ha: 'agentTools.homeAssistant',
  ha_assist: 'agentTools.homeAssistantAssist',
}

const TOOL_LABEL: Record<string, TranslationKey> = {
  'household/weather': 'agentTools.weather',
  'household/power_outage': 'agentTools.powerOutage',
  'household/lunar_date': 'agentTools.lunarDate',
  'ha/find': 'agentTools.haFind',
  'ha/state': 'agentTools.haState',
  'ha/control': 'agentTools.haControl',
}

/**
 * What the search agent may reach beyond the library: each plugin and each of
 * its tools switched on or off. A plugin switched off is not started; a tool
 * switched off is never given to the model.
 */
export function AgentToolsSettings({ headless = false }: { headless?: boolean } = {}) {
  const { t } = useTranslation()
  const { data: plugins, isPending, isError } = useAgentPlugins()
  const save = useSaveAgentPlugin()

  const setPlugin = (plugin: AgentPlugin, enabled: boolean) =>
    save.mutate({ name: plugin.name, enabled, disabledTools: disabledTools(plugin) })

  const setTool = (plugin: AgentPlugin, tool: string, enabled: boolean) => {
    const off = new Set(disabledTools(plugin))
    if (enabled) off.delete(tool)
    else off.add(tool)
    save.mutate({ name: plugin.name, enabled: plugin.enabled, disabledTools: [...off] })
  }

  const statusOf = (plugin: AgentPlugin) => {
    if (!plugin.enabled) return t('agentTools.off')
    if (plugin.connected) return t('agentTools.connected')
    return plugin.error ? t('agentTools.notAnswering', { error: plugin.error }) : t('agentTools.starting')
  }

  return (
    <SettingsSection
      headless={headless}
      icon={<Wrench size={18} />}
      title={t('agentTools.title')}
      description={t('agentTools.description')}
    >
      {isPending && <p className="text-sm text-text-2">{t('agentTools.loading')}</p>}
      {isError && <p className="text-sm text-brand">{t('agentTools.couldNotLoad')}</p>}
      {plugins?.length === 0 && <p className="text-sm text-text-2">{t('agentTools.none')}</p>}
      {plugins?.map((plugin) => (
        <div key={plugin.name} className="flex flex-col gap-1">
          <ToggleRow
            label={PLUGIN_LABEL[plugin.name] ? t(PLUGIN_LABEL[plugin.name]) : plugin.name}
            hint={statusOf(plugin)}
            on={plugin.enabled}
            disabled={save.isPending}
            onChange={(next) => setPlugin(plugin, next)}
          />
          {plugin.tools.map((tool) => {
            const key = TOOL_LABEL[`${plugin.name}/${tool.name}`]
            return (
              <ToggleRow
                key={tool.name}
                indented
                label={key ? t(key) : tool.name}
                // The plugin's own words are English: shown only for a tool
                // this page has no name for.
                hint={key ? undefined : tool.description}
                on={tool.enabled}
                disabled={!plugin.enabled || save.isPending}
                onChange={(next) => setTool(plugin, tool.name, next)}
              />
            )
          })}
        </div>
      ))}
      {save.isError && <p className="text-xs text-brand">{t('agentTools.couldNotSave')}</p>}
    </SettingsSection>
  )
}
