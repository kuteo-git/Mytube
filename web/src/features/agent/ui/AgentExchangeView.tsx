import clsx from 'clsx'
import { AlertCircle, Loader2, RotateCw, Search } from 'lucide-react'
import { useCallback, useEffect, useMemo } from 'react'
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'

import {
  answerParts,
  circled,
  cites,
  type AgentCard,
  type AgentExchange,
  type AgentFact,
  withoutCues,
} from '@/features/agent/domain/agent'
import { useOpenExternal } from '@/features/catalog/application/queries'
import { ExternalVideoCard } from '@/features/catalog/ui/ExternalVideoCard'
import { cardPageId } from '@/features/films/application/browse'
import { FilmPoster, ROW_POSTER } from '@/features/films/ui/parts'
import { hueFromId } from '@/shared/lib/hue'
import { mediaURL } from '@/shared/lib/media'
import { useFormat } from '@/shared/lib/useFormat'
import { PageLink } from '@/shared/ui/PageLink'
import { Avatar } from '@/shared/ui/primitives'
import { ScrollRow } from '@/shared/ui/ScrollRow'
import {
  KEPT_LIST_PREFIX,
  keepList,
  keptListToken,
  type KeptList,
  type QueueItem,
} from '@/features/watch/application/queue'

/**
 * Where a card opens: a passage at its second, a film at its page, a channel
 * at its own. A video is followed by the answer's other videos, in order.
 */
export function useOpenAgentCard() {
  const navigate = useNavigate()
  const open = useOpenExternal()
  return useCallback(
    (card: AgentCard, exchange: Pick<AgentExchange, 'question' | 'cards'>) => {
      switch (card.kind) {
        case 'film':
          navigate(`/films/${cardPageId(card.film)}`)
          return
        case 'channel':
          navigate(`/channel/${card.channel.id}`)
          return
        case 'video':
          open.mutate(card.video.sourceUrl, {
            onSuccess: (videoId) => navigate(`/watch/${videoId}${cardSearch(card, keepAnswerList(exchange))}`),
          })
      }
    },
    [navigate, open],
  )
}

/** The answer's videos as a list to play through, when there is more than one. */
export function answerList({ question, cards }: Pick<AgentExchange, 'question' | 'cards'>): KeptList | undefined {
  const items = cards.flatMap((card): QueueItem[] =>
    card.kind === 'video'
      ? [
          {
            id: card.video.id,
            title: card.video.title,
            channelName: card.video.channelName,
            thumbnailUrl: card.video.thumbnailUrl,
            durationSeconds: card.video.durationSeconds,
            publishedAt: card.video.publishedAt ?? '',
          },
        ]
      : [],
  )
  return items.length > 1 ? { label: question, items } : undefined
}

const keepAnswerList = (exchange: Pick<AgentExchange, 'question' | 'cards'>) => {
  const list = answerList(exchange)
  return list ? keepList(list) : ''
}

/** The watch URL's search for a card: the answer's list, and the second a passage is said at. */
export function cardSearch(card: AgentCard, queue: string): string {
  const params = new URLSearchParams(queue)
  if (card.kind === 'video' && card.startSeconds !== undefined) params.set('t', String(card.startSeconds))
  const search = params.toString()
  return search ? `?${search}` : ''
}

/** One question and its answer: the question, a grey line while it looks, the words, the cards. */
export function AgentExchangeView({
  exchange,
  onRetry,
  last = false,
  room = 'min-h-[65dvh]',
  onMoment,
}: {
  exchange: AgentExchange
  onRetry: (question: string) => void
  last?: boolean
  /** The room under the last question, so it can reach the top before its answer does. */
  room?: string
  /** Over a video: a moment named in the answer goes there. Without it a moment is only its time. */
  onMoment?: (seconds: number) => void
}) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const openCard = useOpenAgentCard()
  const numbered = cites(exchange)
  const parts = answerParts(exchange.answer, exchange.cards.length)
  const asking = exchange.status === 'asking'
  const showsLine = asking && parts.length === 0

  return (
    <section className={clsx('flex min-w-0 scroll-mt-20 flex-col gap-4 [overflow-wrap:anywhere]', last && room)} aria-busy={asking}>
      <p className="ml-auto max-w-[80%] rounded-2xl rounded-br-md bg-surface-hover px-4 py-2.5 text-base whitespace-pre-line">
        {exchange.question}
      </p>

      {showsLine && (
        <p className="flex items-center gap-2 text-sm text-text-2">
          <Loader2 size={16} className="shrink-0 animate-spin" />
          {withoutCues(exchange.reply) || t('agent.looking')}
        </p>
      )}

      {parts.length > 0 && (
        <p className="text-base leading-7 whitespace-pre-line">
          {parts.map((part, i) =>
            part.kind === 'words' ? (
              <span key={i}>{part.text}</span>
            ) : part.kind === 'moment' ? (
              onMoment ? (
                <button
                  key={i}
                  type="button"
                  aria-label={t('agent.goTo', { time: fmt.duration(part.seconds) })}
                  onClick={() => onMoment(part.seconds)}
                  className="mx-0.5 rounded bg-surface px-1.5 py-0.5 text-sm font-medium text-brand tabular-nums transition-colors duration-150 ease-out hover:bg-surface-hover"
                >
                  {fmt.duration(part.seconds)}
                </button>
              ) : (
                <span key={i} className="tabular-nums">
                  {fmt.duration(part.seconds)}
                </span>
              )
            ) : (
              <button
                key={i}
                type="button"
                aria-label={t('agent.openCard', { number: part.number })}
                onClick={() => openCard(exchange.cards[part.number - 1], exchange)}
                className="mx-0.5 rounded px-0.5 text-[1.15em] leading-none font-medium text-brand transition-colors duration-150 ease-out hover:bg-surface-hover"
              >
                {circled(part.number)}
              </button>
            ),
          )}
          {asking && <span className="ml-1 inline-block h-4 w-1.5 animate-pulse bg-text-2 align-middle" />}
        </p>
      )}

      {exchange.facts.map((fact, i) => (
        <p key={i} className="text-sm text-text-2">
          {factText(fact, t)}
        </p>
      ))}
      {exchange.fallback && <p className="text-sm text-text-2">{t('agent.fallback')}</p>}

      <AgentCards exchange={exchange} numbered={numbered} />

      {exchange.status === 'failed' && (
        <div className="flex flex-wrap items-center gap-3 text-sm">
          <span className="flex items-center gap-2 text-brand">
            <AlertCircle size={16} />
            {t('agent.failed')}
          </span>
          <button
            type="button"
            onClick={() => onRetry(exchange.question)}
            className="flex items-center gap-1.5 rounded-full bg-surface px-3 py-1.5 transition-colors duration-150 ease-out hover:bg-surface-hover"
          >
            <RotateCw size={14} />
            {t('agent.retry')}
          </button>
        </div>
      )}

      {/* Over a video (moments go somewhere) the question is about it, never words for YouTube's search. */}
      {exchange.moreQuery && exchange.status === 'answered' && !onMoment && (
        <PageLink
          to={`/results?q=${encodeURIComponent(exchange.moreQuery)}`}
          className="flex w-fit items-center gap-2 rounded-full bg-surface px-3 py-1.5 text-sm transition-colors duration-150 ease-out hover:bg-surface-hover"
        >
          <Search size={14} />
          {t('agent.byKeyword', { query: exchange.moreQuery })}
        </PageLink>
      )}
    </section>
  )
}

function factText(fact: AgentFact, t: TFunction): string {
  switch (fact.code) {
    case 'film_found':
      return t('agent.filmFound', { name: fact.name })
    case 'film_missing':
      return t('agent.filmMissing', { name: fact.name })
    case 'channel_missing':
      return t('agent.channelMissing', { name: fact.name })
    case 'nothing':
      return t('agent.nothing')
  }
}

/**
 * The answer's cards by kind, each wearing its number when the answer cites
 * them: films as posters, channels as rows, videos as the search page's cards.
 */
function AgentCards({ exchange, numbered }: { exchange: AgentExchange; numbered: boolean }) {
  const { question, cards } = exchange
  // Kept as the cards are shown, so a card opened from here carries the list.
  // Keyed on the cards, not the exchange: every streamed word is a new
  // exchange with the same cards, and each would write the list again.
  const list = useMemo(() => answerList({ question, cards }), [question, cards])
  const queue = list ? `?list=${KEPT_LIST_PREFIX}${keptListToken(list)}` : ''
  useEffect(() => {
    if (list) keepList(list)
  }, [list])
  const indexed = cards.map((card, i) => ({ card, number: i + 1 }))
  const films = indexed.filter((c) => c.card.kind === 'film')
  const channels = indexed.filter((c) => c.card.kind === 'channel')
  const videos = indexed.filter((c) => c.card.kind === 'video')
  return (
    <>
      {films.length > 0 && (
        <ScrollRow className="no-scrollbar -mx-3 -mt-3 flex gap-3 overflow-x-auto overscroll-x-contain px-3 pt-3 pb-2">
          {films.map(({ card, number }) =>
            card.kind === 'film' ? (
              <Numbered key={card.id} number={numbered ? number : 0} className={ROW_POSTER}>
                <FilmPoster card={card.film} />
              </Numbered>
            ) : null,
          )}
        </ScrollRow>
      )}
      {channels.map(({ card, number }) =>
        card.kind === 'channel' ? <ChannelRow key={card.id} card={card} number={numbered ? number : 0} /> : null,
      )}
      {videos.length > 0 && (
        <div className="grid grid-cols-1 gap-x-4 gap-y-8 min-[700px]:grid-cols-2 min-[1200px]:grid-cols-3">
          {videos.map(({ card, number }) =>
            card.kind === 'video' ? (
              <Numbered key={card.id} number={numbered ? number : 0}>
                <ExternalVideoCard video={card.video} queueSearch={cardSearch(card, queue)} />
                {card.startSeconds !== undefined && <SaysAt seconds={card.startSeconds} />}
              </Numbered>
            ) : null,
          )}
        </div>
      )}
    </>
  )
}

function SaysAt({ seconds }: { seconds: number }) {
  const { t } = useTranslation()
  const fmt = useFormat()
  return <p className="mt-1 text-xs text-text-2">{t('agent.saysAt', { time: fmt.duration(seconds) })}</p>
}

/** A card with its number over its top left corner; [number] 0 wears none. */
function Numbered({
  number,
  className,
  children,
}: {
  number: number
  className?: string
  children: React.ReactNode
}) {
  return (
    <div className={clsx('relative', className)}>
      {children}
      {number > 0 && (
        <span
          aria-hidden
          className="pointer-events-none absolute top-1.5 left-1.5 z-10 grid h-6 min-w-6 place-items-center rounded-full bg-black/75 px-1 text-sm font-medium text-white"
        >
          {number}
        </span>
      )}
    </div>
  )
}

function ChannelRow({ card, number }: { card: Extract<AgentCard, { kind: 'channel' }>; number: number }) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const { channel } = card
  const lines = [
    channel.handle,
    channel.subscriberCount > 0 ? fmt.subscribers(channel.subscriberCount) : '',
    card.videos > 0 ? t('agent.channelVideos', { count: card.videos }) : '',
  ].filter(Boolean)
  return (
    <PageLink
      to={`/channel/${channel.id}`}
      className="flex items-center gap-4 rounded-xl p-2 transition-colors duration-150 ease-out hover:bg-surface-hover"
    >
      {number > 0 && <span className="w-5 shrink-0 text-center text-sm font-medium text-text-2">{number}</span>}
      <Avatar hue={hueFromId(channel.id)} name={channel.name} size={48} src={mediaURL(channel.avatarPath)} />
      <span className="min-w-0">
        <span className="clamp-1 block text-base font-medium">{channel.name}</span>
        {lines.length > 0 && <span className="clamp-1 block text-xs text-text-2">{lines.join(' • ')}</span>}
      </span>
    </PageLink>
  )
}
