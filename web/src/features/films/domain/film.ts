/**
 * The household's Plex library, as the pages here think of it.
 *
 * Not the gateway's JSON: the wire may omit any field, and it carries fields
 * shaped for the phone. Absence is decided once, in the mapper
 * (`infrastructure/filmsRepository.ts`), and named here (`hasMore`,
 * `FilmPlay`), never re-decided on a screen.
 */

/** A film's catalogue id, "plex-<key>": a movie, a show, a season or an episode. */
export type FilmId = string & { readonly brand: 'FilmId' }

const FILM_ID = /^plex-[A-Za-z0-9]+$/

/** The one place the id's shape is read (the app's `isFilmId`). */
export function isFilmId(id: string): id is FilmId {
  return FILM_ID.test(id)
}

/** How far through, 0 to 1. Past this a film is finished (the credits). */
export const FILM_FINISHED = 0.95

export type FilmCard =
  | {
      kind: 'movie'
      id: FilmId
      title: string
      year: number
      posterPath: string
      progress: number
      thumbnailPath: string
      durationSeconds: number
      addedAt: string
      /** Plex's, in the library's language; a library's page groups its rows by them. */
      genres: string[]
    }
  | {
      kind: 'show'
      id: FilmId
      title: string
      year: number
      posterPath: string
      seasonCount: number
      episodeCount: number
      unwatchedCount: number
      addedAt: string
      genres: string[]
    }
  | {
      /** Only in Continue watching: the show's poster, the episode's place in it. */
      kind: 'episode'
      id: FilmId
      title: string
      year: number
      posterPath: string
      progress: number
      thumbnailPath: string
      durationSeconds: number
      showId: FilmId
      season: number
      number: number
      episodeTitle: string
      addedAt: string
    }

/**
 * What a shelf holds. `continue` is this profile's; `movies` and `shows` are
 * one Plex library each; `genre` is every film of one genre.
 */
export type FilmShelfKind = 'continue' | 'movies' | 'shows' | 'genre'

export interface FilmShelf {
  key: string
  kind: FilmShelfKind
  /** Plex's name for a library or a genre; empty for Continue watching, which the page names. */
  title: string
  cards: FilmCard[]
  total: number
  /** Whether the gateway holds more than it sent (`GET /api/films/shelf` has the rest). */
  hasMore: boolean
}

export type RatingSource = 'imdb' | 'rt-critics' | 'rt-audience' | 'tmdb'

/** A score out of ten. */
export interface FilmRating {
  source: RatingSource
  value: number
}

export interface FilmPerson {
  name: string
  role: string
  photoUrl: string
}

export interface FilmEpisode {
  id: FilmId
  season: number
  number: number
  title: string
  summary: string
  stillPath: string
  durationSeconds: number
  progress: number
  watched: boolean
}

export interface FilmSeason {
  id: FilmId
  number: number
  title: string
  posterPath: string
  episodes: FilmEpisode[]
}

/**
 * What a page's main button opens: the movie, or the show's next episode.
 * `resumeAtSeconds` is 0 for a start from the beginning ("Play", not "Resume").
 */
export type FilmPlay =
  | { kind: 'nothing' }
  | {
      kind: 'start'
      videoId: FilmId
      season: number
      episode: number
      durationSeconds: number
      resumeAtSeconds: number
    }

export type FilmPageKind = 'movie' | 'show' | 'episode'

export interface FilmPage {
  id: FilmId
  kind: FilmPageKind
  title: string
  originalTitle: string
  tagline: string
  summary: string
  year: number
  durationSeconds: number
  contentRating: string
  genres: string[]
  directors: string[]
  cast: FilmPerson[]
  ratings: FilmRating[]
  posterPath: string
  backdropPath: string
  watched: boolean
  play: FilmPlay
  /** Empty for a movie. */
  seasons: FilmSeason[]
  /** The file's tracks as Plex labels them, for the page; empty for a show. */
  tracks: { video: string; audio: string[]; subtitles: string[] }
  /** An episode's show; empty otherwise. */
  showId: FilmId | ''
  showTitle: string
}

/** The household's Plex as the gateway holds it. The token never comes back. */
export interface PlexServer {
  url: string
  hasToken: boolean
  /** Whether that Plex answered the gateway: Films is offered only then. */
  connected: boolean
}

/** A catalogue video's film id when it is a film from the household's Plex (a movie or an episode). */
export function filmIdOf(video: { id: string; kind?: string }): FilmId | undefined {
  return isFilmId(video.id) && (video.kind === 'movie' || video.kind === 'episode') ? video.id : undefined
}

/**
 * Why the gateway refused a Plex server, as it names it: an address that is
 * not http(s), a token Plex refused or none given, or a server that did not
 * answer. `other` for an answer this page does not know.
 */
export type PlexRefusal = 'address' | 'token' | 'unreachable' | 'other'
