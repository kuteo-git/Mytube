import { render, screen, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { ColdStatus } from '@/features/settings/infrastructure/settingsRepository'
import { setLanguage } from '@/shared/i18n'
import { ColdTranslateSettings } from './SettingsPage'

let status: ColdStatus | undefined
let enabled = true

vi.mock('@/features/settings/application/queries', () => ({
  useColdConfig: () => ({ data: { model: 'sub_translation_cold', enabled } }),
  useSaveColdConfig: () => ({ mutate: () => {}, isPending: false, isSuccess: false }),
  useColdStatus: () => ({ data: status }),
  useClearColdFinished: () => ({ mutate: () => {}, isPending: false }),
}))

const item = (n: number, long = false) => ({ videoId: `v${n}`, title: `Video ${n}`, long })
const waitingList = () => screen.queryByRole('list', { name: 'Waiting to translate' })

afterEach(() => {
  setLanguage('en')
  enabled = true
})

describe('ColdTranslateSettings queue panel (QA)', () => {
  it('shows the caught-up line, and no list, while the status has not arrived', () => {
    status = undefined
    render(<ColdTranslateSettings headless />)
    expect(screen.getByText('All videos translated')).toBeInTheDocument()
    expect(waitingList()).not.toBeInTheDocument()
  })

  it('counts the whole queue even when the video in hand is not in it', () => {
    status = {
      running: true,
      current: { videoId: 'gone', title: 'Gone', done: 1, total: 4, state: 'translating', at: 0 },
      finished: [],
      queue: [item(1), item(2), item(3)],
      awaitingCaptions: 0,
    }
    render(<ColdTranslateSettings headless />)
    expect(screen.getByText('3 videos to translate')).toBeInTheDocument()
    const rows = within(waitingList()!).getAllByRole('listitem')
    expect(rows.map((r) => r.textContent)).toEqual(['Video 1', 'Video 2', 'Video 3'])
  })

  it('shows no list when the only queued video is the one in hand', () => {
    status = {
      running: true,
      current: { videoId: 'v1', title: 'Video 1', done: 1, total: 4, state: 'translating', at: 0 },
      finished: [],
      queue: [item(1)],
      awaitingCaptions: 0,
    }
    render(<ColdTranslateSettings headless />)
    expect(screen.getByText(/^1 video/)).toBeInTheDocument()
    expect(waitingList()).not.toBeInTheDocument()
  })

  it('shows the awaiting-captions line alone when the queue is empty', () => {
    status = { running: false, current: null, finished: [], queue: [], awaitingCaptions: 4 }
    render(<ColdTranslateSettings headless />)
    expect(screen.getByText('All videos translated')).toBeInTheDocument()
    expect(screen.getByText('4 new videos waiting for captions')).toBeInTheDocument()
  })

  it('labels only the long videos, not the short ones', () => {
    status = {
      running: false,
      current: null,
      finished: [],
      queue: [item(1), item(2, true)],
      awaitingCaptions: 0,
    }
    render(<ColdTranslateSettings headless />)
    expect(screen.getAllByText('Over 40 min')).toHaveLength(1)
    const rows = within(waitingList()!).getAllByRole('listitem')
    expect(rows[0]).not.toHaveTextContent('Over 40 min')
    expect(rows[1]).toHaveTextContent('Over 40 min')
  })

  it('lists every queued video, not a truncated page of them', () => {
    status = {
      running: false,
      current: null,
      finished: [],
      queue: Array.from({ length: 250 }, (_, i) => item(i)),
      awaitingCaptions: 0,
    }
    render(<ColdTranslateSettings headless />)
    expect(screen.getByText('250 videos to translate')).toBeInTheDocument()
    expect(within(waitingList()!).getAllByRole('listitem')).toHaveLength(250)
  })

  it('does not crash on a status from an older gateway without queue fields', () => {
    status = { running: false, current: null, finished: [] } as unknown as ColdStatus
    render(<ColdTranslateSettings headless />)
    expect(screen.getByText('All videos translated')).toBeInTheDocument()
  })

  it('speaks Vietnamese for the count, awaiting line, list title and long label', () => {
    setLanguage('vi')
    status = {
      running: false,
      current: null,
      finished: [],
      queue: [item(1), item(2, true)],
      awaitingCaptions: 2,
    }
    render(<ColdTranslateSettings headless />)
    expect(screen.getByText('2 video cần dịch')).toBeInTheDocument()
    expect(screen.getByText('2 video mới đang chờ tải phụ đề')).toBeInTheDocument()
    expect(screen.getByRole('list', { name: 'Chờ dịch' })).toBeInTheDocument()
    expect(screen.getByText('Trên 40 phút')).toBeInTheDocument()
  })

  it('says caught up in Vietnamese when the queue is empty', () => {
    setLanguage('vi')
    status = { running: false, current: null, finished: [], queue: [], awaitingCaptions: 0 }
    render(<ColdTranslateSettings headless />)
    expect(screen.getByText('Đã dịch hết video')).toBeInTheDocument()
  })
})
