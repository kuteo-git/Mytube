import { describe, expect, it } from 'vitest'

import { devicesChanged, entityMatches, plain, withDevice, type HaEntity } from './ha-devices'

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

describe('the named devices', () => {
  it('are changed by a name, an order or a removal, and not by being typed back', () => {
    const kept = withDevice([], bath)
    expect(devicesChanged([{ ...kept[0] }], kept)).toBe(false)
    expect(devicesChanged([{ ...kept[0], name: 'Đèn' }], kept)).toBe(true)
    expect(devicesChanged([], kept)).toBe(true)
  })
})
