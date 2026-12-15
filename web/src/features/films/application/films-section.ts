import type { FilmShelf } from '@/features/films/domain/film'

/** Which part of the library a Films route shows: the sidebar's three items. */
export type FilmsSection = 'home' | 'movies' | 'shows'

/**
 * The shelves a section shows, in the gateway's order. Home is all of them;
 * Movies and TV shows are each library of that kind (a household may keep
 * several), never Continue watching or a genre.
 */
export function shelvesFor(section: FilmsSection, shelves: FilmShelf[]): FilmShelf[] {
  switch (section) {
    case 'home':
      return shelves
    case 'movies':
      return shelves.filter((s) => s.kind === 'movies')
    case 'shows':
      return shelves.filter((s) => s.kind === 'shows')
  }
}
