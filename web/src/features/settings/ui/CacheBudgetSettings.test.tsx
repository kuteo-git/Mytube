import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import { apiJSON } from '@/shared/api/http'
import { CacheBudgetSettings } from './CacheBudgetSettings'

vi.mock('@/shared/api/http', () => ({ apiJSON: vi.fn() }))
const api = vi.mocked(apiJSON)
const GB = 1024 ** 3

beforeEach(() => {
  api.mockReset()
  api.mockImplementation(async (_url, init) =>
    init ? JSON.parse(String(init.body)) : { budgetBytes: 20 * GB },
  )
})

const field = async () => {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <CacheBudgetSettings />
    </QueryClientProvider>,
  )
  const input = screen.getByLabelText('Size (GB)')
  await vi.waitFor(() => expect(input).toHaveValue(20))
  return input
}
const saveButton = () => screen.getByRole('button', { name: 'Save' })

it('shows the budget in GB and saves a new one in bytes', async () => {
  const input = await field()
  expect(saveButton()).toBeDisabled()
  fireEvent.change(input, { target: { value: '50' } })
  fireEvent.click(saveButton())
  expect(await screen.findByRole('status')).toHaveTextContent('Saved.')
  const [, init] = api.mock.calls.at(-1)!
  expect(JSON.parse(String(init?.body))).toEqual({ budgetBytes: 50 * GB })
  expect(saveButton()).toBeDisabled()
})

it('refuses an empty size and one below a gigabyte', async () => {
  const input = await field()
  for (const value of ['', '0', '-3', '0.5']) {
    fireEvent.change(input, { target: { value } })
    expect(saveButton()).toBeDisabled()
    expect(screen.getByRole('alert')).toHaveTextContent('at least 1')
  }
})

it('says so when saving fails', async () => {
  const input = await field()
  api.mockRejectedValueOnce(new Error('down'))
  fireEvent.change(input, { target: { value: '30' } })
  fireEvent.click(saveButton())
  expect(await screen.findByRole('alert')).toHaveTextContent('Could not save')
})
