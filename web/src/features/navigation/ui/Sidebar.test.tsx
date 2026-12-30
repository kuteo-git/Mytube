import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Channel } from '@/features/catalog/domain/video'
import { Sidebar } from './Sidebar'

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

let subscriptions: Channel[]

vi.mock('@/features/catalog/application/queries', () => ({
  useSubscriptions: () => ({ data: subscriptions }),
  useTopics: () => ({
    data: [
      { name: 'Music', videoCount: 12 },
      { name: 'Gaming', videoCount: 3 },
    ],
  }),
}))

let filmsOffered = false

vi.mock('@/features/films/application/queries', () => ({
  useFilmsOffered: () => filmsOffered,
}))

vi.mock('@/features/identity/application/use-profile', () => ({
  useProfiles: () => ({ data: [{ id: 'p1', name: 'Teo' }] }),
  useCurrentProfile: () => ({ id: 'p1' }),
}))

function renderSidebar(mini = false) {
  const client = new QueryClient()
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <Sidebar mini={mini} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const channelLinks = () =>
  screen
    .queryAllByRole('link')
    .filter((a) => a.getAttribute('href')?.startsWith('/channel/'))
    .map((a) => a.textContent?.slice(1))

beforeEach(() => {
  localStorage.clear()
  filmsOffered = false
  subscriptions = [
    channel('c1', 'Small', 1_500),
    channel('c2', 'Trúc Nhân', 2_300_000),
    channel('c3', 'Silent', 0),
    channel('c4', 'Big', 12_000_000),
  ]
})

describe('Sidebar folds', () => {
  it('opens both long lists folded, each with its count and no rows', () => {
    renderSidebar()
    const subs = screen.getByRole('button', { name: /Subscriptions/ })
    const topics = screen.getByRole('button', { name: /Topics/ })
    expect(subs).toHaveAttribute('aria-expanded', 'false')
    expect(topics).toHaveAttribute('aria-expanded', 'false')
    expect(within(subs).getByText('4')).toBeInTheDocument()
    expect(within(topics).getByText('2')).toBeInTheDocument()
    expect(channelLinks()).toEqual([])
    expect(screen.queryByRole('link', { name: /Music/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('searchbox')).not.toBeInTheDocument()
  })

  it('unfolds and folds again on a click of the heading', () => {
    renderSidebar()
    const topics = screen.getByRole('button', { name: /Topics/ })
    fireEvent.click(topics)
    expect(topics).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByRole('link', { name: /Music/ })).toHaveAttribute('href', '/topic/Music')
    fireEvent.click(topics)
    expect(topics).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByRole('link', { name: /Music/ })).not.toBeInTheDocument()
  })

  it('remembers the choice across a remount, per section', () => {
    renderSidebar()
    fireEvent.click(screen.getByRole('button', { name: /Subscriptions/ }))
    cleanup()
    renderSidebar()
    expect(screen.getByRole('button', { name: /Subscriptions/ })).toHaveAttribute(
      'aria-expanded',
      'true',
    )
    expect(screen.getByRole('button', { name: /Topics/ })).toHaveAttribute('aria-expanded', 'false')
  })
})

describe('Sidebar subscriptions', () => {
  const open = () => {
    renderSidebar()
    fireEvent.click(screen.getByRole('button', { name: /Subscriptions/ }))
  }

  it('lists the largest audience first with a compact count on the right', () => {
    open()
    expect(channelLinks()).toEqual(['Big12M', 'Trúc Nhân2.3M', 'Small1.5K', 'Silent'])
  })

  it('shows no count for a channel with no subscribers', () => {
    open()
    const row = screen.getByRole('link', { name: /Silent/ })
    expect(row.textContent?.slice(1)).toBe('Silent')
  })

  it('finds a channel without its accents', () => {
    open()
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search channels' }), {
      target: { value: 'truc' },
    })
    expect(channelLinks()).toEqual(['Trúc Nhân2.3M'])
  })

  it('says so when nothing matches', () => {
    open()
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search channels' }), {
      target: { value: 'zzzz' },
    })
    expect(channelLinks()).toEqual([])
    expect(screen.getByText('No channel matches')).toBeInTheDocument()
  })
})

describe('Sidebar links', () => {
  it('has no Storage entry, it lives under Settings', () => {
    renderSidebar()
    const hrefs = screen.getAllByRole('link').map((a) => a.getAttribute('href'))
    expect(hrefs).not.toContain('/storage')
    expect(hrefs).not.toContain('/settings/storage')
  })

  it('leaves the mini rail as icon links with no folds', () => {
    renderSidebar(true)
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
    expect(screen.getAllByRole('link').map((a) => a.getAttribute('href'))).toEqual([
      '/',
      '/tiktok',
      '/saved',
      '/history',
      '/charts',
      '/settings',
      '/account',
      '/watch-later',
      '/playlists',
    ])
  })
})

describe('Sidebar films', () => {
  const hrefs = () => screen.getAllByRole('link').map((a) => a.getAttribute('href'))

  it('draws no Films group while the server has no Plex answering', () => {
    renderSidebar()
    expect(screen.queryByRole('heading', { name: 'Films' })).not.toBeInTheDocument()
    expect(hrefs().filter((h) => h?.startsWith('/films'))).toEqual([])
  })

  it('draws one Films entry after TikTok once Plex answers, as on the phone', () => {
    filmsOffered = true
    renderSidebar()
    expect(screen.queryByRole('heading', { name: 'Films' })).not.toBeInTheDocument()
    expect(hrefs().slice(0, 4)).toEqual(['/', '/tiktok', '/films', '/saved'])
    expect(hrefs().filter((h) => h?.startsWith('/films'))).toEqual(['/films'])
  })

  it('puts Films in the same place on the mini rail', () => {
    filmsOffered = true
    renderSidebar(true)
    expect(hrefs()).toEqual([
      '/',
      '/tiktok',
      '/films',
      '/saved',
      '/history',
      '/charts',
      '/settings',
      '/account',
      '/watch-later',
      '/playlists',
    ])
  })
})

describe('Sidebar TikTok', () => {
  afterEach(() => window.localStorage.clear())

  it('comes right after Home, and goes when Settings takes it away', () => {
    const { unmount } = renderSidebar()
    expect(screen.getByRole('link', { name: 'Short videos' })).toHaveAttribute('href', '/tiktok')
    unmount()
    window.localStorage.setItem('yt-tiktok-tab-v1', 'off')
    renderSidebar()
    expect(screen.queryByRole('link', { name: 'Short videos' })).not.toBeInTheDocument()
  })
})
