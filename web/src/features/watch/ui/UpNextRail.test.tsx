import { fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import type { Video } from '@/features/catalog/domain/video'
import { AskOrRail, UpNextRail } from './UpNextRail'

const video = (id: string, title: string) =>
  ({
    id,
    title,
    channel: { id: 'ted', name: 'TED' },
    thumbnailPath: '',
    durationSeconds: 60,
    viewCount: 0,
    publishedAt: '',
    addedAt: '2020-01-01T00:00:00Z',
  }) as unknown as Video

vi.mock('@/features/catalog/application/queries', () => ({
  useUpNext: () => ({
    data: [video('b', 'Second talk')],
    fetchNextPage: vi.fn(),
    hasNextPage: false,
    isFetchingNextPage: false,
  }),
}))

function Rail() {
  const [asking, setAsking] = useState(false)
  return (
    <MemoryRouter>
      <UpNextRail
        current={video('a', 'First talk')}
        exclude={new Set()}
        ask={{
          active: asking,
          onAsk: () => setAsking(true),
          onLeave: () => setAsking(false),
          panel: <p>the conversation</p>,
        }}
      />
    </MemoryRouter>
  )
}

describe('the agent beside the picture', () => {
  it("is the rail's first tab, and takes the rail's place while chosen", () => {
    render(<Rail />)
    const tabs = screen.getAllByRole('tab').map((t) => t.textContent)
    expect(tabs).toEqual(['Ask', 'All', 'From TED'])
    expect(screen.getByText('Second talk')).toBeTruthy()

    fireEvent.click(screen.getByRole('tab', { name: 'Ask' }))
    expect(screen.getByText('the conversation')).toBeTruthy()
    expect(screen.queryByText('Second talk')).toBeNull()
    expect(screen.getByRole('tab', { name: 'Ask' }).getAttribute('aria-selected')).toBe('true')
    expect(screen.getByRole('tab', { name: 'All' }).getAttribute('aria-selected')).toBe('false')

    fireEvent.click(screen.getByRole('tab', { name: 'From TED' }))
    expect(screen.queryByText('the conversation')).toBeNull()
    expect(screen.getByRole('tab', { name: 'From TED' }).getAttribute('aria-selected')).toBe('true')
  })

  it('has no tab where the page does not offer the agent', () => {
    render(
      <MemoryRouter>
        <UpNextRail current={video('a', 'First talk')} exclude={new Set()} />
      </MemoryRouter>,
    )
    expect(screen.getAllByRole('tab').map((t) => t.textContent)).toEqual(['All', 'From TED'])
  })

  it('sits beside a rail with no tabs of its own, as Ask and Up next', () => {
    const onAsk = vi.fn()
    const { rerender } = render(
      <AskOrRail
        ask={{
          active: false,
          onAsk,
          onLeave: vi.fn(),
          panel: <p>the conversation</p>,
        }}
      >
        <p>the queue</p>
      </AskOrRail>,
    )
    expect(screen.getAllByRole('tab').map((t) => t.textContent)).toEqual(['Ask', 'Up next'])
    expect(screen.getByText('the queue')).toBeTruthy()
    fireEvent.click(screen.getByRole('tab', { name: 'Ask' }))
    expect(onAsk).toHaveBeenCalled()

    rerender(
      <AskOrRail
        ask={{
          active: true,
          onAsk,
          onLeave: vi.fn(),
          panel: <p>the conversation</p>,
        }}
      >
        <p>the queue</p>
      </AskOrRail>,
    )
    expect(screen.getByText('the conversation')).toBeTruthy()
    expect(screen.queryByText('the queue')).toBeNull()
  })
})
