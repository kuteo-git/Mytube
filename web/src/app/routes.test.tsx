import { render, screen } from '@testing-library/react'
import { MemoryRouter, Routes, useLocation } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { PlayerProvider } from '@/features/watch/application/player-context'
import { pageRoutes } from './routes'

vi.mock('@/pages/StoragePage', () => ({ StoragePage: () => <p>storage page</p> }))
vi.mock('@/pages/ActivityPage', () => ({ ActivityPage: () => <p>activity page</p> }))
vi.mock('@/pages/FilmsPage', () => ({ FilmsPage: () => <p>films page</p> }))
vi.mock('@/pages/FilmShelfPage', () => ({ FilmShelfPage: () => <p>shelf page</p> }))

function Where() {
  return <output data-testid="where">{useLocation().pathname}</output>
}

describe('routes', () => {
  it.each([
    ['/storage', '/settings/storage'],
    ['/activity', '/settings/activity'],
  ])('sends the old %s to %s', (from, to) => {
    vi.stubGlobal('matchMedia', () => ({
      matches: false,
      addEventListener: () => {},
      removeEventListener: () => {},
    }))
    render(
      <MemoryRouter initialEntries={[from]}>
        <PlayerProvider isWatch={false}>
          <Where />
          <Routes>{pageRoutes}</Routes>
        </PlayerProvider>
      </MemoryRouter>,
    )
    expect(screen.getByTestId('where').textContent).toBe(to)
  })

  it.each([
    ['/films', 'films page'],
    ['/films/plex-923', 'films page'],
    ['/films/shelf/section-1', 'shelf page'],
    ['/films/shelf/section-1/plex-923', 'shelf page'],
    ['/films/shelf/genre-Phim%20H%C3%A0nh%20%C4%90%E1%BB%99ng', 'shelf page'],
  ])('opens %s on the %s, not the catch-all', (path, page) => {
    vi.stubGlobal('matchMedia', () => ({
      matches: false,
      addEventListener: () => {},
      removeEventListener: () => {},
    }))
    render(
      <MemoryRouter initialEntries={[path]}>
        <PlayerProvider isWatch={false}>
          <Where />
          <Routes>{pageRoutes}</Routes>
        </PlayerProvider>
      </MemoryRouter>,
    )
    expect(screen.getByTestId('where').textContent).toBe(path)
    expect(screen.getByText(page)).toBeInTheDocument()
  })
})
