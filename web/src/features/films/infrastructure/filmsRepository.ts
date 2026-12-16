import { apiJSON, HttpError } from '@/shared/api/http'
import {
  isFilmId,
  type FilmCard,
  type FilmEpisode,
  type FilmId,
  type FilmPage,
  type FilmPageKind,
  type FilmPlay,
  type FilmRating,
  type FilmShelf,
  type FilmShelfKind,
  type PlexRefusal,
  type PlexServer,
  type RatingSource,
} from '@/features/films/domain/film'

const BASE = `${import.meta.env.VITE_API_BASE ?? '/api'}/films`

// --- wire: every field may be missing --------------------------------------

export interface FilmCardWire {
  id?: string
  kind?: string
  title?: string
  year?: number
  posterPath?: string
  progress?: number
  addedAt?: string
  thumbnailPath?: string
  durationSeconds?: number
  genres?: string[] | null
  seasonCount?: number
  episodeCount?: number
  unwatchedCount?: number
  showId?: string
  season?: number
  episode?: number
  episodeTitle?: string
}

export interface FilmShelfWire {
  key?: string
  kind?: string
  title?: string
  items?: FilmCardWire[] | null
  total?: number
}

interface FilmEpisodeWire {
  id?: string
  season?: number
  number?: number
  title?: string
  summary?: string
  stillPath?: string
  durationSeconds?: number
  progress?: number
  watched?: boolean
}

export interface FilmPageWire {
  id?: string
  kind?: string
  title?: string
  originalTitle?: string
  tagline?: string
  summary?: string
  year?: number
  durationSeconds?: number
  contentRating?: string
  genres?: string[] | null
  directors?: string[] | null
  cast?: { name?: string; role?: string; photoUrl?: string }[] | null
  ratings?: { source?: string; value?: number }[] | null
  posterPath?: string
  backdropPath?: string
  watched?: boolean
  play?: {
    videoId?: string
    season?: number
    episode?: number
    positionSeconds?: number
    durationSeconds?: number
    resume?: boolean
  }
  seasons?:
    | { id?: string; number?: number; title?: string; posterPath?: string; episodes?: FilmEpisodeWire[] | null }[]
    | null
  media?: { video?: string; audio?: string[] | null; subtitles?: string[] | null }
  showId?: string
  showTitle?: string
}

export interface PlexServerWire {
  url?: string
  hasToken?: boolean
  connected?: boolean
}

// --- mapping ---------------------------------------------------------------

const SHELF_KINDS: readonly FilmShelfKind[] = ['continue', 'movies', 'shows', 'genre']
const RATING_SOURCES: readonly RatingSource[] = ['imdb', 'rt-critics', 'rt-audience', 'tmdb']

function filmId(raw: string | undefined): FilmId | undefined {
  return raw && isFilmId(raw) ? raw : undefined
}

function distinctById<T extends { id: string }>(items: T[]): T[] {
  const seen = new Set<string>()
  return items.filter((it) => !seen.has(it.id) && (seen.add(it.id), true))
}

/** A card of a kind this page does not know, or with no id, is left out rather than drawn wrong. */
export function toFilmCard(w: FilmCardWire): FilmCard | undefined {
  const id = filmId(w.id)
  if (!id) return undefined
  const common = {
    id,
    title: w.title ?? '',
    year: w.year ?? 0,
    posterPath: w.posterPath ?? '',
    addedAt: w.addedAt ?? '',
  }
  switch (w.kind) {
    case 'movie':
      return {
        kind: 'movie',
        ...common,
        progress: w.progress ?? 0,
        thumbnailPath: w.thumbnailPath ?? '',
        durationSeconds: w.durationSeconds ?? 0,
        genres: w.genres ?? [],
      }
    case 'show':
      return {
        kind: 'show',
        ...common,
        seasonCount: w.seasonCount ?? 0,
        episodeCount: w.episodeCount ?? 0,
        unwatchedCount: w.unwatchedCount ?? 0,
        genres: w.genres ?? [],
      }
    case 'episode': {
      const showId = filmId(w.showId)
      if (!showId) return undefined
      return {
        kind: 'episode',
        ...common,
        progress: w.progress ?? 0,
        thumbnailPath: w.thumbnailPath ?? '',
        durationSeconds: w.durationSeconds ?? 0,
        showId,
        season: w.season ?? 0,
        number: w.episode ?? 0,
        episodeTitle: w.episodeTitle ?? '',
      }
    }
    default:
      return undefined
  }
}

export function toFilmCards(items: FilmCardWire[] | null | undefined): FilmCard[] {
  return distinctById((items ?? []).flatMap((w) => toFilmCard(w) ?? []))
}

/** A shelf of a kind this page does not know is left out, rather than titled wrongly. */
export function toFilmShelf(w: FilmShelfWire): FilmShelf | undefined {
  const kind = SHELF_KINDS.find((k) => k === w.kind)
  if (!kind || !w.key) return undefined
  const cards = toFilmCards(w.items)
  const total = Math.max(w.total ?? 0, cards.length)
  return { key: w.key, kind, title: w.title ?? '', cards, total, hasMore: total > cards.length }
}

export function toFilmShelves(w: { shelves?: FilmShelfWire[] | null }): FilmShelf[] {
  return (w.shelves ?? []).flatMap((s) => toFilmShelf(s) ?? [])
}

function toPlay(w: FilmPageWire['play']): FilmPlay {
  const videoId = filmId(w?.videoId)
  if (!videoId) return { kind: 'nothing' }
  return {
    kind: 'start',
    videoId,
    season: w?.season ?? 0,
    episode: w?.episode ?? 0,
    durationSeconds: w?.durationSeconds ?? 0,
    resumeAtSeconds: w?.resume ? (w.positionSeconds ?? 0) : 0,
  }
}

function toEpisode(w: FilmEpisodeWire): FilmEpisode | undefined {
  const id = filmId(w.id)
  if (!id) return undefined
  return {
    id,
    season: w.season ?? 0,
    number: w.number ?? 0,
    title: w.title ?? '',
    summary: w.summary ?? '',
    stillPath: w.stillPath ?? '',
    durationSeconds: w.durationSeconds ?? 0,
    progress: w.progress ?? 0,
    watched: w.watched ?? false,
  }
}

export function toFilmPage(w: FilmPageWire): FilmPage {
  const id = filmId(w.id)
  if (!id) throw new RangeError(String(w.id))
  const kind: FilmPageKind = w.kind === 'show' ? 'show' : w.kind === 'episode' ? 'episode' : 'movie'
  const ratings: FilmRating[] = (w.ratings ?? []).flatMap((r) => {
    const source = RATING_SOURCES.find((s) => s === r.source)
    return source && (r.value ?? 0) > 0 ? [{ source, value: r.value ?? 0 }] : []
  })
  return {
    id,
    kind,
    title: w.title ?? '',
    originalTitle: w.originalTitle ?? '',
    tagline: w.tagline ?? '',
    summary: w.summary ?? '',
    year: w.year ?? 0,
    durationSeconds: w.durationSeconds ?? 0,
    contentRating: w.contentRating ?? '',
    genres: w.genres ?? [],
    directors: w.directors ?? [],
    cast: (w.cast ?? []).flatMap((p) =>
      p.name?.trim() ? [{ name: p.name, role: p.role ?? '', photoUrl: p.photoUrl ?? '' }] : [],
    ),
    ratings,
    posterPath: w.posterPath ?? '',
    backdropPath: w.backdropPath ?? '',
    watched: w.watched ?? false,
    play: toPlay(w.play),
    seasons: (w.seasons ?? []).flatMap((s) => {
      const seasonId = filmId(s.id)
      if (!seasonId) return []
      return [
        {
          id: seasonId,
          number: s.number ?? 0,
          title: s.title ?? '',
          posterPath: s.posterPath ?? '',
          episodes: distinctById((s.episodes ?? []).flatMap((e) => toEpisode(e) ?? [])),
        },
      ]
    }),
    tracks: {
      video: w.media?.video ?? '',
      audio: w.media?.audio ?? [],
      subtitles: w.media?.subtitles ?? [],
    },
    showId: filmId(w.showId) ?? '',
    showTitle: w.showTitle ?? '',
  }
}

/** The reason in a refused PUT /api/films/plex: `{"error":"token","detail":"…"}` with a 422. */
export function plexRefusalOf(error: unknown): PlexRefusal {
  if (!(error instanceof HttpError) || error.status !== 422) return 'other'
  try {
    const reason = (JSON.parse(error.message) as { error?: unknown }).error
    return reason === 'address' || reason === 'token' || reason === 'unreachable' ? reason : 'other'
  } catch {
    return 'other'
  }
}

export function toPlexServer(w: PlexServerWire): PlexServer {
  return { url: w.url ?? '', hasToken: w.hasToken === true, connected: w.connected === true }
}

// --- requests --------------------------------------------------------------

/**
 * The gateway reads titles and summaries in English for `Accept-Language: en`
 * and in the library's own language otherwise, so the page's language is sent,
 * not the browser's.
 */
const inLanguage = (language: string): RequestInit => ({ headers: { 'Accept-Language': language } })

export const filmsRepository = {
  async plexStatus(): Promise<PlexServer> {
    return toPlexServer(await apiJSON<PlexServerWire>(`${BASE}/plex`))
  },
  /** Asks the server first; an empty token keeps the one saved. Throws an HttpError Plex refused. */
  async savePlex(url: string, token: string): Promise<PlexServer> {
    return toPlexServer(
      await apiJSON<PlexServerWire>(`${BASE}/plex`, { method: 'PUT', body: JSON.stringify({ url, token }) }),
    )
  },
  async forgetPlex(): Promise<void> {
    await apiJSON<void>(`${BASE}/plex`, { method: 'DELETE' })
  },
  async home(language: string): Promise<FilmShelf[]> {
    return toFilmShelves(await apiJSON<{ shelves?: FilmShelfWire[] }>(BASE, inLanguage(language)))
  },
  /** Null for a shelf of a kind this page does not draw; never undefined, which a query cannot hold. */
  async shelf(key: string, language: string): Promise<FilmShelf | null> {
    const w = await apiJSON<FilmShelfWire>(`${BASE}/shelf?key=${encodeURIComponent(key)}`, inLanguage(language))
    return toFilmShelf(w) ?? null
  },
  async search(query: string, language: string): Promise<FilmCard[]> {
    const w = await apiJSON<{ items?: FilmCardWire[] }>(
      `${BASE}/search?q=${encodeURIComponent(query)}`,
      inLanguage(language),
    )
    return toFilmCards(w.items)
  },
  /** A movie, a show, a season or an episode, watched or not, for this profile. */
  async setWatched(id: FilmId, watched: boolean): Promise<void> {
    await apiJSON<void>(`${BASE}/${encodeURIComponent(id)}/watched`, {
      method: 'POST',
      body: JSON.stringify({ watched }),
    })
  },
  /** A movie or an episode, taken out of Plex with its file. */
  async remove(id: FilmId): Promise<void> {
    await apiJSON<void>(`${BASE}/${encodeURIComponent(id)}`, { method: 'DELETE' })
  },
  async page(id: FilmId, language: string): Promise<FilmPage> {
    return toFilmPage(await apiJSON<FilmPageWire>(`${BASE}/${encodeURIComponent(id)}`, inLanguage(language)))
  },
}
