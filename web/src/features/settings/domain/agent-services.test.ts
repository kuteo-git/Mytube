import { describe, expect, it } from 'vitest'

import { canSave, emptyService, healthOf, tally, templatesLeft, type AgentService } from './agent-services'

const service = (change: Partial<AgentService>): AgentService => ({
  ...emptyService,
  id: 'x',
  checkedAt: '2026-12-27T12:00:00Z',
  failure: null,
  ...change,
})
const down = { code: 'timeout' } as const

describe('how a service stands', () => {
  it('is what it said last, and nothing while it is off or was never asked', () => {
    expect(healthOf(service({}))).toBe('good')
    expect(healthOf(service({ failure: down }))).toBe('failing')
    expect(healthOf(service({ checkedAt: '' }))).toBe('unknown')
    expect(healthOf(service({ failure: down, enabled: false }))).toBe('off')
  })

  it('is counted for the row that opens the list, one switched off never failing', () => {
    expect(
      tally([service({}), service({ failure: down }), service({ failure: down, enabled: false })]),
    ).toEqual({ on: 2, failing: 1 })
  })
})

describe('a service', () => {
  it('is saved with a name, a use and an address, the rest left out', () => {
    expect(canSave({ ...emptyService, name: 'a', when: 'b', url: 'c' })).toBe(true)
    expect(canSave({ ...emptyService, name: 'a', when: ' ', url: 'c' })).toBe(false)
  })

  it('takes its template off the list, in either language', () => {
    expect(templatesLeft([])).toEqual(['weather', 'powerCuts'])
    expect(templatesLeft([{ name: 'Thời tiết hôm nay' }])).toEqual(['powerCuts'])
    expect(templatesLeft([{ name: 'Weather' }, { name: 'Lịch cúp điện' }])).toEqual([])
  })
})
