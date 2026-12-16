import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import type { FilmId } from '@/features/films/domain/film'
import { useProfileScope } from '@/features/identity/application/use-profile-scope'
import { filmsRepository as repo } from '@/features/films/infrastructure/filmsRepository'

export const filmKeys = {
  plex: ['films', 'plex'] as const,
  all: ['films'] as const,
}

/**
 * Whether the household's Plex answers. Asked once per page load and again only
 * when Settings → Plex changes it (that page invalidates `filmKeys.plex`), never
 * on focus: a Films entry that vanishes while somebody is in it is worse than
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

/**
 * The page's language and the profile, for a key: the library is read in the
 * page's language, and Continue watching, progress and watched are each
 * profile's own, so two people's answers are never one cache entry.
 */
function useScope(): [string, string] {
  return [useProfileScope(), useTranslation().i18n.language]
}

export function useFilmHome() {
  const [me, language] = useScope()
  return useQuery({
    queryKey: [...filmKeys.all, 'home', me, language],
    queryFn: () => repo.home(language),
    staleTime: 60_000,
  })
}

export function useFilmShelf(key: string) {
  const [me, language] = useScope()
  return useQuery({
    queryKey: [...filmKeys.all, 'shelf', key, me, language],
    queryFn: () => repo.shelf(key, language),
    staleTime: 60_000,
  })
}

export function useFilmPage(id: FilmId) {
  const [me, language] = useScope()
  return useQuery({
    queryKey: [...filmKeys.all, 'page', id, me, language],
    queryFn: () => repo.page(id, language),
    staleTime: 30_000,
  })
}

/** The library's films matching a search, asked only while Films is offered. */
export function useFilmSearch(query: string, enabled: boolean) {
  const [me, language] = useScope()
  const q = query.trim()
  return useQuery({
    queryKey: [...filmKeys.all, 'search', q, me, language],
    queryFn: () => repo.search(q, language),
    enabled: enabled && q.length > 0,
    staleTime: 60_000,
  })
}

/**
 * Everything a watched mark or a deletion changes: the films (Continue
 * watching, a page's ticks) and the catalogue's copy of the video, which the
 * watch page resumes from.
 */
function useRefreshFilms() {
  const queryClient = useQueryClient()
  return () => {
    // Not the Plex status under the same prefix: Films is never taken away mid-use.
    void queryClient.invalidateQueries({ queryKey: filmKeys.all, predicate: (q) => q.queryKey[1] !== 'plex' })
    void queryClient.invalidateQueries({ queryKey: ['video'] })
  }
}

export function useSetFilmWatched() {
  const refresh = useRefreshFilms()
  return useMutation({
    mutationFn: ({ id, watched }: { id: FilmId; watched: boolean }) => repo.setWatched(id, watched),
    onSettled: refresh,
  })
}

export function useDeleteFilm() {
  const refresh = useRefreshFilms()
  return useMutation({
    mutationFn: (id: FilmId) => repo.remove(id),
    onSuccess: refresh,
  })
}

/** Saves the household's Plex once the gateway has asked it; Films then appears or goes. */
export function useSavePlex() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({ url, token }: { url: string; token: string }) => repo.savePlex(url, token),
    onSuccess: (server) => {
      queryClient.setQueryData(filmKeys.plex, server)
      void queryClient.invalidateQueries({ queryKey: filmKeys.all, predicate: (q) => q.queryKey[1] !== 'plex' })
    },
  })
}

export function useForgetPlex() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: () => repo.forgetPlex(),
    onSuccess: () => queryClient.setQueryData(filmKeys.plex, { url: '', hasToken: false, connected: false }),
  })
}
