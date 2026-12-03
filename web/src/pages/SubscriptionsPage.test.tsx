import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import type { Channel } from '@/features/catalog/domain/video'
import { SubscriptionsPage } from './SubscriptionsPage'

const channel = (id: string, name: string, subscriberCount: number): Channel => ({
  id,
  name,
  handle: '',
  avatarPath: '',
  bannerPath: '',
  subscriberCount,
  verified: false,
  subscribed: false,
})

vi.mock('@/features/catalog/application/queries', () => ({
  useSubscriptions: () => ({
    isPending: false,
    isError: false,
    data: [
      channel('c1', 'Small', 1_500),
      channel('c2', 'Trúc Nhân', 2_300_000),
      channel('c3', 'Silent', 0),
      channel('c4', 'Big', 12_000_000),
    ],
  }),
}))

function renderPage() {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter>
        <SubscriptionsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const rows = () => screen.getAllByRole('link').map((a) => a.textContent?.slice(1))

describe('SubscriptionsPage', () => {
  it('orders by subscribers, largest first, with the compact count', () => {
    renderPage()
    expect(rows()).toEqual(['Big12M', 'Trúc Nhân2.3M', 'Small1.5K', 'Silent'])
  })

  it('searches without accents', () => {
    renderPage()
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search channels' }), {
      target: { value: 'truc' },
    })
    expect(rows()).toEqual(['Trúc Nhân2.3M'])
  })

  it('says so when nothing matches', () => {
    renderPage()
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search channels' }), {
      target: { value: 'zzzz' },
    })
    expect(screen.queryAllByRole('link')).toEqual([])
    expect(screen.getByText('No channel matches')).toBeInTheDocument()
  })
})
