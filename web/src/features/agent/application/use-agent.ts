import { useQuery } from '@tanstack/react-query'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  autoOpened,
  exchangeAfter,
  newExchange,
  type AgentCard,
  type AgentExchange,
} from '@/features/agent/domain/agent'
import { agentRepository as repo } from '@/features/agent/infrastructure/agentRepository'
import { useProfileScope } from '@/features/identity/application/use-profile-scope'

export const agentKeys = { all: ['agent'] as const }

/** The questions offered before anything is asked, per profile and language. */
export function useAgentSuggestions() {
  const me = useProfileScope()
  const language = useTranslation().i18n.language
  return useQuery({
    queryKey: [...agentKeys.all, 'suggestions', me, language],
    queryFn: () => repo.suggestions(language),
    staleTime: 10 * 60_000,
    retry: false,
  })
}

/**
 * The conversation with the agent: the turns the gateway kept for this
 * profile, then the ones asked on this page, the last one streaming in.
 *
 * The kept turns are read once per visit (the gateway writes each answer into
 * them, so reading them again would show a question twice); what is asked
 * here is held here. The last question wins, never the last answer: asking
 * again ends the one still being answered.
 */
export function useAgentConversation(onOpen: (card: AgentCard) => void) {
  const me = useProfileScope()
  const language = useTranslation().i18n.language
  const kept = useQuery({
    queryKey: [...agentKeys.all, 'conversation', me, language],
    queryFn: () => repo.conversation(language),
    staleTime: 0,
    gcTime: 0,
    refetchOnWindowFocus: false,
    retry: false,
  })
  const [asked, setAsked] = useState<AgentExchange[]>([])
  const asking = useRef<AbortController | null>(null)
  const openRef = useRef(onOpen)
  openRef.current = onOpen

  // Another profile's conversation is another conversation.
  useEffect(() => {
    asking.current?.abort()
    setAsked([])
  }, [me])
  useEffect(() => () => asking.current?.abort(), [])

  const keptTurns = kept.data ?? []
  const exchanges = [...keptTurns, ...asked]
  // Read by `ask` through a ref, so `ask` stays one function: a caller that
  // asks from an effect is not run again by its own question.
  const lastNumber = useRef(0)
  lastNumber.current = exchanges.at(-1)?.number ?? 0

  const ask = useCallback(
    (question: string) => {
      const text = question.trim()
      if (!text) return
      asking.current?.abort()
      const controller = new AbortController()
      asking.current = controller
      const number = ++lastNumber.current
      const update = (change: (e: AgentExchange) => AgentExchange) =>
        setAsked((all) => all.map((e) => (e.number === number ? change(e) : e)))

      setAsked((all) => [
        ...all.map((e): AgentExchange => (e.status === 'asking' ? { ...e, status: 'answered' } : e)),
        newExchange(number, text),
      ])

      let cards: AgentCard[] = []
      repo
        .ask(
          text,
          language,
          (event) => {
            if (controller.signal.aborted) return
            update((e) => {
              const next = exchangeAfter(e, event)
              cards = next.cards
              return next
            })
            if (event.type === 'done') {
              const card = autoOpened(cards, event.openId)
              if (card) openRef.current(card)
            }
          },
          controller.signal,
        )
        .then(
          // A stream that ended without its last line still ended.
          () => update((e) => (e.status === 'asking' ? { ...e, status: 'answered' } : e)),
          () => {
            if (!controller.signal.aborted) update((e) => ({ ...e, status: 'failed' }))
          },
        )
    },
    [language],
  )

  return {
    exchanges,
    /** Whether the kept turns have been read (or could not be): a question asked before is shown twice. */
    ready: !kept.isPending,
    ask,
  }
}
