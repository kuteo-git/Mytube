import { describe, expect, it } from 'vitest'

import { disabledTools, entityMatches, plain, withDevice, type HaEntity } from './agent-tools'

const bath: HaEntity = {
  entityId: 'switch.shower_toilet_top',
  name: 'shower.toilet.switches Top',
  state: 'off',
  area: 'Nhà tắm',
  domain: 'switch',
}

describe('the device picker', () => {
  it('finds an entity by any word of its id, name or area, accents or not', () => {
    expect(plain('Đèn Nhà_Tắm')).toBe('den nha tam')
    expect(entityMatches(bath, 'nha tam')).toBe(true)
    expect(entityMatches(bath, 'Toilet TOP')).toBe(true)
    expect(entityMatches(bath, 'bếp')).toBe(false)
    expect(entityMatches(bath, '')).toBe(true)
    expect(entityMatches(bath, 'den nha tam')).toBe(false)
    expect(entityMatches(bath, 'den nha tam', 'Đèn nhà tắm')).toBe(true)
  })

  it('adds an entity once, named and placed as Home Assistant has it', () => {
    const once = withDevice([], bath)
    expect(once).toEqual([{ location: 'Nhà tắm', name: 'shower.toilet.switches Top', entityId: 'switch.shower_toilet_top' }])
    expect(withDevice(once, bath)).toBe(once)
  })
})

describe('a plugin', () => {
  it('is kept as the tools switched off', () => {
    expect(
      disabledTools({
        name: 'household',
        enabled: true,
        connected: true,
        error: '',
        tools: [
          { name: 'weather', description: '', readOnly: true, enabled: true },
          { name: 'lunar_date', description: '', readOnly: true, enabled: false },
        ],
      }),
    ).toEqual(['lunar_date'])
  })
})
