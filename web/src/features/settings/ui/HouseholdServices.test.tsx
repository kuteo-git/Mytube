import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { useState } from 'react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import {
  newService,
  type AgentService,
  type AgentStatus,
  type NewService,
  type ServiceDraft,
  type ServiceTrial,
} from '@/features/settings/domain/agent-services'
import type { HaDevice, HaSettings as Home } from '@/features/settings/domain/ha-devices'
import { ServiceRefused } from '@/features/settings/infrastructure/settingsRepository'
import { AgentReach } from './AgentReach'
import { HaSettings, HaSwitch } from './HaSettings'
import { HouseholdServices } from './HouseholdServices'

const gold: AgentService = {
  id: 'gold',
  name: 'Gold',
  when: 'the price of gold',
  url: 'https://x.vn/gold',
  headers: 'X-Key: ••••c123',
  params: '',
  read: 'buy = buying',
  enabled: true,
  checkedAt: new Date().toISOString(),
  failure: null,
}
const home: Home = {
  configured: true,
  enabled: true,
  url: 'http://ha:8123',
  headers: 'Authorization: Bearer ••••ab12',
  devices: [{ location: 'Kitchen', name: 'Lamp', entityId: 'light.kitchen' }],
  checkedAt: new Date().toISOString(),
  failure: null,
}

const repo = vi.hoisted(() => ({
  getAgentStatus: vi.fn(),
  getServices: vi.fn(),
  checkServices: vi.fn(),
  saveService: vi.fn(),
  switchService: vi.fn(),
  deleteService: vi.fn(),
  tryService: vi.fn(),
  draftServiceRead: vi.fn(),
  getHaSettings: vi.fn(),
  checkHa: vi.fn(),
  saveHaSettings: vi.fn(),
  saveHaDevices: vi.fn(),
  switchHa: vi.fn(),
  listHaEntities: vi.fn(),
  tryHa: vi.fn(),
}))
vi.mock('@/features/settings/infrastructure/settingsRepository', async (original) => ({
  ...(await original<object>()),
  settingsRepository: repo,
}))

function show(children: React.ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>{children}</MemoryRouter>
    </QueryClientProvider>,
  )
  return client
}

function Page() {
  const [added, setAdded] = useState<NewService[]>([])
  return (
    <>
      <button type="button" onClick={() => setAdded([newService(), ...added])}>
        plus
      </button>
      <HouseholdServices added={added} onAdded={setAdded} />
    </>
  )
}

const field = (name: string) => screen.getByLabelText(name) as HTMLInputElement
const button = (name: string) => screen.getByRole('button', { name }) as HTMLButtonElement
const type = (name: string, value: string) => fireEvent.change(field(name), { target: { value } })
const open = async (name: RegExp) => fireEvent.click(await screen.findByRole('button', { name, expanded: false }))

let kept: AgentService[]
beforeEach(() => {
  vi.resetAllMocks()
  kept = [gold]
  repo.getAgentStatus.mockResolvedValue({ connected: true, error: '' } satisfies AgentStatus)
  repo.getServices.mockImplementation(async () => kept)
  repo.checkServices.mockImplementation(async () => kept)
  repo.getHaSettings.mockResolvedValue(home)
  repo.checkHa.mockResolvedValue(home)
  repo.saveService.mockImplementation(async (draft: ServiceDraft) => {
    const id = draft.id || 'new_one'
    const saved = { ...gold, ...draft, id, headers: draft.headers && 'X-Key: ••••zzzz' }
    kept = kept.some((s) => s.id === id) ? kept.map((s) => (s.id === id ? saved : s)) : [...kept, saved]
    return { id, services: kept }
  })
})

describe('the household services', () => {
  it('opens a new form at the top, and keeps it there once saved', async () => {
    show(<Page />)
    await screen.findByText('Gold')
    fireEvent.click(button('plus'))
    expect(button('Save').disabled).toBe(true)
    type('Name', 'Moon')
    type('When to use it', 'the lunar date')
    type('Address', 'http://127.0.0.1/moon')
    type('Header', 'X-Key: secret-zzzz')
    fireEvent.click(button('Save'))

    await waitFor(() => expect(field('Header').value).toBe('X-Key: ••••zzzz'))
    expect(repo.saveService).toHaveBeenCalledTimes(1)
    const rows = screen.getAllByRole('switch').map((s) => s.getAttribute('aria-label'))
    expect(rows).toEqual(['Use Moon', 'Use Gold'])

    type('When to use it', 'the moon')
    fireEvent.click(button('Save'))
    await waitFor(() => expect(repo.saveService).toHaveBeenCalledTimes(2))
    expect(repo.saveService.mock.calls[1][0]).toMatchObject({ id: 'new_one', when: 'the moon', headers: 'X-Key: ••••zzzz' })
  })

  it('drops what Save refused once it is typed over', async () => {
    repo.saveService.mockRejectedValueOnce(new ServiceRefused({ code: 'header', line: 2 }))
    show(<Page />)
    await open(/^Gold/)
    fireEvent.click(button('Save'))
    expect((await screen.findByRole('alert')).textContent).toContain('line 2')
    type('Header', 'X-Key: k')
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull())
  })

  it('keeps a form opened while another is being saved', async () => {
    let answer: () => void = () => {}
    const save = repo.saveService.getMockImplementation()!
    repo.saveService.mockImplementationOnce(async (draft: ServiceDraft) => {
      await new Promise<void>((resolve) => (answer = resolve))
      return save(draft)
    })
    show(<Page />)
    await screen.findByText('Gold')
    fireEvent.click(button('plus'))
    type('Name', 'Moon')
    type('When to use it', 'x')
    type('Address', 'http://a')
    fireEvent.click(button('Save'))
    await screen.findByText('Saving…')
    fireEvent.click(button('plus'))
    fireEvent.change(screen.getAllByLabelText('Name')[0], { target: { value: 'Second' } })
    act(() => answer())
    await screen.findByText(/^Saved\./)
    expect(screen.getAllByLabelText('Name').map((f) => (f as HTMLInputElement).value)).toEqual(['Second', 'Moon'])
  })

  it('takes no typing while it saves: what came back would replace it', async () => {
    repo.saveService.mockImplementationOnce(() => new Promise(() => {}))
    show(<Page />)
    await open(/^Gold/)
    fireEvent.click(button('Save'))
    await screen.findByText('Saving…')
    for (const name of ['Name', 'When to use it', 'Address', 'Header', 'Param', 'How to read it']) expect(field(name).readOnly).toBe(true)
  })

  it('follows a change made on another device until something is typed', async () => {
    const client = show(<Page />)
    await open(/^Gold/)
    const elsewhere = async (read: string) => {
      kept = [{ ...gold, read }]
      await act(() => client.invalidateQueries())
    }
    await elsewhere('NEW')
    await waitFor(() => expect(field('How to read it').value).toBe('NEW'))
    type('How to read it', 'mine')
    await elsewhere('NEWER')
    expect(field('How to read it').value).toBe('mine')
  })

  it('brings a new form into sight: "+" may be pressed from the bottom of the page', async () => {
    const seen = vi.fn()
    Element.prototype.scrollIntoView = seen
    show(<Page />)
    await screen.findByText('Gold')
    expect(seen).not.toHaveBeenCalled()
    fireEvent.click(button('plus'))
    expect(seen.mock.contexts[0]).toBe(screen.getByText('New service').closest('li'))
  })

  it('says beside Save that what was saved does not answer', async () => {
    const save = repo.saveService.getMockImplementation()!
    repo.saveService.mockImplementation(async (draft: ServiceDraft) => {
      const { id } = await save(draft)
      kept = kept.map((s) => ({ ...s, failure: { code: 'status', status: 401 } }))
      return { id, services: kept }
    })
    show(<Page />)
    await open(/^Gold/)
    fireEvent.click(button('Save'))
    expect(await screen.findByText(/^Saved, but/)).toBeTruthy()
    expect(screen.queryByText(/^Saved\./)).toBeNull()
  })

  it('says how each stands, and what to fix once opened', async () => {
    kept = [{ ...gold, failure: { code: 'status', status: 401 } }, { ...gold, id: 'off', name: 'Off one', enabled: false }]
    show(<Page />)
    expect(await screen.findByText(/^Wrong key \(401\) · just now$/)).toBeTruthy()
    expect(screen.getByText('Off')).toBeTruthy()
    await open(/^Gold/)
    expect(screen.getByRole('alert').textContent).toContain('Check the key in Header or Param')
  })

  it('holds every button while the model writes, and gives the old words back', async () => {
    let answer: (v: { read?: string; error?: string }) => void = () => {}
    repo.draftServiceRead.mockImplementation(() => new Promise((resolve) => (answer = resolve)))
    show(<Page />)
    await open(/^Gold/)
    fireEvent.click(button('Write it for me'))
    await screen.findByText('Writing…')
    for (const name of ['Writing…', 'Test', 'Save', 'Delete']) expect(button(name).disabled).toBe(true)
    expect(field('How to read it').readOnly).toBe(true)
    act(() => answer({ read: 'sell = selling' }))
    await waitFor(() => expect(field('How to read it').value).toBe('sell = selling'))
    fireEvent.click(button('Undo'))
    expect(field('How to read it').value).toBe('buy = buying')

    fireEvent.click(button('Write it for me'))
    await screen.findByText('Writing…')
    act(() => answer({ error: 'no model' }))
    expect((await screen.findByRole('alert')).textContent).toContain('no model')
    expect(field('How to read it').value).toBe('buy = buying')
    expect(button('Save').disabled).toBe(false)
  })

  it('tries what is typed, saves nothing, and shows what the agent chose', async () => {
    const trial: ServiceTrial = {
      chose: [{ tool: 'service_gold', name: 'Gold' }],
      used: true,
      args: { date: '2030-02-02' },
      answer: '[cười] Vàng 14 triệu.',
      text: '{"sell":14450}',
      cut: false,
      failure: null,
      error: '',
      ms: 1400,
    }
    repo.tryService.mockResolvedValueOnce(trial)
    show(<Page />)
    await open(/^Gold/)
    expect(button('Test').disabled).toBe(true)
    type('When to use it', 'gold!')
    type('Try a question', 'gold today?')
    fireEvent.click(button('Test'))
    expect(await screen.findByText('Vàng 14 triệu.')).toBeTruthy()
    expect(screen.getByText(/The agent chose: Gold · 1.4 s/)).toBeTruthy()
    expect(screen.getByText('date = 2030-02-02')).toBeTruthy()
    expect(repo.tryService).toHaveBeenCalledWith(expect.objectContaining({ id: 'gold', when: 'gold!' }), 'gold today?')
    expect(repo.saveService).not.toHaveBeenCalled()

    repo.tryService.mockResolvedValueOnce({ ...trial, chose: [{ tool: 'web_search', name: '' }], used: false, args: {}, answer: '', text: '' })
    fireEvent.click(button('Test'))
    expect(await screen.findByText(/The agent chose: Web search/)).toBeTruthy()
    expect(screen.getByText(/Edit When to use it/)).toBeTruthy()
    expect(screen.queryByText('Vàng 14 triệu.')).toBeNull()
  })

  it('asks before it deletes', async () => {
    repo.deleteService.mockImplementation(async () => (kept = []))
    show(<Page />)
    await open(/^Gold/)
    fireEvent.click(button('Delete'))
    expect(repo.deleteService).not.toHaveBeenCalled()
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Delete' }))
    expect(await screen.findByText('No services yet. Press + to add one.')).toBeTruthy()
  })

  it('offers a template nobody has set up, filled but for its address', async () => {
    show(<Page />)
    fireEvent.click(await screen.findByRole('button', { name: /^Weather/ }))
    expect(field('Name').value).toBe('Weather')
    expect(field('Address').value).toBe('')
    expect(screen.queryByRole('button', { name: /^Weather.*Not set up/ })).toBeNull()
  })
})

describe('what the agent may reach', () => {
  it('counts the services and says Home Assistant answers', async () => {
    kept = [gold, { ...gold, id: 'b', failure: { code: 'timeout' } }]
    show(<AgentReach />)
    expect(await screen.findByText('1 failing')).toBeTruthy()
    expect(await screen.findByText('Home Assistant · Connected')).toBeTruthy()
    expect(screen.getAllByRole('link')).toHaveLength(2)
  })

  // The household's word, 2026-12-27.
  it('is shut while the agent does not answer, and says why', async () => {
    repo.getAgentStatus.mockResolvedValue({ connected: false, error: '401 bad key' } satisfies AgentStatus)
    show(<AgentReach />)
    expect(await screen.findByText(/401 bad key/)).toBeTruthy()
    expect(screen.queryAllByRole('link')).toHaveLength(0)
    expect(repo.checkServices).not.toHaveBeenCalled()
  })
})

describe('smart home control', () => {
  it('has one switch, for all of it', async () => {
    repo.switchHa.mockResolvedValue({ ...home, enabled: false })
    show(<HaSwitch />)
    await waitFor(() => expect(screen.getByRole('switch').getAttribute('aria-checked')).toBe('true'))
    fireEvent.click(screen.getByRole('switch'))
    await waitFor(() => expect(screen.getByRole('switch').getAttribute('aria-checked')).toBe('false'))
  })

  it('keeps its devices folded, and saves them apart from the address', async () => {
    repo.saveHaDevices.mockImplementation(async (devices: HaDevice[]) => ({ ...home, devices }))
    repo.listHaEntities.mockResolvedValue([{ entityId: 'fan.mom', name: 'Fan', state: 'off', area: 'Mom', domain: 'fan' }])
    show(<HaSettings />)
    await open(/^Named devices/)
    const saveDevices = () => screen.getAllByRole('button', { name: 'Save' })[1] as HTMLButtonElement
    expect(saveDevices().disabled).toBe(true)
    fireEvent.click(button('Add a device'))
    fireEvent.click(await screen.findByRole('button', { name: 'Add' }))
    fireEvent.click(button('Remove Lamp'))
    fireEvent.click(saveDevices())
    await waitFor(() => expect(repo.saveHaDevices).toHaveBeenCalledWith([{ location: 'Mom', name: 'Fan', entityId: 'fan.mom' }]))
    expect(repo.saveHaSettings).not.toHaveBeenCalled()
  })

  it('never drops a device whose name was cleared', async () => {
    show(<HaSettings />)
    await open(/^Named devices/)
    type('Name', ' ')
    expect((screen.getAllByRole('button', { name: 'Save' })[1] as HTMLButtonElement).disabled).toBe(true)
    expect(screen.getByText(/needs a name/)).toBeTruthy()
  })

  it('says nothing can be controlled with no devices', async () => {
    repo.getHaSettings.mockResolvedValue({ ...home, devices: [] })
    repo.checkHa.mockResolvedValue({ ...home, devices: [] })
    show(<HaSettings />)
    expect(await screen.findByText(/the agent cannot control anything/)).toBeTruthy()
  })
})
