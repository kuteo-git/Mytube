import { useTranslation } from 'react-i18next'
import { useSavedClips } from '@/features/clips/application/queries'
import { clipCoverURL } from '@/features/clips/infrastructure/clipsRepository'
import { useFormat } from '@/shared/lib/useFormat'
import { InfiniteList } from '@/shared/ui/InfiniteList'
import { PageHeading } from '@/shared/ui/PageHeading'
import { PageLink } from '@/shared/ui/PageLink'

export function SavedClipsPage() {
  const { t } = useTranslation()
  const fmt = useFormat()
  const { data, isPending, isError, hasNextPage, isFetchingNextPage, fetchNextPage } = useSavedClips()
  const clips = data?.pages.flat() ?? []

  return (
    <div className="px-4 pb-16 min-[700px]:px-6">
      <PageHeading>{t('clips.savedTitle')}</PageHeading>
      <div className="grid grid-cols-[repeat(auto-fill,minmax(max(104px,min(30%,180px)),1fr))] gap-2 min-[700px]:gap-4">
        {isPending && Array.from({ length: 12 }, (_, i) => <div key={i} className="aspect-9/16 animate-pulse rounded-xl bg-surface" />)}
        {clips.map((clip) => (
          <PageLink key={clip.id} to={`/tiktok/saved/${clip.id}`} aria-label={clip.text || clip.channelName} className="min-w-0">
            <div className="relative aspect-9/16 overflow-hidden rounded-xl bg-surface">
              <img src={clipCoverURL(clip.id)} alt="" loading="lazy" className="size-full object-cover" />
              <span className="absolute right-1.5 bottom-1.5 rounded bg-badge px-1 text-xs font-medium">
                {fmt.duration(Math.floor(clip.durationSeconds))}
              </span>
            </div>
            <p className="mt-2 line-clamp-2 text-sm font-medium">{clip.text}</p>
            <p className="truncate text-xs text-text-2">{clip.channelName}</p>
          </PageLink>
        ))}
      </div>
      <InfiniteList hasMore={hasNextPage} isLoading={isFetchingNextPage} onLoadMore={() => void fetchNextPage()} />
      {isError && <p className="py-16 text-center text-text-2">{t('clips.unreachable')}</p>}
      {!isPending && !isError && clips.length === 0 && (
        <div className="py-16 text-center">
          <p className="font-medium">{t('clips.noSaved')}</p>
          <p className="mt-1 text-sm text-text-2">{t('clips.noSavedDetail')}</p>
        </div>
      )}
    </div>
  )
}
