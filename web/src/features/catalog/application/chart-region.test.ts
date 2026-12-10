import { act, renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, it } from 'vitest'

import { readChartRegion, useChartRegion } from '@/features/catalog/application/chart-region'

describe('the charts page remembers its country per browser', () => {
  beforeEach(() => localStorage.clear())

  it('starts on Vietnam', () => {
    expect(readChartRegion()).toBe('vn')
  })

  it('opens on the country picked last', () => {
    const { result } = renderHook(() => useChartRegion())
    act(() => result.current[1]('global'))

    expect(result.current[0]).toBe('global')
    expect(renderHook(() => useChartRegion()).result.current[0]).toBe('global')
  })

  it('falls back to Vietnam for a stored value it does not know', () => {
    localStorage.setItem('mytube:chart-region', 'us')
    expect(readChartRegion()).toBe('vn')
  })
})
