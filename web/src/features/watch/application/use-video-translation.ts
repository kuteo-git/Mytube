import { useCallback } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { fetchVideoTranslation } from '@/features/watch/infrastructure/narration-cache'
import {
  type TranslationStyle,
  type VideoTranslation,
  choosingDoesSomething,
} from '@/features/watch/domain/translation-style'
import { chooseTranslationStyle } from './narration'

/** How often the menu's percentages are read while a voice is translated. */
const WORKING_POLL_MS = 3000

/**
 * The style this video is read in and how far each style has got, for the
 * player's translation menu, and the act of choosing one.
 *
 * Asked only while the menu is offered (`enabled`), and again every few
 * seconds while a pass is translating (`working`), so the half-done voice's
 * percentage moves while somebody is looking at it.
 */
export function useVideoTranslation(
  videoId: string | undefined,
  enabled: boolean,
  working: boolean,
): {
  translation: VideoTranslation | undefined
  choose: (style: TranslationStyle, fromTime: number) => void
} {
  const client = useQueryClient()
  const { data } = useQuery({
    queryKey: ['video-translation', videoId],
    // Null, not undefined, for a gateway that could not answer: a query
    // may not resolve to undefined.
    queryFn: () => fetchVideoTranslation(videoId!),
    enabled: enabled && Boolean(videoId),
    refetchInterval: working ? WORKING_POLL_MS : false,
    retry: false,
  })

  const choose = useCallback(
    (style: TranslationStyle, fromTime: number) => {
      if (!videoId) return
      // Choosing the voice already in use, with every line, asks for nothing.
      if (data && !choosingDoesSomething(data, style)) return
      // Drawn first, sent second: the segment lights at once.
      if (data) client.setQueryData(['video-translation', videoId], { ...data, style })
      void chooseTranslationStyle(videoId, style, fromTime).then(() =>
        client.invalidateQueries({ queryKey: ['video-translation', videoId] }),
      )
    },
    [client, data, videoId],
  )

  return { translation: data ?? undefined, choose }
}
