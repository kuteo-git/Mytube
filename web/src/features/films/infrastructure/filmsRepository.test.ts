import { describe, expect, it } from 'vitest'

import { isFilmId } from '@/features/films/domain/film'
import { homeSample, movieSample, showSample } from './gateway-samples.test.data'
import { HttpError } from '@/shared/api/http'
import { plexRefusalOf, toFilmCard, toFilmPage, toFilmShelf, toFilmShelves, toPlexServer } from './filmsRepository'

describe('the films home, read from the gateway', () => {
  const shelves = toFilmShelves(homeSample)

  it('keeps every shelf kind the gateway sends, in its order', () => {
    expect(shelves.map((s) => [s.key, s.kind])).toEqual([
      ['continue', 'continue'],
      ['section-1', 'movies'],
      ['section-2', 'shows'],
      ['genre-Phim Hành Động', 'genre'],
    ])
  })

  it('says a shelf has more when the gateway holds more than it sent', () => {
    const movies = shelves.find((s) => s.key === 'section-1')
    expect(movies?.cards).toHaveLength(2)
    expect(movies?.total).toBe(10)
    expect(movies?.hasMore).toBe(true)
  })

  it('reads an episode in Continue watching with its show and its place', () => {
    const card = shelves[0].cards[0]
    expect(card).toMatchObject({
      kind: 'episode',
      id: 'plex-1032',
      showId: 'plex-1030',
      season: 4,
      number: 1,
      episodeTitle: 'The Other Side of the Sea',
      progress: 0.348,
    })
  })

  it('reads a show card with its counts', () => {
    const card = shelves.find((s) => s.kind === 'shows')?.cards[0]
    expect(card?.kind).toBe('show')
    if (card?.kind !== 'show') return
    expect(card.episodeCount).toBeGreaterThan(0)
  })

  it('leaves out a shelf of a kind it does not know, rather than titling it wrongly', () => {
    expect(toFilmShelf({ key: 'x', kind: 'trailers', items: [] })).toBeUndefined()
  })

  it('takes the count of what arrived when the total is missing or smaller', () => {
    const shelf = toFilmShelf({ key: 'k', kind: 'movies', items: [{ id: 'plex-1', kind: 'movie' }] })
    expect(shelf?.total).toBe(1)
    expect(shelf?.hasMore).toBe(false)
  })

  it('draws a repeated card once, since a key may not repeat', () => {
    const one = { id: 'plex-7', kind: 'movie' }
    expect(toFilmShelf({ key: 'k', kind: 'movies', items: [one, one] })?.cards).toHaveLength(1)
  })

  it('reads a shelf with no items as an empty one', () => {
    expect(toFilmShelf({ key: 'k', kind: 'genre', items: null })?.cards).toEqual([])
  })
})

describe('a film card', () => {
  it('is left out without a film id or with an unknown kind', () => {
    expect(toFilmCard({ id: 'abc', kind: 'movie' })).toBeUndefined()
    expect(toFilmCard({ id: 'plex-1', kind: 'trailer' })).toBeUndefined()
  })

  it('is left out as an episode with no show to belong to', () => {
    expect(toFilmCard({ id: 'plex-1', kind: 'episode' })).toBeUndefined()
  })

  it('fills what the wire omits with named defaults', () => {
    expect(toFilmCard({ id: 'plex-1', kind: 'movie' })).toEqual({
      kind: 'movie',
      id: 'plex-1',
      title: '',
      year: 0,
      posterPath: '',
      addedAt: '',
      progress: 0,
      thumbnailPath: '',
      durationSeconds: 0,
      genres: [],
    })
  })

  it("reads a card's genres, as the gateway sends them", () => {
    const card = toFilmCard({ id: 'plex-868', kind: 'movie', genres: ['Phim Hành Động', 'Phim Chiến Tranh'] })
    expect(card?.kind === 'movie' && card.genres).toEqual(['Phim Hành Động', 'Phim Chiến Tranh'])
    const show = toFilmCard({ id: 'plex-1030', kind: 'show', genres: null })
    expect(show?.kind === 'show' && show.genres).toEqual([])
  })
})

describe("a film's page", () => {
  it('reads a show with its seasons and the next episode to resume', () => {
    const page = toFilmPage(showSample)
    expect(page.kind).toBe('show')
    expect(page.play).toEqual({
      kind: 'start',
      videoId: 'plex-1032',
      season: 4,
      episode: 1,
      durationSeconds: 1437,
      resumeAtSeconds: 500,
    })
    expect(page.seasons[0]).toMatchObject({ id: 'plex-1031', number: 4 })
    expect(page.seasons[0].episodes[0]).toMatchObject({ id: 'plex-1032', progress: 0.348, watched: false })
  })

  it('reads a movie with no seasons, its scores and its tracks', () => {
    const page = toFilmPage(movieSample)
    expect(page.kind).toBe('movie')
    expect(page.seasons).toEqual([])
    expect(page.ratings.map((r) => r.source)).toEqual(['imdb', 'rt-critics', 'rt-audience', 'tmdb'])
    expect(page.tracks.video).toContain('HEVC')
    expect(page.showId).toBe('')
  })

  it('starts from the beginning when the position is not one to go back to', () => {
    const page = toFilmPage({ ...movieSample, play: { ...movieSample.play, resume: false } })
    expect(page.play.kind === 'start' && page.play.resumeAtSeconds).toBe(0)
  })

  it('has nothing to play when the gateway names no video', () => {
    expect(toFilmPage({ id: 'plex-1', kind: 'show' }).play).toEqual({ kind: 'nothing' })
  })

  it('drops a score of nothing, a score from a source it does not know, and a nameless person', () => {
    const page = toFilmPage({
      id: 'plex-1',
      ratings: [
        { source: 'imdb', value: 0 },
        { source: 'letterboxd', value: 8 },
        { source: 'tmdb', value: 7.1 },
      ],
      cast: [{ name: ' ' }, { name: 'Ben Affleck', role: 'Christian Wolff' }],
    })
    expect(page.ratings).toEqual([{ source: 'tmdb', value: 7.1 }])
    expect(page.cast).toEqual([{ name: 'Ben Affleck', role: 'Christian Wolff', photoUrl: '' }])
  })

  it('refuses a page whose id is not a film', () => {
    expect(() => toFilmPage({ id: 'dQw4w9WgXcQ' })).toThrow()
  })
})

describe('the Plex server', () => {
  it('is offered only when the gateway says it answers', () => {
    expect(toPlexServer({ url: 'http://plex', hasToken: true, connected: true }).connected).toBe(true)
    expect(toPlexServer({}).connected).toBe(false)
    expect(toPlexServer({}).url).toBe('')
  })
})

describe('a film id', () => {
  it('is plex- and a key, and nothing else', () => {
    expect(isFilmId('plex-1032')).toBe(true)
    expect(isFilmId('dQw4w9WgXcQ')).toBe(false)
    expect(isFilmId('plex-')).toBe(false)
  })
})

describe('plexRefusalOf', () => {
  it('reads the reason the gateway names, and nothing else', () => {
    // Copied from the gateway's handlePlexSave answers.
    expect(plexRefusalOf(new HttpError(422, '{"error":"token","detail":"plex: unauthorized"}'))).toBe('token')
    expect(plexRefusalOf(new HttpError(422, '{"error":"unreachable","detail":"dial tcp: refused"}'))).toBe('unreachable')
    expect(plexRefusalOf(new HttpError(422, '{"error":"address","detail":"the address must start with http:// or https://"}'))).toBe('address')
    expect(plexRefusalOf(new HttpError(500, 'boom'))).toBe('other')
    expect(plexRefusalOf(new HttpError(422, 'not json'))).toBe('other')
    expect(plexRefusalOf(new Error('offline'))).toBe('other')
  })
})
