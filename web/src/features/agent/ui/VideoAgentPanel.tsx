import clsx from 'clsx'
import { ArrowUp, Sparkles, X } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { useAgentConversation, useVideoGuide, type AgentVideo } from '@/features/agent/application/use-agent'
import { videoChips, type VideoChapter } from '@/features/agent/domain/agent'
import { AgentExchangeView, useOpenAgentCard } from '@/features/agent/ui/AgentExchangeView'
import { useFormat } from '@/shared/lib/useFormat'
import { ScrollRow } from '@/shared/ui/ScrollRow'

// The conversation's own scroll: under the picture, never over it. The last
// question is given the whole height under it, so it rests at the top while
// its answer is written in below. Beside the picture the panel fills the
// column, and the conversation whatever the chips and the field leave.
const CONVERSATION_HEIGHT = 'max-h-[min(60vh,560px)]'
const LAST_ROOM = 'min-h-[min(60vh,560px)]'
const FILLING_ROOM = 'min-h-full'

/**
 * The agent asked about the video being watched, under the picture as on the
 * phone: shut, one line that opens it; open, the video's own conversation
 * (kept by the gateway per profile and video), chips to ask with, and a field.
 * Times in an answer go there and play.
 */
export function VideoAgentPanel({ video }: { video: AgentVideo }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  if (!open) {
    return (
      <button
        type="button"
        onClick={() => setOpen(true)}
        className="flex h-11 w-full items-center gap-2 rounded-full bg-surface px-4 text-left text-text-2 transition-colors duration-150 ease-out hover:bg-surface-hover"
      >
        <Sparkles size={18} className="shrink-0" />
        <span className="clamp-1">{t('agent.askVideoPlaceholder')}</span>
      </button>
    )
  }
  return <VideoAgentConversation video={video} onClose={() => setOpen(false)} fill={false} focusField />
}

/**
 * The video's conversation, open: under the picture ([fill] false, its list
 * as tall as the screen allows), or filling the column beside it.
 */
export function VideoAgentConversation({
  video,
  onClose,
  fill,
  focusField,
}: {
  video: AgentVideo
  onClose: () => void
  fill: boolean
  /**
   * Only when somebody has just opened it. Kept open beside the picture, it is
   * built again for every video autoplay moves on to, and taking the field then
   * took the player's keys away.
   */
  focusField: boolean
}) {
  const { t } = useTranslation()
  const openCard = useOpenAgentCard()
  const { exchanges, ready, ask } = useAgentConversation(openCard, video)
  const { data: guide } = useVideoGuide(video.videoId)
  const [input, setInput] = useState('')
  const list = useRef<HTMLDivElement>(null)
  const field = useRef<HTMLInputElement>(null)

  const chips = useMemo(
    () =>
      videoChips(
        [t('agent.chipSummary'), t('agent.chipGripping')],
        guide?.questions ?? [],
        [t('agent.chipJustSaid'), t('agent.chipChapters'), t('agent.chipComments'), t('agent.chipWholeStory')],
      ),
    [t, guide?.questions],
  )

  useEffect(() => {
    if (focusField) field.current?.focus()
  }, [focusField])

  // A new question is brought to the top of the panel, and its answer read
  // from there; the page itself never moves.
  useEffect(() => {
    const box = list.current
    const newest = box?.lastElementChild as HTMLElement | null | undefined
    // The box is positioned, so a row's offsetTop is already from its top.
    if (box && newest) box.scrollTo({ top: newest.offsetTop, behavior: 'smooth' })
  }, [exchanges.length])

  const send = (question: string) => {
    if (!question.trim()) return
    ask(question)
    setInput('')
  }

  return (
    <section
      aria-label={t('agent.askVideo')}
      className={clsx('flex flex-col gap-3 rounded-xl bg-surface/60 p-3', fill && 'h-full min-h-0')}
    >
      <div className="flex items-center gap-2 px-1">
        <Sparkles size={18} className="shrink-0 text-text-2" />
        <h2 className="flex-1 text-base font-medium">{t('agent.askVideo')}</h2>
        <button
          type="button"
          aria-label={t('agent.close')}
          onClick={onClose}
          className="grid h-9 w-9 place-items-center rounded-full transition-colors duration-150 ease-out hover:bg-surface-hover"
        >
          <X size={18} />
        </button>
      </div>

      {ready && exchanges.length === 0 ? (
        <p className={clsx('px-1 text-sm text-text-2', fill && 'flex-1')}>{t('agent.askVideoHint')}</p>
      ) : (
        <div
          ref={list}
          className={clsx(
            'relative flex flex-col gap-8 overflow-y-auto overscroll-contain px-1',
            fill ? 'min-h-0 flex-1' : CONVERSATION_HEIGHT,
          )}
        >
          {exchanges.map((exchange, i) => (
            <AgentExchangeView
              key={exchange.number}
              exchange={exchange}
              onRetry={send}
              last={i === exchanges.length - 1 && exchanges.length > 1}
              room={fill ? FILLING_ROOM : LAST_ROOM}
              onMoment={video.onSeek}
            />
          ))}
        </div>
      )}

      <ScrollRow className="no-scrollbar -mx-3 flex gap-2 overflow-x-auto px-3 py-1">
        {chips.map((chip) => (
          <button
            key={chip}
            type="button"
            onClick={() => send(chip)}
            className="shrink-0 rounded-full bg-surface px-3 py-1.5 text-sm transition-colors duration-150 ease-out hover:bg-surface-hover"
          >
            {chip}
          </button>
        ))}
      </ScrollRow>

      <form
        onSubmit={(e) => {
          e.preventDefault()
          send(input)
        }}
        className="flex h-11 items-center rounded-full field bg-surface-input pr-1"
      >
        <input
          ref={field}
          value={input}
          onChange={(e) => setInput(e.target.value)}
          placeholder={t('agent.askVideoPlaceholder')}
          aria-label={t('agent.askVideoPlaceholder')}
          className="h-full min-w-0 flex-1 rounded-l-full bg-transparent px-4 text-base outline-none placeholder:text-text-2"
        />
        {input && (
          <button
            type="button"
            aria-label={t('agent.clear')}
            onClick={() => {
              setInput('')
              field.current?.focus()
            }}
            className="grid h-9 w-9 place-items-center rounded-full text-text-2 transition-colors duration-150 ease-out hover:bg-surface-hover"
          >
            <X size={16} />
          </button>
        )}
        <button
          type="submit"
          aria-label={t('agent.send')}
          disabled={!input.trim()}
          className="grid h-9 w-9 place-items-center rounded-full bg-text text-bg transition-opacity duration-150 ease-out disabled:opacity-30"
        >
          <ArrowUp size={18} />
        </button>
      </form>
    </section>
  )
}

/** A video's chapters, each a button that goes there and plays; nothing while it has none. */
export function VideoChapters({ videoId, onSeek }: { videoId: string; onSeek: (seconds: number) => void }) {
  const { t } = useTranslation()
  const { data: guide } = useVideoGuide(videoId)
  const chapters = guide?.chapters ?? []
  if (chapters.length === 0) return null
  return (
    <section aria-label={t('agent.chapters')} className="flex flex-col gap-2">
      <h2 className="text-base font-medium">{t('agent.chapters')}</h2>
      {/* To the page's edges, as the page's own padding is wide. */}
      <ScrollRow className="no-scrollbar -mx-4 flex gap-2 overflow-x-auto px-4 py-1 min-[700px]:-mx-6 min-[700px]:px-6">
        {chapters.map((chapter) => (
          <ChapterButton key={`${chapter.startSeconds}-${chapter.title}`} chapter={chapter} onSeek={onSeek} />
        ))}
      </ScrollRow>
    </section>
  )
}

function ChapterButton({ chapter, onSeek }: { chapter: VideoChapter; onSeek: (seconds: number) => void }) {
  const fmt = useFormat()
  return (
    <button
      type="button"
      onClick={() => onSeek(chapter.startSeconds)}
      className="flex w-56 shrink-0 flex-col items-start gap-0.5 rounded-xl bg-surface px-3 py-2 text-left transition-colors duration-150 ease-out hover:bg-surface-hover"
    >
      <span className="text-xs font-medium text-brand tabular-nums">{fmt.duration(chapter.startSeconds)}</span>
      <span className="clamp-2 text-sm">{chapter.title}</span>
    </button>
  )
}
