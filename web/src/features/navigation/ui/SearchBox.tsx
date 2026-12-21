import clsx from 'clsx'
import { Hash, Search, Tv, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { searchPath, searchPress, useSearchesByAgent } from '@/features/agent/application/search-mode'
import { openAgent } from '@/features/agent/application/agent-overlay'
import { useSuggestions } from '@/features/catalog/application/queries'
import type { Suggestion } from '@/features/catalog/infrastructure/catalogRepository'
import { useTranslation } from 'react-i18next'

/**
 * Search with type-ahead over the local library.
 *
 * Suggestions deliberately do not come from YouTube. Proposing a term the
 * library has no video for would send every one of them to an empty page; a
 * suggestion that leads nowhere is worse than no suggestion.
 *
 * The listbox is keyboard-first — arrows, Enter, Escape — because that is what
 * a TV remote maps onto, not because a mouse user needs it.
 */
export function SearchBox() {
  const { t } = useTranslation()
  const [query, setQuery] = useState('')
  const [open, setOpen] = useState(false)
  const [highlighted, setHighlighted] = useState(-1)

  const navigate = useNavigate()
  const containerRef = useRef<HTMLDivElement>(null)
  const inputRef = useRef<HTMLInputElement>(null)
  const { data: suggestions } = useSuggestions(query)
  const [byAgent] = useSearchesByAgent()

  const items = open ? (suggestions ?? []) : []

  useEffect(() => {
    setHighlighted(-1)
  }, [query])

  useEffect(() => {
    const onPointerDown = (event: MouseEvent) => {
      if (!containerRef.current?.contains(event.target as Node)) setOpen(false)
    }
    document.addEventListener('mousedown', onPointerDown)
    return () => document.removeEventListener('mousedown', onPointerDown)
  }, [])

  const go = (term: string, suggestion?: Suggestion) => {
    setOpen(false)
    setQuery(term)
    // A topic is a place, not a phrase: jumping straight to it is what the
    // person meant, and it always has videos behind it.
    if (suggestion?.kind === 'TOPIC') {
      navigate(`/topic/${encodeURIComponent(term)}`)
      return
    }
    // A title picked from the list is the library's words, searched as such;
    // a sentence typed is a question for the agent, when this browser asks it.
    if (suggestion) navigate(searchPath(term, false))
    else press(term)
  }

  const press = (typed: string) => {
    const act = searchPress(typed, byAgent)
    setOpen(false)
    if (act.kind === 'agent') {
      // Asked over the page; the box is left empty for the next search.
      setQuery('')
      openAgent(act.question)
    } else if (act.kind === 'results') navigate(act.path)
    else inputRef.current?.focus()
  }

  const onKeyDown = (event: React.KeyboardEvent) => {
    switch (event.key) {
      case 'ArrowDown':
        event.preventDefault()
        setHighlighted((i) => (items.length === 0 ? -1 : (i + 1) % items.length))
        break
      case 'ArrowUp':
        event.preventDefault()
        setHighlighted((i) => (items.length === 0 ? -1 : (i - 1 + items.length) % items.length))
        break
      case 'Escape':
        setOpen(false)
        break
      case 'Enter':
        event.preventDefault()
        if (highlighted >= 0 && items[highlighted]) go(items[highlighted].text, items[highlighted])
        else press(query)
        break
    }
  }

  return (
    <div ref={containerRef} className="mx-auto flex max-w-[720px] flex-1 items-center gap-2 min-w-0">
      <div className="relative flex-1 min-w-0">
        <div className="field flex h-10 items-center rounded-full bg-surface-input pr-1">
          <input
            ref={inputRef}
            value={query}
            onChange={(e) => {
              setQuery(e.target.value)
              setOpen(true)
            }}
            onFocus={() => setOpen(true)}
            onKeyDown={onKeyDown}
            placeholder={t('ui.search')}
            aria-label={t('search.placeholder')}
            aria-expanded={items.length > 0}
            aria-controls="search-suggestions"
            aria-autocomplete="list"
            role="combobox"
            className="h-full min-w-0 flex-1 rounded-full bg-transparent px-4 text-base outline-none placeholder:text-text-2"
          />

          {query && (
            <button
              type="button"
              aria-label={t('search.clear')}
              onClick={() => {
                setQuery('')
                setOpen(false)
              }}
              className="grid h-8 w-8 place-items-center rounded-full text-text-2 transition-colors duration-150 ease-out hover:bg-surface-hover hover:text-text"
            >
              <X size={18} />
            </button>
          )}
        </div>

        {items.length > 0 && (
          <ul
            id="search-suggestions"
            role="listbox"
            className="absolute inset-x-0 top-12 z-40 overflow-hidden rounded-xl bg-surface py-2 shadow-2xl"
          >
            {items.map((suggestion, index) => (
              <li key={`${suggestion.kind}-${suggestion.text}`} role="option" aria-selected={index === highlighted}>
                <button
                  type="button"
                  onMouseEnter={() => setHighlighted(index)}
                  onClick={() => go(suggestion.text, suggestion)}
                  className={clsx(
                    'flex w-full items-center gap-4 px-4 py-1.5 text-left transition-colors duration-150 ease-out',
                    index === highlighted && 'bg-surface-hover',
                  )}
                >
                  <SuggestionIcon kind={suggestion.kind} />
                  <span className="clamp-1 flex-1 text-base">
                    <Highlighted text={suggestion.text} match={query} />
                  </span>
                  {suggestion.kind !== 'TITLE' && (
                    <span className="shrink-0 text-xs text-text-2">
                      {t('more.videoSuggestionCount', { count: suggestion.videoCount })}
                    </span>
                  )}
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>

      {/* Its own disc beside the field, as on the phone, not a segment of it. */}
      <button
        type="button"
        aria-label={t('ui.search')}
        onClick={() => press(query)}
        className="grid h-10 w-10 shrink-0 place-items-center rounded-full bg-surface transition-colors duration-150 ease-out hover:bg-surface-hover"
      >
        <Search size={20} />
      </button>

      {/* No voice search button. It had no handler at all — a control that did
          nothing on either platform, which CLAUDE.md §5 forbids, and one more
          thing pushing the row past the width of a phone. */}
    </div>
  )
}

function SuggestionIcon({ kind }: { kind: Suggestion['kind'] }) {
  const className = 'shrink-0 text-text-2'
  if (kind === 'TOPIC') return <Hash size={18} className={className} />
  if (kind === 'CHANNEL') return <Tv size={18} className={className} />
  return <Search size={18} className={className} />
}

/** Bolds the part that is not yet typed, matching the reference screenshot. */
function Highlighted({ text, match }: { text: string; match: string }) {
  const index = text.toLowerCase().indexOf(match.toLowerCase())
  if (index < 0 || !match) return <>{text}</>

  return (
    <>
      {text.slice(0, index)}
      <span className="font-medium">{text.slice(index, index + match.length)}</span>
      {text.slice(index + match.length)}
    </>
  )
}
