import { describe, expect, it } from 'vitest'

import type { FilmCard, FilmId, FilmShelf } from '@/features/films/domain/film'
import { cardPageId, filmsMatching, heroCard, shownProgress } from './browse'

const id = (s: string) => s as FilmId
const movie = (key: string, title: string, progress = 0): FilmCard => ({
  kind: 'movie', id: id(`plex-${key}`), title, year: 2025, posterPath: '', progress,
  thumbnailPath: '', durationSeconds: 6000, addedAt: '',
})
const show = (key: string, title: string): FilmCard => ({
  kind: 'show', id: id(`plex-${key}`), title, year: 2013, posterPath: '', seasonCount: 4,
  episodeCount: 89, unwatchedCount: 80, addedAt: '',
})
const episode: FilmCard = {
  kind: 'episode', id: id('plex-1100'), title: 'Attack on Titan', year: 2013, posterPath: '', progress: 0.4,
  thumbnailPath: '', durationSeconds: 1440, showId: id('plex-1030'), season: 1, number: 3, episodeTitle: '', addedAt: '',
}
const shelf = (kind: FilmShelf['kind'], cards: FilmCard[]): FilmShelf => ({
  key: kind, kind, title: '', cards, total: cards.length, hasMore: false,
})

describe('heroCard', () => {
  it('opens on what this profile was watching', () => {
    expect(heroCard([shelf('movies', [movie('1', 'A')]), shelf('continue', [episode])])).toBe(episode)
  })

  it('falls back to the first movie, then the first show', () => {
    const m = movie('1', 'A')
    const s = show('2', 'B')
    expect(heroCard([shelf('continue', []), shelf('shows', [s]), shelf('movies', [m])])).toBe(m)
    expect(heroCard([shelf('continue', []), shelf('shows', [s])])).toBe(s)
  })

  it('is null for an empty library', () => {
    expect(heroCard([shelf('continue', []), shelf('movies', [])])).toBeNull()
  })
})

describe('cardPageId', () => {
  it('opens an episode on its show', () => {
    expect(cardPageId(episode)).toBe('plex-1030')
    expect(cardPageId(movie('923', 'A'))).toBe('plex-923')
  })
})

describe('filmsMatching', () => {
  const cards = [movie('1', 'Đại Chiến Người Khổng Lồ'), movie('2', 'Hail Mary'), show('3', 'Trò Chơi Vương Quyền')]

  it('finds a title typed without accents', () => {
    expect(filmsMatching(cards, 'dai chien').map((c) => c.title)).toEqual(['Đại Chiến Người Khổng Lồ'])
    expect(filmsMatching(cards, 'VUONG').map((c) => c.title)).toEqual(['Trò Chơi Vương Quyền'])
  })

  it('keeps every card for an empty query', () => {
    expect(filmsMatching(cards, '  ')).toHaveLength(3)
  })
})

describe('shownProgress', () => {
  it('draws a film under way, not one unstarted or a show', () => {
    expect(shownProgress(movie('1', 'A', 0.3))).toBe(0.3)
    expect(shownProgress(movie('1', 'A'))).toBe(0)
    expect(shownProgress(show('2', 'B'))).toBe(0)
  })
})
