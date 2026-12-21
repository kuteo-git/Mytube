import { ArrowUp, Sparkles } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useLocation } from 'react-router-dom'

import { closeAgent, useAgentOverlay } from '@/features/agent/application/agent-overlay'
import { useAgentConversation, useAgentSuggestions } from '@/features/agent/application/use-agent'
import type { AgentCard, AgentExchange } from '@/features/agent/domain/agent'
import { AgentExchangeView, useOpenAgentCard } from '@/features/agent/ui/AgentExchangeView'
import { BlurOverlay } from '@/shared/ui/BlurOverlay'

/**
 * The search agent, over whatever is on screen, the page under it blurred:
 * opened by the search button (its conversation) or by a question typed in
 * the search box (asked in it), as on the phone. Closed by a press on the
 * blur around it, Escape, or a card opened from it.
 */
export function AgentOverlay() {
  const { t } = useTranslation()
  const { open } = useAgentOverlay()
  const { pathname } = useLocation()

  // A page opened from the conversation (a card, a channel) is what is read
  // next; `/ask` is only the old way in, which opens this over Home.
  const was = useRef(pathname)
  useEffect(() => {
    if (was.current !== pathname && was.current !== '/ask') closeAgent()
    was.current = pathname
  }, [pathname])

  return (
    <BlurOverlay open={open} onClose={closeAgent} label={t('agent.title')} keep>
      <Conversation />
    </BlurOverlay>
  )
}

function Conversation() {
  const { t } = useTranslation()
  const { open, question, n } = useAgentOverlay()
  const openCardThere = useOpenAgentCard()
  const openCard = useCallback(
    (card: AgentCard, exchange: Pick<AgentExchange, 'question' | 'cards'>) => {
      closeAgent()
      openCardThere(card, exchange)
    },
    [openCardThere],
  )
  const { exchanges, ready, ask } = useAgentConversation(openCard)
  const { data: suggestions } = useAgentSuggestions()
  const [input, setInput] = useState('')
  const list = useRef<HTMLDivElement>(null)
  const field = useRef<HTMLInputElement>(null)

  // Asked once per opening that brought a question.
  const asked = useRef(0)
  useEffect(() => {
    if (!ready || !question || asked.current === n) return
    asked.current = n
    ask(question)
  }, [ready, question, n, ask])

  useEffect(() => {
    if (open && !question) field.current?.focus()
  }, [open, question, n])

  // The newest question rests at the top, its answer written in under it,
  // reached at once: a glide down the whole conversation is not reading.
  const newest = exchanges.length
  useEffect(() => {
    const box = list.current
    const last = box?.lastElementChild as HTMLElement | null
    if (box && last) box.scrollTo({ top: last.offsetTop })
  }, [newest, open])

  const send = (text: string) => {
    if (!text.trim()) return
    ask(text)
    setInput('')
  }

  return (
    // The sides' room is inside the list, so a row that bleeds into it (the
    // films' posters) never makes the list scroll sideways.
    <div className="flex h-full min-h-0 flex-col py-4">
      <header className="flex h-10 shrink-0 items-center gap-2 px-4 pb-2">
        <Sparkles size={18} className="text-text-2" />
        <h2 className="min-w-0 flex-1 truncate text-base font-medium">{t('agent.title')}</h2>
      </header>

      <div
        ref={list}
        className="no-scrollbar relative flex min-h-0 flex-1 flex-col gap-10 overflow-x-hidden overflow-y-auto overscroll-contain px-4 pb-6"
      >
        {ready && exchanges.length === 0 && !question && (
          <div className="flex flex-col gap-3 py-6">
            <p className="text-xl font-medium">{t('agent.hint')}</p>
            <p className="text-text-2">{t('agent.empty')}</p>
          </div>
        )}
        {exchanges.map((exchange, i) => (
          <AgentExchangeView
            key={exchange.number}
            exchange={exchange}
            onRetry={send}
            // Room under the last question for it to rest at the top before its answer does.
            last={i === exchanges.length - 1}
            room="min-h-full"
          />
        ))}
      </div>

      <div className="shrink-0 px-4 pt-2">
        {(suggestions?.length ?? 0) > 0 && exchanges.length === 0 && (
          <div className="no-scrollbar -mx-4 mb-3 flex gap-2 overflow-x-auto px-4">
            {suggestions?.map((chip) => (
              <button
                key={chip}
                type="button"
                onClick={() => send(chip)}
                className="shrink-0 rounded-full bg-surface px-3 py-1.5 text-sm transition-colors duration-150 ease-out hover:bg-surface-hover"
              >
                {chip}
              </button>
            ))}
          </div>
        )}
        <form
          onSubmit={(e) => {
            e.preventDefault()
            send(input)
          }}
          className="flex h-12 items-center rounded-full border border-line bg-surface-input pr-1.5 focus-within:border-ring"
        >
          <input
            ref={field}
            value={input}
            onChange={(e) => setInput(e.target.value)}
            placeholder={t('agent.placeholder')}
            aria-label={t('agent.placeholder')}
            className="h-full min-w-0 flex-1 rounded-l-full bg-transparent px-4 text-base outline-none placeholder:text-text-2"
          />
          <button
            type="submit"
            aria-label={t('agent.send')}
            disabled={!input.trim()}
            className="grid h-9 w-9 place-items-center rounded-full bg-text text-bg transition-opacity duration-150 ease-out disabled:opacity-30"
          >
            <ArrowUp size={18} />
          </button>
        </form>
      </div>
    </div>
  )
}
