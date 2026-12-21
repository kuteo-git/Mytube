import { ArrowUp, Sparkles } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useLocation, useSearchParams } from 'react-router-dom'

import { useAgentConversation, useAgentSuggestions } from '@/features/agent/application/use-agent'
import { AgentExchangeView, useOpenAgentCard } from '@/features/agent/ui/AgentExchangeView'

/**
 * The search agent, as a conversation: a question typed in the search box
 * arrives as `?q=` and is asked once the kept turns are read, then the URL
 * forgets it, so going back or reloading never asks it again.
 */
export function AgentPage() {
  const { t } = useTranslation()
  const [params, setParams] = useSearchParams()
  const openCard = useOpenAgentCard()
  const { exchanges, ready, ask } = useAgentConversation(openCard)
  const { data: suggestions } = useAgentSuggestions()
  const [input, setInput] = useState('')
  const end = useRef<HTMLDivElement>(null)

  const arriving = params.get('q') ?? ''
  // Asked once per arrival (the same question searched again is a new one),
  // whatever renders before the URL forgets it.
  const arrival = useLocation().key
  const handled = useRef('')
  useEffect(() => {
    if (!ready || !arriving || handled.current === arrival) return
    handled.current = arrival
    ask(arriving)
    setParams({}, { replace: true })
  }, [ready, arriving, arrival, ask, setParams])

  // A new question is brought to the top, and its answer read from there:
  // following the end would push the words off the page for the cards.
  useEffect(() => {
    end.current?.lastElementChild?.scrollIntoView({ block: 'start', behavior: 'smooth' })
  }, [exchanges.length])

  const send = (question: string) => {
    if (!question.trim()) return
    ask(question)
    setInput('')
  }

  return (
    <div className="mx-auto flex min-h-full w-full max-w-[1100px] flex-col px-4 min-[700px]:px-6">
      <h1 className="flex items-center gap-2 py-6 text-xl">
        <Sparkles size={20} className="text-text-2" />
        {t('agent.title')}
      </h1>

      <div ref={end} className="flex flex-1 flex-col gap-12 pb-8">
        {ready && exchanges.length === 0 && !arriving && (
          <div className="flex flex-col gap-4 py-8">
            <p className="text-2xl font-medium">{t('agent.hint')}</p>
            <p className="text-text-2">{t('agent.empty')}</p>
          </div>
        )}
        {exchanges.map((exchange, i) => (
          <AgentExchangeView
            key={exchange.number}
            exchange={exchange}
            onRetry={send}
            // Room under the last question for it to reach the top before its answer does.
            last={i === exchanges.length - 1}
          />
        ))}
      </div>

      <div className="sticky bottom-0 z-20 -mx-4 bg-bg px-4 pt-2 pb-4 min-[700px]:-mx-6 min-[700px]:px-6">
        {(suggestions?.length ?? 0) > 0 && exchanges.length === 0 && (
          <div className="no-scrollbar -mx-4 mb-3 flex gap-2 overflow-x-auto px-4 min-[700px]:-mx-6 min-[700px]:px-6">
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
            value={input}
            onChange={(e) => setInput(e.target.value)}
            placeholder={t('agent.placeholder')}
            aria-label={t('agent.placeholder')}
            autoFocus={!arriving}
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
