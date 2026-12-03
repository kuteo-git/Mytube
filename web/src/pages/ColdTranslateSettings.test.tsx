import { render, screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { ColdStatus } from '@/features/settings/infrastructure/settingsRepository'
import { ColdTranslateSettings } from './SettingsPage'

const queue = Array.from({ length: 12 }, (_, i) => ({
  videoId: `v${i}`,
  title: `Video ${i}`,
  long: i === 11,
}))

let status: ColdStatus

vi.mock('@/features/settings/application/queries', () => ({
  useColdConfig: () => ({ data: { model: 'sub_translation_cold', enabled: true } }),
  useSaveColdConfig: () => ({ mutate: () => {}, isPending: false, isSuccess: false }),
  useColdStatus: () => ({ data: status }),
  useClearColdFinished: () => ({ mutate: () => {}, isPending: false }),
}))

describe('ColdTranslateSettings', () => {
  it('counts the whole queue and lists every video still waiting', () => {
    status = {
      running: true,
      current: { videoId: 'v0', title: 'Video 0', done: 3, total: 40, state: 'translating', at: 0 },
      finished: [],
      queue,
      awaitingCaptions: 7,
    }
    render(<ColdTranslateSettings headless />)

    expect(screen.getByText('12 videos to translate')).toBeInTheDocument()
    expect(screen.getByText('7 new videos waiting for captions')).toBeInTheDocument()

    const list = screen.getByRole('list', { name: 'Waiting to translate' })
    const rows = within(list).getAllByRole('listitem')
    // The one in hand is shown above the list, not twice.
    expect(rows.map((r) => r.textContent)).toEqual([
      ...queue.slice(1, 11).map((q) => q.title),
      'Video 11Over 40 min',
    ])
  })

  it('says it is caught up with nothing queued or awaiting', () => {
    status = { running: false, current: null, finished: [], queue: [], awaitingCaptions: 0 }
    render(<ColdTranslateSettings headless />)

    expect(screen.getByText('All videos translated')).toBeInTheDocument()
    expect(screen.queryByText(/waiting for captions/)).not.toBeInTheDocument()
    expect(screen.queryByRole('list', { name: 'Waiting to translate' })).not.toBeInTheDocument()
  })
})
