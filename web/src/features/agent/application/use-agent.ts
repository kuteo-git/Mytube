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

const nothingArrived = (e: AgentExchange) =>
  !e.reply && !e.answer && e.cards.length === 0 && e.facts.length === 0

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

/** The video a conversation is about: where it plays now, and how to send it elsewhere. */
export interface AgentVideo {
  videoId: string
  /** The playhead, read as a question is asked. */
  playhead: () => number
  /** Where the answer said to go. */
  onSeek: (seconds: number) => void
}

// As the phone (GUIDE_AGAIN_MILLIS, GUIDE_ASKS): the model takes a minute or
// two over a long video, and a video it never finishes is not asked for ever.
const GUIDE_AGAIN_MS = 15_000
const GUIDE_ASKS = 8

/**
 * A video's chapters and the questions worth asking about it, asked again
 * while the gateway is still writing them, a few times at most.
 */
export function useVideoGuide(videoId: string | undefined) {
  const language = useTranslation().i18n.language
  return useQuery({
    queryKey: [...agentKeys.all, 'guide', videoId, language],
    queryFn: () => repo.videoGuide(videoId ?? '', language),
    enabled: Boolean(videoId),
    refetchInterval: (query) =>
      query.state.data?.status === 'making' && query.state.dataUpdateCount < GUIDE_ASKS ? GUIDE_AGAIN_MS : false,
    staleTime: 5 * 60_000,
    retry: false,
  })
}

/**
 * The conversation with the agent: the turns the gateway kept for this
 * profile (over a [video], for that video), then the ones asked here, the
 * last one streaming in.
 *
 * The kept turns are read once per visit (the gateway writes each answer into
 * them, so reading them again would show a question twice); what is asked
 * here is held here. The last question wins, never the last answer: asking
 * again ends the one still being answered.
 */
export function useAgentConversation(
  onOpen: (card: AgentCard, exchange: Pick<AgentExchange, 'question' | 'cards'>) => void,
  video?: AgentVideo,
) {
  const me = useProfileScope()
  const language = useTranslation().i18n.language
  const videoId = video?.videoId ?? ''
  const kept = useQuery({
    queryKey: [...agentKeys.all, 'conversation', me, language, videoId],
    queryFn: () => repo.conversation(language, videoId || undefined),
    staleTime: 0,
    gcTime: 0,
    refetchOnWindowFocus: false,
    retry: false,
  })
  const [asked, setAsked] = useState<AgentExchange[]>([])
  const asking = useRef<AbortController | null>(null)
  const openRef = useRef(onOpen)
  openRef.current = onOpen
  const videoRef = useRef(video)
  videoRef.current = video

  // Another profile's conversation, or another video's, is another conversation.
  useEffect(() => {
    asking.current?.abort()
    setAsked([])
  }, [me, videoId])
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

      // Asked again, a question that failed is replaced, not repeated under
      // its error; one left before anything of its answer came is dropped.
      setAsked((all) => [
        ...all.flatMap((e): AgentExchange[] => {
          if (e.status === 'failed' && e.question === text) return []
          if (e.status !== 'asking') return [e]
          return nothingArrived(e) ? [] : [{ ...e, status: 'answered' }]
        }),
        newExchange(number, text),
      ])

      let cards: AgentCard[] = []
      const over = videoRef.current
      repo
        .ask(
          text,
          language,
          (event) => {
            if (controller.signal.aborted) return
            update((e) => exchangeAfter(e, event))
            // Kept here and not read back from the state, which React may not
            // have written yet when the end arrives in the same piece.
            if (event.type === 'cards') cards = event.cards
            if (event.type === 'done') {
              if (over && event.seekSeconds !== undefined) over.onSeek(event.seekSeconds)
              const card = autoOpened(cards, event.openId)
              if (card) openRef.current(card, { question: text, cards })
            }
          },
          controller.signal,
          over ? { videoId: over.videoId, positionSeconds: over.playhead() } : undefined,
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
