/**
 * The search agent: a question asked in somebody's own words, answered by the
 * gateway as a stream of events (`POST /api/agent/search`, one JSON per line).
 *
 * The same rules as the phone's (mytube-app `domain/model/Agent.kt`): a quick
 * line, the chosen cards, the answer as it is written citing the cards ⟦n⟧,
 * and an end that says what kind of question it was. The gateway keeps the
 * conversation, per profile.
 */
import type { Channel } from '@/features/catalog/domain/video'
import type { ExternalVideo } from '@/features/catalog/infrastructure/catalogRepository'
import type { FilmCard } from '@/features/films/domain/film'

export type AgentSource = 'films' | 'library' | 'channel' | 'history' | 'chart' | 'youtube' | 'transcript'

export type AgentIntent = 'find' | 'channel' | 'film' | 'playlist' | 'news' | 'chat'

export type AgentCard =
  | {
      kind: 'video'
      id: string
      video: ExternalVideo
      source: AgentSource
      /** A passage found in the captions opens at the second it is said. */
      startSeconds?: number
      /** Its episode in a whole series' list, worn in place of its position. */
      number?: number
    }
  | { kind: 'film'; id: string; film: FilmCard; number?: number }
  | {
      kind: 'channel'
      id: string
      channel: Pick<Channel, 'id' | 'name' | 'handle' | 'avatarPath' | 'subscriberCount' | 'subscribed'>
      /** How many of the library's videos are this channel's. */
      videos: number
    }

/** What the cards cannot say on their own, worded on this side. */
export type AgentFact =
  | { code: 'film_found'; name: string }
  | { code: 'film_missing'; name: string }
  | { code: 'channel_missing'; name: string }
  | { code: 'nothing' }

export type AgentEvent =
  | { type: 'reply'; text: string; intent: AgentIntent; playlistTitle: string }
  | { type: 'cards'; cards: AgentCard[]; intent?: AgentIntent; playlistTitle: string }
  | { type: 'answer'; text: string }
  | { type: 'answerPiece'; text: string }
  | { type: 'fact'; fact: AgentFact }
  | {
      type: 'done'
      intent: AgentIntent
      /** The card to open without being chosen; empty when nothing is that sure. */
      openId: string
      playlistTitle: string
      /** What the plain search page is asked for. */
      moreQuery: string
      /** The model did not answer in time, so the question was searched as typed. */
      fallback: boolean
      /** Over a video: the second it said to go to. */
      seekSeconds?: number
    }

export type ExchangeStatus = 'asking' | 'answered' | 'failed'

/** One question and everything that answered it. */
export interface AgentExchange {
  /** Counts up from 1 for the conversation: the key its row is drawn under. */
  number: number
  question: string
  reply: string
  answer: string
  cards: AgentCard[]
  facts: AgentFact[]
  intent: AgentIntent
  playlistTitle: string
  moreQuery: string
  fallback: boolean
  status: ExchangeStatus
}

export function newExchange(number: number, question: string): AgentExchange {
  return {
    number,
    question,
    reply: '',
    answer: '',
    cards: [],
    facts: [],
    intent: 'find',
    playlistTitle: '',
    moreQuery: '',
    fallback: false,
    status: 'asking',
  }
}

const sameFact = (a: AgentFact, b: AgentFact) =>
  a.code === b.code && ('name' in a ? a.name : '') === ('name' in b ? b.name : '')

/** An exchange with one more event of its answer folded in. */
export function exchangeAfter(exchange: AgentExchange, event: AgentEvent): AgentExchange {
  switch (event.type) {
    case 'reply':
      return { ...exchange, reply: event.text, intent: event.intent, playlistTitle: event.playlistTitle }
    case 'cards':
      return event.intent
        ? { ...exchange, cards: event.cards, intent: event.intent, playlistTitle: event.playlistTitle }
        : { ...exchange, cards: event.cards }
    case 'answer':
      return { ...exchange, answer: event.text }
    case 'answerPiece':
      return { ...exchange, answer: exchange.answer + event.text }
    case 'fact':
      return exchange.facts.some((f) => sameFact(f, event.fact))
        ? exchange
        : { ...exchange, facts: [...exchange.facts, event.fact] }
    case 'done':
      return {
        ...exchange,
        intent: event.intent,
        // The cards already named it; an end that does not keeps that name.
        playlistTitle: event.playlistTitle || exchange.playlistTitle,
        moreQuery: event.moreQuery,
        fallback: event.fallback,
        status: 'answered',
      }
  }
}

/**
 * The number each card wears, 0 for none: its episode in a series' list, else
 * its position when the answer points at cards by it.
 */
export function cardNumbers(exchange: Pick<AgentExchange, 'answer' | 'cards'>): number[] {
  const cited = cites(exchange)
  return exchange.cards.map((card, i) => (card.kind !== 'channel' && card.number) || (cited ? i + 1 : 0))
}

/** The card the agent said to open, when it is among the cards. */
export function autoOpened(cards: AgentCard[], openId: string): AgentCard | undefined {
  return openId ? cards.find((c) => c.id === openId) : undefined
}

/**
 * A piece of an answer: words, a pointer at the [number]th card (from 1), or
 * a moment of the video asked over, a button that goes there.
 */
export type AnswerPart =
  | { kind: 'words'; text: string }
  | { kind: 'cite'; number: number }
  | { kind: 'moment'; seconds: number }

// ⟦n⟧ cites a card, ⟦@754⟧ names a moment; a cue is one of the sounds the
// voice can make in square brackets, heard on the TV and never shown, with the
// spaces after it. Any other bracket is the answer's own words ("[Official MV]").
const MARK = /⟦(@?)(\d+)⟧|\[\s*([\p{L}\p{M} ]{1,20}?)\s*\]\s*/gu
/** What the TV's voice can do when it reads "[cười]": the gateway writes no other. */
const SOUND_CUES = ['cười', 'thở dài', 'hắng giọng']
// A model varies the cue ("[cười nhẹ]", "[Hắng giọng một cái]"), and every
// variant is the same sound: a bracket that begins with a cue is it.
const isCue = (inside: string) => {
  const said = inside.normalize('NFC').trim().toLowerCase().replace(/\s+/g, ' ')
  return SOUND_CUES.some((cue) => said === cue || said.startsWith(`${cue} `))
}
// A cue taken out before a sentence's punctuation takes the space before it too.
const PUNCTUATION = /^[.,!?…;:]/
const CUE_ARRIVING = /\[[\p{L}\p{M} ]{0,20}$/u

/**
 * A line as it is shown: its sound cues are for the voice that reads it on
 * the TV, never read on screen (the quick line before an answer, "[cười]
 * Mình tìm…").
 */
export function withoutCues(text: string): string {
  return answerParts(text, 0)
    .map((part) => (part.kind === 'words' ? part.text : ''))
    .join('')
    .trim()
}

/**
 * An answer cut into words and pointers at cards, its sound cues left out. A
 * pointer at a card the answer does not have is left out; a marker still
 * arriving (half of it at the end) is held back rather than shown as a stray
 * bracket.
 */
export function answerParts(text: string, cards: number): AnswerPart[] {
  const open = text.lastIndexOf('⟦')
  const cited = open > text.lastIndexOf('⟧') ? text.slice(0, open) : text
  const arriving = CUE_ARRIVING.exec(cited)
  const whole = arriving ? cited.slice(0, arriving.index) : cited
  const parts: AnswerPart[] = []
  let at = 0
  for (const match of whole.matchAll(MARK)) {
    const start = match.index ?? 0
    if (match[3] !== undefined && !isCue(match[3])) continue
    const end = start + match[0].length
    if (start > at) {
      const words = whole.slice(at, start)
      const beforePunctuation = match[3] !== undefined && PUNCTUATION.test(whole.slice(end))
      parts.push({ kind: 'words', text: beforePunctuation ? words.trimEnd() : words })
    }
    const number = Number(match[2])
    if (match[2] && match[1] === '@') parts.push({ kind: 'moment', seconds: number })
    else if (match[2] && number >= 1 && number <= cards) parts.push({ kind: 'cite', number })
    at = end
  }
  if (at < whole.length) parts.push({ kind: 'words', text: whole.slice(at) })
  return parts
}

/** Whether the answer points at its cards by number, so the cards wear theirs. */
export const cites = (exchange: Pick<AgentExchange, 'answer'>) => exchange.answer.includes('⟦')

/** The circled number a card wears: ① to ⑳, then the plain number. */
export function circled(number: number): string {
  return number >= 1 && number <= 20 ? String.fromCodePoint(0x2460 + number - 1) : String(number)
}

/** A chapter of a video: where it starts and what it is called. */
export interface VideoChapter {
  startSeconds: number
  title: string
}

/** The chapter playing at a second: the last one begun by then, -1 for none. */
export function chapterAt(chapters: readonly VideoChapter[], seconds: number): number {
  let at = -1
  chapters.forEach((chapter, index) => {
    if (chapter.startSeconds <= seconds) at = index
  })
  return at
}

/**
 * What the gateway knows of a video to guide questions over it: its chapters
 * and the questions worth asking. `making` while the model is still writing
 * them, `none` when it never will (too short, no captions).
 */
export interface VideoGuide {
  status: 'ready' | 'making' | 'none'
  chapters: VideoChapter[]
  questions: string[]
}

/** The chips over a video: the ones always offered first, its own questions, then the rest, each once. */
export function videoChips(first: string[], questions: string[], last: string[]): string[] {
  return [...new Set([...first, ...questions, ...last].filter((chip) => chip.trim()))]
}
