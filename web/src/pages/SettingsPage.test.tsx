import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { PlayerProvider } from '@/features/watch/application/player-context'
import { MOBILE_BREAKPOINT } from '@/features/watch/application/player-geometry'
import { SettingsPage } from './SettingsPage'

vi.mock('@/features/settings/application/queries', () => ({
  useVoices: () => ({ data: { default: 'Đức Trí', voices: ['Mai Anh'] } }),
  useTTSConfig: () => ({ data: { baseUrl: '', model: '', voice: '', hasKey: false, keyHint: '' } }),
  useSaveTTSConfig: () => ({ mutate: () => {}, isPending: false, isSuccess: false }),
  useTestTTS: () => ({ mutate: () => {}, isPending: false, data: undefined }),
  useTranslateConfig: () => ({ data: undefined }),
  useSaveTranslateConfig: () => ({ mutate: () => {}, isPending: false }),
  useTestTranslate: () => ({ mutate: () => {}, isPending: false, data: undefined }),
  useTranslateModels: () => ({ mutate: () => {}, data: [], isPending: false, isPaused: false }),
  // Where captions can be asked for when YouTube is refusing this address.
  useProxyConfig: () => ({ data: undefined }),
  useSaveProxyConfig: () => ({ mutate: () => {}, isPending: false, isSuccess: false }),
  useTestProxy: () => ({ mutate: () => {}, isPending: false, data: undefined }),
  useRanking: () => ({ data: {}, isPending: false, isError: false, refetch: () => {} }),
  useColdConfig: () => ({ data: undefined }),
  useSaveColdConfig: () => ({ mutate: () => {}, isPending: false, isSuccess: false }),
  useColdStatus: () => ({ data: undefined }),
  useClearColdFinished: () => ({ mutate: () => {}, isPending: false }),
  useSaveRanking: () => ({ mutate: () => {}, isPending: false }),
}))

vi.mock('@/features/settings/ui/FeedMixSettings', () => ({
  FeedMixSettings: () => <div>feed mix panel</div>,
}))

vi.mock('@/features/settings/ui/AdvancedSettings', () => ({
  AdvancedSettings: () => <div>advanced panel</div>,
}))

// Mocked so the assertion below is about this page rendering them at all,
// rather than about anything the real panels happen to put on screen.
vi.mock('@/features/identity/ui/ProfileSettings', () => ({
  ProfileSettings: () => <div>profile panel</div>,
}))

vi.mock('@/features/settings/ui/YouTubeAccountSettings', () => ({
  YouTubeAccountSettings: () => <div>youtube account panel</div>,
}))

function renderAt(width: number) {
  Object.defineProperty(window, 'innerWidth', { value: width, configurable: true })
  Object.defineProperty(window, 'innerHeight', { value: 800, configurable: true })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <PlayerProvider isWatch={false}>
          <SettingsPage />
        </PlayerProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const phone = () => renderAt(MOBILE_BREAKPOINT - 40)
const desktop = () => renderAt(1440)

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

describe('Settings on a phone', () => {
  it('is a list of screens rather than a stack of panels', () => {
    // Three panels of sliders down a 390px column is a page you scroll through
    // hunting for the one control you came for, and it is never the one on top.
    phone()
    expect(screen.queryByText('feed mix panel')).not.toBeInTheDocument()
    expect(screen.queryByText('advanced panel')).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: /^Home feed/ })).toHaveAttribute(
      'href',
      '/settings/feed',
    )
  })

  it('leads to everything a phone cannot reach any other way', () => {
    // The other half of the bottom bar's ceiling. Saved has nothing else at
    // all, so dropping it from the bar without landing it here would strand
    // it. Storage and Activity are settings screens now, among the ones below.
    phone()
    const hrefs = screen.getAllByRole('link').map((a) => a.getAttribute('href'))
    expect(hrefs).toEqual([
      '/saved',
      // YouTube's charts: in the sidebar on a desktop, and nowhere else here.
      '/charts',
      // Everything belonging to this account, in one group and in the order
      // the desktop rail uses. The profile leads it: it decides whose every
      // other setting here is. A phone has no sidebar and the bottom bar is
      // full at five, so this is the way in — the avatar being the other door
      // to the same room.
      '/profile',
      '/account',
      '/watch-later',
      '/playlists',
      '/settings/feed',
      '/settings/narration',
      '/settings/translation',
      '/settings/search',
      '/settings/tiktok',
      '/settings/plex',
      '/settings/storage',
      '/settings/proxy',
      '/settings/activity',
      '/settings/advanced',
    ])
  })

  it('leads with the one entry that is content', () => {
    // Saved is somewhere you go to watch something you kept. The rest are read
    // when you have decided to change or check something.
    phone()
    expect(screen.getAllByRole('link')[0]).toHaveAccessibleName('Saved')
  })
})

describe('Settings on a desktop', () => {
  it('leaves the account to the account screens', () => {
    // The profile and the YouTube connection moved into the Account group, on
    // the rail and in the phone's Settings alike — and this page went on
    // rendering them as well, so the desktop had both panels twice: once behind
    // their own sidebar entry and once stacked at the top of Settings. Two ways
    // in is fine; two copies of the same controls is not, because changing one
    // leaves somebody looking at the other.
    desktop()
    expect(screen.queryByText('profile panel')).not.toBeInTheDocument()
    expect(screen.queryByText('youtube account panel')).not.toBeInTheDocument()
  })

  it('is a menu of the settings screens, not the panels stacked', () => {
    desktop()
    expect(screen.queryByText('feed mix panel')).not.toBeInTheDocument()
    const hrefs = screen.getAllByRole('link').map((a) => a.getAttribute('href'))
    expect(hrefs).toEqual([
      '/settings/feed',
      '/settings/narration',
      '/settings/translation',
      '/settings/search',
      '/settings/tiktok',
      '/settings/plex',
      '/settings/storage',
      '/settings/proxy',
      '/settings/activity',
      '/settings/advanced',
    ])
  })

  it('says under each screen what it is for', () => {
    desktop()
    expect(screen.getByRole('link', { name: /^Storage/ })).toHaveTextContent(
      'Where videos are kept and how much disk they may use',
    )
    expect(screen.getByRole('link', { name: /^Activity/ })).toHaveTextContent(
      'Library scans: what came in, and when',
    )
  })
})
