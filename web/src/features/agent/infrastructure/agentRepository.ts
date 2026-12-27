/**
 * The gateway's search agent (`/api/agent/*`).
 *
 * Every wire field may be absent, as for the phone (`AgentDto.kt`): absence is
 * decided here, once, and an event or card this page does not know is left
 * out, since a newer gateway may send more.
 */
import type {
  AgentCard,
  AgentEvent,
  AgentExchange,
  AgentFact,
  AgentIntent,
  AgentSource,
  VideoChapter,
  VideoGuide,
} from '@/features/agent/domain/agent'
import type { ExternalVideo } from '@/features/catalog/infrastructure/catalogRepository'
import { toFilmCard, type FilmCardWire } from '@/features/films/infrastructure/filmsRepository'
import { apiFetch, apiJSON, HttpError } from '@/shared/api/http'
import { mediaURL } from '@/shared/lib/media'

const BASE = '/api/agent'

interface ExternalVideoWire {
  id?: string
  title?: string
  channelId?: string
  channelName?: string
  durationSeconds?: number
  viewCount?: number
  thumbnailUrl?: string
  sourceUrl?: string
  publishedAt?: string
  inLibrary?: boolean
}

interface AgentChannelWire {
  id?: string
  name?: string
  handle?: string
  avatarPath?: string
  subscriberCount?: number
  subscribed?: boolean
  videos?: number
}

export interface AgentCardWire {
  source?: string
  video?: ExternalVideoWire | null
  film?: FilmCardWire | null
  startSeconds?: number
  /** The episode it is in a series' list. */
  number?: number
  channel?: AgentChannelWire | null
}

export interface AgentEventWire {
  type?: string
  text?: string
  delta?: string
  code?: string
  cards?: AgentCardWire[] | null
  fact?: string
  name?: string
  intent?: string
  openId?: string
  playlistTitle?: string
  moreQuery?: string
  fallback?: boolean
  seekSeconds?: number
}

interface KeptTurnWire {
  question?: string
  answer?: string
  intent?: string
  title?: string
  cards?: AgentCardWire[] | null
}

const SOURCES: readonly AgentSource[] = ['films', 'library', 'channel', 'history', 'chart', 'youtube', 'transcript']
const INTENTS: readonly AgentIntent[] = ['find', 'channel', 'film', 'playlist', 'news', 'chat']

const sourceOf = (wire: string | undefined): AgentSource =>
  SOURCES.find((s) => s === wire) ?? 'youtube'

const intentOf = (wire: string | undefined): AgentIntent =>
  INTENTS.find((i) => i === wire) ?? 'find'

function toVideo(w: ExternalVideoWire): ExternalVideo | undefined {
  if (!w.id) return undefined
  return {
    id: w.id,
    title: w.title ?? '',
    channelId: w.channelId,
    channelName: w.channelName ?? '',
    durationSeconds: w.durationSeconds ?? 0,
    viewCount: w.viewCount ?? 0,
    // A library video's is a path under the media root ("thumbnails/…jpg").
    thumbnailUrl: mediaURL(w.thumbnailUrl) ?? '',
    sourceUrl: w.sourceUrl ?? '',
    publishedAt: w.publishedAt || undefined,
    inLibrary: w.inLibrary ?? false,
  }
}

/** A card: a channel, a film or a video, whichever is set; none when nothing is. */
export function toAgentCard(w: AgentCardWire): AgentCard | undefined {
  const channel = w.channel
  if (channel?.id) {
    return {
      kind: 'channel',
      id: `channel:${channel.id}`,
      channel: {
        id: channel.id,
        name: channel.name ?? '',
        handle: channel.handle ?? '',
        avatarPath: channel.avatarPath ?? '',
        subscriberCount: channel.subscriberCount ?? 0,
        subscribed: channel.subscribed ?? false,
      },
      videos: channel.videos ?? 0,
    }
  }
  const film = w.film ? toFilmCard(w.film) : undefined
  const number = w.number || undefined
  if (film) return { kind: 'film', id: film.id, film, number }
  const video = w.video ? toVideo(w.video) : undefined
  if (!video) return undefined
  const source = sourceOf(w.source)
  // A passage opens where it is said, zero included (the gateway leaves a zero out).
  return source === 'transcript'
    ? { kind: 'video', id: video.id, video, source, startSeconds: w.startSeconds ?? 0, number }
    : { kind: 'video', id: video.id, video, source, number }
}

export function toAgentCards(items: AgentCardWire[] | null | undefined): AgentCard[] {
  const seen = new Set<string>()
  return (items ?? []).flatMap((w) => {
    const card = toAgentCard(w)
    if (!card || seen.has(card.id)) return []
    seen.add(card.id)
    return [card]
  })
}

function toFact(code: string | undefined, name: string): AgentFact | undefined {
  switch (code) {
    case 'film_found':
    case 'film_missing':
    case 'channel_missing':
      return { code, name }
    case 'nothing':
      return { code }
    default:
      return undefined
  }
}

/**
 * The events one line stands for; none for one this page does not know. A
 * cards line that says what kind of answer it is carries that too, so a
 * playlist is drawn as one from its first song.
 */
export function toAgentEvents(w: AgentEventWire): AgentEvent[] {
  const playlistTitle = w.playlistTitle ?? ''
  switch (w.type) {
    case 'reply':
      return [{ type: 'reply', text: w.text ?? '', intent: intentOf(w.intent), playlistTitle }]
    case 'answer':
      return w.delta ? [{ type: 'answerPiece', text: w.delta }] : [{ type: 'answer', text: w.text ?? '' }]
    case 'cards':
      return [
        {
          type: 'cards',
          cards: toAgentCards(w.cards),
          intent: w.intent ? intentOf(w.intent) : undefined,
          playlistTitle,
        },
      ]
    case 'fact': {
      const fact = toFact(w.fact, w.name ?? '')
      return fact ? [{ type: 'fact', fact }] : []
    }
    case 'done':
      return [
        {
          type: 'done',
          intent: intentOf(w.intent),
          openId: w.openId ?? '',
          playlistTitle,
          moreQuery: w.moreQuery ?? '',
          fallback: w.fallback ?? false,
          seekSeconds: w.seekSeconds !== undefined && w.seekSeconds >= 0 ? w.seekSeconds : undefined,
        },
      ]
    default:
      return []
  }
}

/** The kept turns as answered exchanges, numbered from 1. */
export function toExchanges(turns: KeptTurnWire[] | null | undefined): AgentExchange[] {
  return (turns ?? []).map((t, i) => ({
    number: i + 1,
    question: t.question ?? '',
    reply: '',
    answer: t.answer ?? '',
    cards: toAgentCards(t.cards),
    facts: [],
    intent: intentOf(t.intent),
    playlistTitle: t.title ?? '',
    moreQuery: '',
    fallback: false,
    status: 'answered',
  }))
}

/**
 * Lines of NDJSON as they arrive, a line cut between two chunks put back
 * together. Exported for its test: a stream is read the same way in a browser
 * and under vitest.
 */
export async function* ndjsonLines(body: ReadableStream<Uint8Array>): AsyncGenerator<string> {
  const reader = body.getReader()
  const decoder = new TextDecoder()
  let held = ''
  try {
    for (;;) {
      const { value, done } = await reader.read()
      held += done ? decoder.decode() : decoder.decode(value, { stream: true })
      const lines = held.split('\n')
      held = done ? '' : (lines.pop() ?? '')
      for (const line of lines) if (line.trim()) yield line
      if (done) return
    }
  } finally {
    reader.releaseLock()
  }
}

const inLanguage = (language: string) => ({ 'Accept-Language': language })

/** The video a question is asked over, and where its playhead was then. */
export interface AgentAbout {
  videoId: string
  positionSeconds: number
}

interface VideoGuideWire {
  status?: string
  chapters?: { startSeconds?: number; title?: string }[] | null
  questions?: string[] | null
}

const GUIDE_STATUSES: readonly VideoGuide['status'][] = ['ready', 'making', 'none']

export function toVideoGuide(w: VideoGuideWire): VideoGuide {
  const chapters: VideoChapter[] = (w.chapters ?? []).flatMap((c) =>
    c.title ? [{ startSeconds: Math.max(0, c.startSeconds ?? 0), title: c.title }] : [],
  )
  return {
    status: GUIDE_STATUSES.find((s) => s === w.status) ?? 'none',
    chapters,
    questions: (w.questions ?? []).filter((q) => q.trim()),
  }
}

export const agentRepository = {
  /**
   * Asks [question], handing each event to [onEvent] as it arrives. Ends when
   * the answer does, or throws (an AbortError when [signal] ended it).
   */
  async ask(
    question: string,
    language: string,
    onEvent: (event: AgentEvent) => void,
    signal?: AbortSignal,
    about?: AgentAbout,
  ): Promise<void> {
    const response = await apiFetch(`${BASE}/search`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', ...inLanguage(language) },
      body: JSON.stringify(
        about
          ? { question, videoId: about.videoId, positionSeconds: Math.max(0, Math.floor(about.positionSeconds)) }
          : { question },
      ),
      signal,
    })
    if (!response.ok || !response.body) {
      const detail = await response.text().catch(() => '')
      throw new HttpError(response.status, detail || response.statusText)
    }
    for await (const line of ndjsonLines(response.body)) {
      let wire: AgentEventWire
      try {
        wire = JSON.parse(line) as AgentEventWire
      } catch {
        continue
      }
      toAgentEvents(wire).forEach(onEvent)
    }
  },

  /**
   * This profile's kept conversation, its films titled in [language]; over a
   * video, the one kept for that video.
   */
  async conversation(language: string, videoId?: string): Promise<AgentExchange[]> {
    const query = videoId ? `?video=${encodeURIComponent(videoId)}` : ''
    const { turns } = await apiJSON<{ turns?: KeptTurnWire[] }>(`${BASE}/conversation${query}`, {
      headers: inLanguage(language),
    })
    return toExchanges(turns)
  },

  /** Questions to offer before anything is asked, for this profile. */
  async suggestions(language: string): Promise<string[]> {
    const { chips } = await apiJSON<{ chips?: string[] }>(`${BASE}/suggestions`, {
      headers: inLanguage(language),
    })
    return chips ?? []
  },

  /** A video's chapters and the questions worth asking about it. */
  async videoGuide(videoId: string, language: string): Promise<VideoGuide> {
    const wire = await apiJSON<VideoGuideWire>(`/api/videos/${encodeURIComponent(videoId)}/chapters`, {
      headers: inLanguage(language),
    })
    return toVideoGuide(wire)
  },
}
