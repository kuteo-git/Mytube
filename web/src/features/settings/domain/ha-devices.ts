import type { ServiceFailure } from './agent-services'

/**
 * The household's Home Assistant devices, as Settings → Search → Smart home
 * control names them, R1 Control's list: a location, the name the house calls
 * a device, and its entity. The agent reads and changes these and no others.
 */

export interface HaDevice {
  location: string
  name: string
  entityId: string
}

export interface HaSettings {
  configured: boolean
  enabled: boolean
  url: string
  /** A header a line, the values masked. */
  headers: string
  devices: HaDevice[]
  /** ISO; empty until Home Assistant was asked once. */
  checkedAt: string
  failure: ServiceFailure | null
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

/** Whether the list differs from the one kept. */
export function devicesChanged(now: HaDevice[], kept: HaDevice[]): boolean {
  return JSON.stringify(now) !== JSON.stringify(kept)
}
