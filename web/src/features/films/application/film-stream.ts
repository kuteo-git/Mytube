import type { StreamSources } from '@/features/catalog/infrastructure/catalogRepository'

/** The qualities a film is offered in: the file's own picture, or Plex's conversion. */
export type FilmQuality = 'original' | 1080 | 720

export const FILM_QUALITIES: readonly FilmQuality[] = ['original', 1080, 720]

export interface FilmAudioTrack {
  id: number
  label: string
  language: string
}

/** What the gateway offers for a film's stream, read once from its answer. */
export interface FilmStream {
  /** The start of the stream Plex makes; the choice is added as a query. */
  transcode: string
  audio: FilmAudioTrack[]
  /** The track the film opens with when nothing was chosen: Vietnamese when it has one. */
  defaultAudioId: number
}

/** The language of the track that plays, which decides whether the film opens narrated: '' when unknown. */
export function playingLanguage(stream: FilmStream, choice: FilmChoice): string {
  const id = chosenAudio(stream, choice)
  return stream.audio.find((a) => a.id === id)?.language ?? ''
}

/**
 * The device's choice for one film (the app's `FilmChoice`): read before the
 * first load and written whole on every change, so the server's default never
 * wins over it. 0 is the film's own default track.
 */
export interface FilmChoice {
  quality: FilmQuality
  audioId: number
}

export const DEFAULT_FILM_CHOICE: FilmChoice = { quality: 'original', audioId: 0 }

/** Null for anything that is not a film, or a film whose answer has no stream. */
export function filmStreamOf(sources: StreamSources | undefined): FilmStream | null {
  const film = sources?.film
  if (!film?.transcode) return null
  const audio = (film.audio ?? [])
    .filter((a) => typeof a.id === 'number' && a.id > 0)
    .map((a) => ({ id: a.id as number, label: a.label || a.language || String(a.id), language: a.language ?? '' }))
  return { transcode: film.transcode, audio, defaultAudioId: film.audioId ?? 0 }
}

/** The track that plays: the one chosen, while the file still has it, else the film's default. */
export function chosenAudio(stream: FilmStream, choice: FilmChoice): number {
  return stream.audio.some((a) => a.id === choice.audioId) ? choice.audioId : stream.defaultAudioId
}

/**
 * The address of the stream for this choice. `hevc` is whether this browser
 * decodes HEVC: Plex copies a 4K HEVC film for one that does and converts it to
 * 1080p H.264 for one that does not.
 */
export function filmStreamURL(stream: FilmStream, choice: FilmChoice, hevc: boolean): string {
  const q = new URLSearchParams({ quality: String(choice.quality) })
  const audio = chosenAudio(stream, choice)
  if (audio > 0) q.set('audio', String(audio))
  if (hevc) q.set('hevc', '1')
  return `${stream.transcode}?${q.toString()}`
}

/** Whether a URL is a film's stream: played through hls.js on every browser (Safari refuses HEVC in TS). */
export function isFilmStreamURL(url: string | undefined): boolean {
  return Boolean(url) && /\/api\/films\/[^/]+\/hls\/start\.m3u8/.test(url!)
}

/** Asked of the engine once: the codec string Plex labels a copied 4K HEVC film with (Unit 0). */
export function browserDecodesHEVC(): boolean {
  // An iPhone has only Apple's ManagedMediaSource, which hls.js plays through.
  const source = (globalThis as { MediaSource?: unknown; ManagedMediaSource?: unknown }).MediaSource ??
    (globalThis as { ManagedMediaSource?: unknown }).ManagedMediaSource
  const probe = (source as { isTypeSupported?: (type: string) => boolean } | undefined)?.isTypeSupported
  return typeof probe === 'function' && probe.call(source, 'video/mp4; codecs="hvc1.2.4.H150.B0"')
}

const CHOICES_KEY = 'yt-film-choice-v1'

function readChoices(): Record<string, FilmChoice> {
  try {
    const raw = window.localStorage.getItem(CHOICES_KEY)
    const parsed: unknown = raw ? JSON.parse(raw) : {}
    return parsed && typeof parsed === 'object' ? (parsed as Record<string, FilmChoice>) : {}
  } catch {
    return {}
  }
}

export function loadFilmChoice(filmId: string): FilmChoice {
  const saved = readChoices()[filmId]
  if (!saved) return DEFAULT_FILM_CHOICE
  const quality = FILM_QUALITIES.includes(saved.quality) ? saved.quality : DEFAULT_FILM_CHOICE.quality
  const audioId = Number.isInteger(saved.audioId) && saved.audioId >= 0 ? saved.audioId : 0
  return { quality, audioId }
}

export function saveFilmChoice(filmId: string, choice: FilmChoice) {
  try {
    window.localStorage.setItem(CHOICES_KEY, JSON.stringify({ ...readChoices(), [filmId]: choice }))
  } catch {
    // Private mode: the choice holds for this visit only.
  }
}
