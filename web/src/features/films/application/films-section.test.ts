import { describe, expect, it } from 'vitest'

import { toFilmShelves } from '@/features/films/infrastructure/filmsRepository'
import { homeSample } from '@/features/films/infrastructure/gateway-samples.test.data'
import { shelvesFor } from './films-section'

const shelves = toFilmShelves(homeSample)

describe('the shelves a Films route shows', () => {
  it('shows every shelf on Films', () => {
    expect(shelvesFor('home', shelves)).toEqual(shelves)
  })

  it('shows only the movie libraries on Movies', () => {
    expect(shelvesFor('movies', shelves).map((s) => s.key)).toEqual(['section-1'])
  })

  it('shows only the show libraries on TV shows', () => {
    expect(shelvesFor('shows', shelves).map((s) => s.key)).toEqual(['section-2'])
  })
})
