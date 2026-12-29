import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { expect, it, vi } from 'vitest'
import { StoragePage } from './StoragePage'

const GB = 1024 ** 3

vi.mock('@/features/catalog/application/queries', () => ({
  useStorage: () => ({
    data: {
      usedBytes: 26 * GB,
      clipsBytes: 8 * GB,
      budgetBytes: 50 * GB,
      diskFreeBytes: 170 * GB,
      videoCount: 37,
      evictedCount: 0,
      keptCount: 0,
      evictionCandidates: [],
    },
  }),
}))
vi.mock('@/features/settings/ui/SettingsBackButton', () => ({ SettingsBackButton: () => null }))
vi.mock('@/features/settings/ui/StorageSettings', () => ({ StorageSettings: () => null }))
vi.mock('@/features/settings/ui/CacheBudgetSettings', () => ({ CacheBudgetSettings: () => null }))

it('says what the videos and the short videos each take of the one limit', () => {
  render(<StoragePage />, { wrapper: MemoryRouter })
  const card = (label: string) => screen.getByText(label).closest('.rounded-xl')
  expect(card('Used')).toHaveTextContent('26')
  expect(card('YouTube')).toHaveTextContent('18')
  expect(card('Short videos')).toHaveTextContent('8')
})
