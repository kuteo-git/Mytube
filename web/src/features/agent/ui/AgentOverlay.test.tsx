import { act, renderHook } from '@testing-library/react'
import { MemoryRouter, useNavigate } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { useClosedByNavigation } from '../application/agent-overlay'

function opened(at: string) {
  const close = vi.fn()
  const { result } = renderHook(
    () => {
      useClosedByNavigation(close)
      return useNavigate()
    },
    { wrapper: ({ children }) => <MemoryRouter initialEntries={[at]}>{children}</MemoryRouter> },
  )
  return { close, navigate: (to: string) => act(() => void result.current(to)) }
}

describe('the agent over the page closes on whatever a card opens', () => {
  it('closes for the video already playing under it, its URL the same', () => {
    const { close, navigate } = opened('/watch/abc?list=kept%3A1')
    navigate('/watch/abc?list=kept%3A1')
    expect(close).toHaveBeenCalledTimes(1)
  })

  it('closes for another page', () => {
    const { close, navigate } = opened('/')
    navigate('/watch/abc')
    expect(close).toHaveBeenCalledTimes(1)
  })

  it('stays open as it is opened from the old address', () => {
    const { close, navigate } = opened('/ask?q=hi')
    navigate('/')
    expect(close).not.toHaveBeenCalled()
  })

  it('is not closed by being drawn', () => {
    const { close } = opened('/watch/abc')
    expect(close).not.toHaveBeenCalled()
  })
})
