import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import type { AgentCard, AgentEvent } from '../domain/agent'

const { answer } = vi.hoisted(() => ({ answer: { events: [] as AgentEvent[] } }))
vi.mock('@/features/agent/infrastructure/agentRepository', () => ({
  agentRepository: {
    conversation: () => Promise.resolve([]),
    ask: (_question: string, _language: string, onEvent: (event: AgentEvent) => void) => {
      answer.events.forEach(onEvent)
      return Promise.resolve()
    },
  },
}))

import { useAgentConversation } from './use-agent'

// "Mở phim tham vọng giàu sang" is answered with no second model call, so the
// cards and the word to open one arrive in one piece (2026-12-27).
it('opens the card although the whole answer came at once', async () => {
  const card = { kind: 'video', id: 'e37' } as AgentCard
  const next = { kind: 'video', id: 'e38' } as AgentCard
  answer.events = [
    { type: 'cards', cards: [card, next], intent: 'playlist', playlistTitle: 'X' },
    { type: 'answerPiece', text: 'Mở tiếp X tập 37 nha.' },
    { type: 'done', intent: 'playlist', playlistTitle: 'X', moreQuery: 'X', openId: 'e37', fallback: false },
  ] as AgentEvent[]
  const onOpen = vi.fn()
  const { result } = renderHook(() => useAgentConversation(onOpen), {
    wrapper: ({ children }) => <QueryClientProvider client={new QueryClient()}>{children}</QueryClientProvider>,
  })
  await act(async () => result.current.ask('mở phim X'))
  expect(onOpen).toHaveBeenCalledWith(card, { question: 'mở phim X', cards: [card, next] })
})
