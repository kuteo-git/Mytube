import { ArrowUp, X } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useLocation } from 'react-router-dom'

import { closeAgent, useAgentOverlay } from '@/features/agent/application/agent-overlay'
import { usePlayer } from '@/features/watch/application/player-context'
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
  const { isMobile } = usePlayer()
  const { data: suggestions } = useAgentSuggestions()
  const [input, setInput] = useState('')
  const list = useRef<HTMLDivElement>(null)
  const field = useRef<HTMLInputElement>(null)
  const foot = useRef<HTMLDivElement>(null)
  const [footHeight, setFootHeight] = useState(0)
  useEffect(() => {
    const el = foot.current
    if (!el) return
    const measure = () => setFootHeight(el.offsetHeight)
    measure()
    const watching = new ResizeObserver(measure)
    watching.observe(el)
    return () => watching.disconnect()
  }, [])

  // Whether a question was asked since the overlay opened. Its answer then
  // needs room to grow under it, the question resting at the top; a
  // conversation only opened to be read sits on its end, over the field.
  const [askedHere, setAskedHere] = useState(false)
  const [wasOpen, setWasOpen] = useState(open)
  if (open !== wasOpen) {
    setWasOpen(open)
    if (open) setAskedHere(false)
  }
  const askHere = useCallback(
    (text: string) => {
      setAskedHere(true)
      ask(text)
    },
    [ask],
  )

  // Asked once per opening that brought a question.
  const asked = useRef(0)
  useEffect(() => {
    if (!ready || !question || asked.current === n) return
    asked.current = n
    askHere(question)
  }, [ready, question, n, askHere])

  useEffect(() => {
    if (open && !question) field.current?.focus()
  }, [open, question, n])

  // A question just asked rests at the top, its answer written in under it,
  // reached at once: a glide down the whole conversation is not reading.
  // Opened to read, the conversation is at its end, and stays there while
  // its pictures arrive and lengthen it, until it is scrolled by hand.
  const newest = exchanges.length
  useEffect(() => {
    const box = list.current
    if (!box || !open) return
    if (askedHere) {
      const last = box.lastElementChild as HTMLElement | null
      // Under the list's own top room, not against the box's edge.
      if (last) box.scrollTo({ top: last.offsetTop - parseFloat(getComputedStyle(box).paddingTop) })
      return
    }
    const toEnd = () => {
      box.scrollTop = box.scrollHeight
    }
    toEnd()
    const growing = new ResizeObserver(toEnd)
    for (const child of box.children) growing.observe(child)
    const stop = () => growing.disconnect()
    box.addEventListener('wheel', stop, { once: true })
    box.addEventListener('touchstart', stop, { once: true })
    return () => {
      growing.disconnect()
      box.removeEventListener('wheel', stop)
      box.removeEventListener('touchstart', stop)
    }
  }, [newest, open, askedHere])

  const send = (text: string) => {
    if (!text.trim()) return
    askHere(text)
    setInput('')
  }

  return (
    // The sides' room is inside the list, so a row that bleeds into it (the
    // films' posters) never makes the list scroll sideways. No title: the
    // conversation runs to the box's top edge, its room inside the list. The
    // list runs to the bottom edge too, under the field, which floats over it
    // on a ground fading in as a film's banner does; the list's foot is as
    // tall as the field's, so its end still rests over the field. No child
    // shrinks: the room under a question just asked is a min-height, and a
    // flex child shrinks to its min-height, its answer overflowing past the
    // foot's padding and under the field.
    <div className="relative flex h-full min-h-0 flex-col">
      {/* On a phone the box covers the page, leaving no blur around it to
          press: the way out is a film's page's own, in the same corner. */}
      {isMobile && (
        <button
          type="button"
          aria-label={t('common.close')}
          onClick={closeAgent}
          className="absolute top-3 right-3 z-20 grid h-10 w-10 place-items-center rounded-full bg-black/70 text-white
                     transition-colors duration-150 ease-out hover:bg-black focus-visible:outline-2 focus-visible:outline-white"
        >
          <X size={22} />
        </button>
      )}
      <div
        ref={list}
        // At rest the end clears the field by 32px, as it did under it.
        style={{ paddingBottom: footHeight - 8 }}
        className="no-scrollbar relative flex min-h-0 flex-1 flex-col gap-10 overflow-x-hidden *:shrink-0 overflow-y-auto overscroll-contain px-4 pt-4"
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
            // Room under a question just asked, for it to rest at the top before its answer does.
            last={askedHere && i === exchanges.length - 1}
            room="min-h-full"
          />
        ))}
      </div>

      <div
        ref={foot}
        className="pointer-events-none absolute inset-x-0 bottom-0 z-10 bg-gradient-to-t from-surface from-40% via-surface/70 to-transparent px-4 pt-10 pb-4 *:pointer-events-auto"
      >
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
          className="flex h-12 items-center rounded-full field bg-surface-input pr-1.5"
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
