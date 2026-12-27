/**
 * The household's services: addresses the search agent may read, each with
 * what it is for and how to read its answer (Settings → Search → Household
 * services). Headers and params are text, a pair a line; the gateway sends
 * their values back masked, and a line left masked keeps its value.
 */

import { plain } from './ha-devices'

export interface ServiceFailure {
  code: 'status' | 'timeout' | 'unreachable' | 'needs' | 'plugin'
  status?: number
  detail?: string
}

export interface ServiceDraft {
  /** Empty for one not saved yet. */
  id: string
  name: string
  when: string
  url: string
  headers: string
  params: string
  read: string
  enabled: boolean
}

export interface AgentService extends ServiceDraft {
  /** ISO; empty until the service was asked once. */
  checkedAt: string
  failure: ServiceFailure | null
}

export interface ServiceFault {
  code: 'name' | 'when' | 'address' | 'header' | 'param' | 'masked' | 'moved' | 'gone'
  line?: number
  name?: string
}

export interface ServiceTrial {
  chose: { tool: string; name: string }[]
  used: boolean
  args: Record<string, string>
  answer: string
  text: string
  cut: boolean
  failure: ServiceFailure | null
  error: string
  ms: number
}

export interface AgentStatus {
  connected: boolean
  error: string
}

export const emptyService: ServiceDraft = {
  id: '',
  name: '',
  when: '',
  url: '',
  headers: '',
  params: '',
  read: '',
  enabled: true,
}

/** A form opened on this page; it keeps its place at the top once saved. */
export interface NewService {
  key: string
  start: ServiceDraft
  /** The id it was given by Save. */
  id?: string
}

let made = 0
export const newService = (start: Partial<ServiceDraft> = {}): NewService => ({
  key: `new-${++made}`,
  start: { ...emptyService, ...start },
})

export function draftOf({ id, name, when, url, headers, params, read, enabled }: ServiceDraft): ServiceDraft {
  return { id, name, when, url, headers, params, read, enabled }
}

/** What Save needs: the rest may stay empty. */
export function canSave(draft: ServiceDraft): boolean {
  return Boolean(draft.name.trim() && draft.when.trim() && draft.url.trim())
}

export type Health = 'off' | 'unknown' | 'good' | 'failing'

/** How something the agent reaches stands, as its dot shows it. */
export function healthOf(it: { enabled: boolean; checkedAt: string; failure: ServiceFailure | null }): Health {
  if (!it.enabled) return 'off'
  if (!it.checkedAt) return 'unknown'
  return it.failure ? 'failing' : 'good'
}

/** The line under "Household services". */
export function tally(services: AgentService[]): { on: number; failing: number } {
  return {
    on: services.filter((s) => s.enabled).length,
    failing: services.filter((s) => healthOf(s) === 'failing').length,
  }
}

export const SERVICE_TEMPLATES = ['weather', 'powerCuts'] as const
export type ServiceTemplate = (typeof SERVICE_TEMPLATES)[number]

const TEMPLATE_WORDS: Record<ServiceTemplate, string[]> = {
  weather: ['thoi tiet', 'weather'],
  powerCuts: ['cup dien', 'power cut', 'power outage'],
}

/** The templates nobody has set up yet, told by a service's name. */
export function templatesLeft(services: Pick<AgentService, 'name'>[]): ServiceTemplate[] {
  return SERVICE_TEMPLATES.filter(
    (template) => !services.some((s) => TEMPLATE_WORDS[template].some((word) => plain(s.name).includes(word))),
  )
}
