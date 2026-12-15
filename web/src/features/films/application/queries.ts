import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import type { FilmId } from '@/features/films/domain/film'
import { filmsRepository as repo } from '@/features/films/infrastructure/filmsRepository'

export const filmKeys = {
  plex: ['films', 'plex'] as const,
  all: ['films'] as const,
}

/**
 * Whether the household's Plex answers. Asked once per page load and again only
 * when Settings → Plex changes it (that page invalidates `filmKeys.plex`), never
 * on focus: a Films group that vanishes while somebody is in it is worse than
 * one that stays a little longer (the app's `phoneTabs` rule).
 */
export function usePlexStatus() {
  return useQuery({
    queryKey: filmKeys.plex,
    queryFn: () => repo.plexStatus(),
    staleTime: Infinity,
    refetchOnWindowFocus: false,
    retry: false,
  })
}

/** Whether Films is offered at all: only once the gateway has said its Plex answers. */
export function useFilmsOffered(): boolean {
  return usePlexStatus().data?.connected === true
}

function useLanguage(): string {
  return useTranslation().i18n.language
}

export function useFilmHome() {
  const language = useLanguage()
  return useQuery({
    queryKey: [...filmKeys.all, 'home', language],
    queryFn: () => repo.home(language),
    staleTime: 60_000,
  })
}

export function useFilmShelf(key: string) {
  const language = useLanguage()
  return useQuery({
    queryKey: [...filmKeys.all, 'shelf', key, language],
    queryFn: () => repo.shelf(key, language),
    staleTime: 60_000,
  })
}

export function useFilmPage(id: FilmId) {
  const language = useLanguage()
  return useQuery({
    queryKey: [...filmKeys.all, 'page', id, language],
    queryFn: () => repo.page(id, language),
    staleTime: 30_000,
  })
}
