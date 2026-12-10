import { useCallback, useState } from 'react'
import { CHART_REGIONS, type ChartRegion } from '@/features/catalog/domain/chart'

/**
 * Which country's charts this browser was last looking at.
 *
 * Per device, like the phone's: the household shares profiles more than it
 * shares screens, and Vietnam is where everyone starts.
 */
const STORAGE_KEY = 'mytube:chart-region'

export function readChartRegion(): ChartRegion {
  try {
    const stored = localStorage.getItem(STORAGE_KEY)
    return CHART_REGIONS.find((r) => r === stored) ?? 'vn'
  } catch {
    return 'vn'
  }
}

export function useChartRegion(): [ChartRegion, (region: ChartRegion) => void] {
  const [region, setRegion] = useState(readChartRegion)
  const choose = useCallback((next: ChartRegion) => {
    setRegion(next)
    try {
      localStorage.setItem(STORAGE_KEY, next)
    } catch {
      // A browser that refuses storage still switches; it only forgets.
    }
  }, [])
  return [region, choose]
}
