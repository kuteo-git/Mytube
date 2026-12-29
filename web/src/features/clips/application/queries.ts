import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useProfileScope } from '@/features/identity/application/use-profile-scope'
import type { ClipChoice } from '../domain/clip'
import { clipsRepository } from '../infrastructure/clipsRepository'
import { feedFor } from './clip-feed'

/** The server's page of saved clips: with fewer, there are no more. */
export const SAVED_PAGE = 60

/** Changed by a press on a clip, which tells no query: always read again. */
const FRESH = { staleTime: 0 }

export function useSavedClips() {
  const me = useProfileScope()
  return useInfiniteQuery({
    queryKey: ['clips-saved', me],
    queryFn: ({ pageParam }) => clipsRepository.saved(pageParam),
    initialPageParam: 0,
    getNextPageParam: (last, pages) => (last.length > 0 ? pages.flat().length : undefined),
    ...FRESH,
  })
}

export function useFollowedChannels() {
  const me = useProfileScope()
  return useQuery({ queryKey: ['clip-channels', me], queryFn: clipsRepository.followed, ...FRESH })
}

export type ClipChoiceKind = 'genres' | 'regions'

const CHOICES = {
  genres: { read: clipsRepository.genres, write: clipsRepository.chooseGenres },
  regions: { read: clipsRepository.regions, write: clipsRepository.chooseRegions },
}

/** What clips are chosen from; a tick chooses the clips to come again. */
export function useClipChoices(kind: ClipChoiceKind) {
  const me = useProfileScope()
  const client = useQueryClient()
  const queryKey = ['clip-choices', kind, me]
  const { data, isError } = useQuery({ queryKey, queryFn: CHOICES[kind].read, ...FRESH })
  const { mutate } = useMutation({
    // One after another: told together, the last to arrive would be kept, not the last ticked.
    scope: { id: `clip-choices-${kind}` },
    mutationFn: (choices: ClipChoice[]) => CHOICES[kind].write(choices.filter((c) => c.chosen).map((c) => c.key)),
    onSuccess: () => feedFor(me).chooseAgain(),
    onError: () => client.invalidateQueries({ queryKey }),
  })
  const toggle = async (key: string) => {
    // A list still on its way was read before this tick, and would undo it.
    await client.cancelQueries({ queryKey })
    const choices = client.getQueryData<ClipChoice[]>(queryKey) ?? []
    const next = choices.map((c) => (c.key === key ? { ...c, chosen: !c.chosen } : c))
    client.setQueryData(queryKey, next)
    mutate(next)
  }
  return { choices: data, isError, toggle }
}
