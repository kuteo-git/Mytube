import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ActivityPage } from './ActivityPage'
import type { ScanStatus } from '@/features/catalog/infrastructure/catalogRepository'

const listScans = vi.fn()

vi.mock('@/features/settings/ui/SettingsBackButton', () => ({ SettingsBackButton: () => null }))
vi.mock('@/features/catalog/infrastructure/catalogRepository', () => ({
  httpCatalogRepository: {
    listScans: (limit: number, offset: number) => listScans(limit, offset),
    refreshTopics: async () => ({}),
  },
}))

function scan(startedAt: string): ScanStatus {
  return {
    startedAt,
    durationMs: 8000,
    sourcesScanned: 63,
    sourcesFailed: 0,
    videosSeen: 400,
    videosAdded: 4,
    errors: [],
    // Every scan built here is one that has already finished — the list this
    // page shows is history.
    running: false,
  }
}

function renderPage() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <ActivityPage />
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  vi.clearAllMocks()
  listScans.mockResolvedValue({ scans: [], total: 0 })
})

describe('ActivityPage', () => {
  it('shows the scans that have run, not just the last one', async () => {
    listScans.mockResolvedValue({
      scans: [scan('2026-08-04T10:00:00Z'), scan('2026-08-04T09:00:00Z')],
      total: 2,
    })
    renderPage()

    await waitFor(() => expect(screen.getAllByText(/63 sources/).length).toBe(2))
  })

  it('offers more scans only while there are more', async () => {
    const first = Array.from({ length: 10 }, (_, i) =>
      scan(`2026-08-04T${String(10 - i).padStart(2, '0')}:00:00Z`),
    )
    listScans.mockResolvedValue({ scans: first, total: 34 })
    renderPage()

    await waitFor(() => expect(screen.getByRole('button', { name: /View more \(24\)/ })).toBeTruthy())
  })
})
