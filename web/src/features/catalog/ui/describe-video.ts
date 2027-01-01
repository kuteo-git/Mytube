import type { Video } from '@/features/catalog/domain/video'
import type { useFormat } from '@/shared/lib/useFormat'

/**
 * Scanned videos have no view count or upload date: flat listings omit both.
 * Printing "0 views • 1 minute ago" for all of them would be a plausible lie,
 * so each part appears only when it is actually known.
 */
export function describeVideo(
  video: Pick<Video, 'viewCount' | 'publishedAt'>,
  fmt: Pick<ReturnType<typeof useFormat>, 'views' | 'relative'>,
): string {
  const parts: string[] = []
  if (video.viewCount > 0) parts.push(fmt.views(video.viewCount))
  if (video.publishedAt) parts.push(fmt.relative(video.publishedAt))
  return parts.join(' • ')
}
