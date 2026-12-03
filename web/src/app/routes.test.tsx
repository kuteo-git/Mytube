import { render, screen } from '@testing-library/react'
import { MemoryRouter, Routes, useLocation } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { PlayerProvider } from '@/features/watch/application/player-context'
import { pageRoutes } from './routes'

vi.mock('@/pages/StoragePage', () => ({ StoragePage: () => <p>storage page</p> }))
vi.mock('@/pages/ActivityPage', () => ({ ActivityPage: () => <p>activity page</p> }))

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
})
