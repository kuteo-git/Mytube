import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { PlayerProvider } from '@/features/watch/application/player-context'
import { MOBILE_BREAKPOINT } from '@/features/watch/application/player-geometry'
import { ProxySettingsPage, TranslationSettingsPage } from './SettingsSectionPage'

vi.mock('@/features/settings/application/queries', () => ({
  useTranslateConfig: () => ({ data: undefined }),
  useSaveTranslateConfig: () => ({ mutate: () => {}, isPending: false }),
  useTestTranslate: () => ({ mutate: () => {}, isPending: false, data: undefined }),
  useTranslateModels: () => ({ mutate: () => {}, data: [], isPending: false, isPaused: false }),
  useColdConfig: () => ({ data: undefined }),
  useSaveColdConfig: () => ({ mutate: () => {}, isPending: false, isSuccess: false }),
  useColdStatus: () => ({ data: undefined }),
  useClearColdFinished: () => ({ mutate: () => {}, isPending: false }),
}))

vi.mock('@/features/settings/ui/ProxySettings', () => ({
  ProxySettings: () => <div>proxy panel</div>,
}))

function Where() {
  const { pathname } = useLocation()
  return <output data-testid="where">{pathname}</output>
}

function renderAt(width: number, entries: string[], index = entries.length - 1) {
  Object.defineProperty(window, 'innerWidth', { value: width, configurable: true })
  Object.defineProperty(window, 'innerHeight', { value: 800, configurable: true })
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter initialEntries={entries} initialIndex={index}>
        <PlayerProvider isWatch={false}>
          <Where />
          <Routes>
            <Route path="/settings" element={<p>menu</p>} />
            <Route path="/elsewhere" element={<p>elsewhere</p>} />
            <Route path="/settings/proxy" element={<ProxySettingsPage />} />
            <Route path="/settings/translation" element={<TranslationSettingsPage />} />
          </Routes>
        </PlayerProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const desktop = (entries: string[]) => renderAt(1440, entries)
const phone = (entries: string[]) => renderAt(MOBILE_BREAKPOINT - 40, entries)
const where = () => screen.getByTestId('where').textContent

beforeEach(() => {
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: false,
    media: query,
    onchange: null,
    addEventListener: () => {},
    removeEventListener: () => {},
    addListener: () => {},
    removeListener: () => {},
    dispatchEvent: () => false,
  }))
})

afterEach(() => {
  window.history.replaceState(null, '')
})

describe('Settings detail back button on a desktop', () => {
  it('goes to the menu when opened cold', () => {
    window.history.replaceState({ idx: 0 }, '')
    desktop(['/settings/proxy'])
    fireEvent.click(screen.getByRole('button', { name: 'Back' }))
    expect(where()).toBe('/settings')
    expect(screen.getByText('menu')).toBeInTheDocument()
  })

  it('pops to the previous entry when there is history', () => {
    window.history.replaceState({ idx: 1 }, '')
    desktop(['/elsewhere', '/settings/proxy'])
    fireEvent.click(screen.getByRole('button', { name: 'Back' }))
    expect(where()).toBe('/elsewhere')
  })
})

describe('Translation screen', () => {
  it('shows the hot and the cold panel on a desktop', () => {
    desktop(['/settings/translation'])
    expect(screen.getByRole('heading', { name: 'Translation' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Cold translation' })).toBeInTheDocument()
  })

  it('still shows the cold panel on a phone, with the hot one headless', () => {
    phone(['/settings/translation'])
    expect(screen.queryByRole('heading', { name: 'Translation' })).not.toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Cold translation' })).toBeInTheDocument()
  })
})

describe('Settings detail on a phone', () => {
  it('draws no in-page back button, the shell has the back bar', () => {
    phone(['/settings/proxy'])
    expect(screen.getByText('proxy panel')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Back' })).not.toBeInTheDocument()
  })
})
