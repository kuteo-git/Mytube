import { useQuery } from '@tanstack/react-query'
import { httpCatalogRepository as repo } from '@/features/catalog/infrastructure/catalogRepository'
import { spokenLanguageOf, type SpokenLanguage } from './narration-language'

/**
 * The language spoken in a video, or undefined while it is being asked.
 *
 * Asked only when `enabled`: the gateway's first answer about a video may wait
 * on YouTube, which is a request nobody should pay for who is not going to hear
 * narration. A failed request is "not known", which narrates, because narration
 * the viewer switched on is not taken away by a gateway that could not answer.
 */
export function useSpokenLanguage(
  videoId: string | undefined,
  enabled: boolean,
): SpokenLanguage | undefined {
  const { data, isError } = useQuery({
    queryKey: ['spoken-language', videoId],
    queryFn: () => repo.getSpokenLanguage(videoId!),
    enabled: enabled && Boolean(videoId),
    staleTime: Infinity,
    retry: false,
  })
  if (isError) return 'unknown'
  return data === undefined ? undefined : spokenLanguageOf(data)
}
