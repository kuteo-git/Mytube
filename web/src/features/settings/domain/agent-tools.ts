/**
 * The search agent's tools and the household's Home Assistant devices, as
 * Settings → Search shows them. The devices are R1 Control's list: a
 * location, the name the house calls a device, and its entity.
 */

export interface AgentPluginTool {
  name: string
  description: string
  readOnly: boolean
  enabled: boolean
}

export interface AgentPlugin {
  name: string
  enabled: boolean
  connected: boolean
  error: string
  tools: AgentPluginTool[]
}

export interface HaDevice {
  location: string
  name: string
  entityId: string
}

export interface HaSettings {
  configured: boolean
  enabled: boolean
  url: string
  hasToken: boolean
  tokenHint: string
  actsAtOnce: boolean
  devices: HaDevice[]
}

export interface HaEntity {
  entityId: string
  name: string
  state: string
  area: string
  domain: string
}

/** Lower case, no accents, đ as d: "Đèn bếp" is found by "den bep". */
export function plain(text: string): string {
  return text
    .toLowerCase()
    .replaceAll('đ', 'd')
    .normalize('NFD')
    .replace(/\p{Mn}/gu, '')
    .replace(/[._]/g, ' ')
}

/**
 * Whether every word typed is in the entity's id, name or area, or the name
 * the house gave it ([named]): Home Assistant calls switch.kit_light_1
 * "kit.light.1", the house "Đèn nhà bếp".
 */
export function entityMatches(entity: HaEntity, query: string, named = ''): boolean {
  const haystack = plain(`${entity.entityId} ${entity.name} ${entity.area} ${named}`)
  return plain(query)
    .split(/\s+/)
    .filter(Boolean)
    .every((word) => haystack.includes(word))
}

/**
 * The list with [entity] added at the end, named as Home Assistant names it
 * and placed in its area; an entity already listed is not added twice.
 */
export function withDevice(devices: HaDevice[], entity: HaEntity): HaDevice[] {
  if (devices.some((d) => d.entityId === entity.entityId)) return devices
  return [...devices, { location: entity.area, name: entity.name, entityId: entity.entityId }]
}

/** The plugin's tools switched off, what the gateway keeps. */
export function disabledTools(plugin: AgentPlugin): string[] {
  return plugin.tools.filter((t) => !t.enabled).map((t) => t.name)
}
