import { ChevronDown, Sparkles } from 'lucide-react'
import { useCallback, useState, type ReactNode } from 'react'
import {} from 'react-router-dom'
import type { Video } from '@/features/catalog/domain/video'
import { useUpNext } from '@/features/catalog/application/queries'
import { InfiniteList } from '@/shared/ui/InfiniteList'
import { Pill, ThumbnailSurface } from '@/shared/ui/primitives'

import { hueFromId } from '@/shared/lib/hue'
import { mediaURL } from '@/shared/lib/media'
import { useFormat } from '@/shared/lib/useFormat'
import { useTranslation } from 'react-i18next'
import { PageLink } from '@/shared/ui/PageLink'

/**
 * The agent as the rail's first tab, where the page offers it: chosen, it
 * takes the rail's place beside the picture ([panel]), and All or From brings
 * the list back.
 */
export interface RailAsk {
  active: boolean
  onAsk: () => void
  onLeave: () => void
  panel: ReactNode
}

export function UpNextRail({
  current,
  exclude,
  ask,
}: {
  current: Video
  ask?: RailAsk
  /**
   * Videos already played this sitting. Filtered out rather than merely
   * skipped by "next", so the button and the top of this list always name the
   * same video — a rail whose first row is not what plays next is a lie.
   */
  exclude: ReadonlySet<string>
}) {
  const { t } = useTranslation()
  const [channelFilter, setChannelFilter] = useState<string | undefined>(undefined)
  const [collapsed, setCollapsed] = useState(false)
  const { data, fetchNextPage, hasNextPage, isFetchingNextPage } = useUpNext(current.id, channelFilter)
  const handleLoadMore = useCallback(() => {
    void fetchNextPage()
  }, [fetchNextPage])
  const unseen = data?.filter((video) => !exclude.has(video.id))
  // Once everything on offer has been played this sitting, showing the list
  // again beats showing nothing: an empty rail reads as a broken page, and
  // "next" falls back the same way, so the two still agree about what plays.
  const videos = unseen && unseen.length > 0 ? unseen : data
  const asking = ask?.active === true
  const choose = (filter: string | undefined) => {
    setChannelFilter(filter)
    ask?.onLeave()
  }

  const tabs = (
    <div
      role="tablist"
      aria-label={t('upNext.filter')}
      className="flex shrink-0 gap-2 overflow-x-auto overscroll-x-contain no-scrollbar"
    >
      {ask && (
        <Pill
          role="tab"
          aria-selected={asking}
          active={asking}
          onClick={ask.onAsk}
          className="h-8 gap-1.5 px-3 text-[13px]"
        >
          <Sparkles size={14} />
          {t('agent.ask')}
        </Pill>
      )}
      <Pill
        role="tab"
        aria-selected={!asking && channelFilter === undefined}
        active={!asking && channelFilter === undefined}
        onClick={() => choose(undefined)}
        className="h-8 px-3 text-[13px]"
      >
        {t('upNext.all')}
      </Pill>
      <Pill
        role="tab"
        aria-selected={!asking && channelFilter === current.channel.id}
        active={!asking && channelFilter === current.channel.id}
        onClick={() => choose(current.channel.id)}
        className="h-8 px-3 text-[13px]"
      >
        {t('upNext.fromChannel', { name: current.channel.name })}
      </Pill>
    </div>
  )

  // Asking, the column is the conversation, held beside the picture as the
  // page scrolls: the tabs over it, the rest of the screen's height its own.
  // `top-6` and not the bar's height plus that: the scroller's own padding is
  // the bar, and a sticky box is held inside it. Counted twice, the field sat
  // under the screen's edge and focusing it scrolled the page.
  if (asking && ask) {
    return (
      <aside
        aria-label={t('agent.askVideo')}
        className="sticky top-6 flex h-[calc(100dvh-var(--top-bar)-3rem)] w-full flex-col gap-3"
      >
        {tabs}
        <div className="min-h-0 flex-1">{ask.panel}</div>
      </aside>
    )
  }

  return (
    <aside className="flex w-full flex-col gap-3" aria-label={t('upNext.title')}>
      <div className="flex items-start gap-2 rounded-xl bg-surface px-3 py-2">
        <div className="min-w-0 flex-1">
          <p className="clamp-1 text-sm font-medium">
            {t('upNext.nextIn', { title: videos?.[0]?.title ?? t('upNext.nothingQueued') })}
          </p>
          <p className="clamp-1 text-xs text-text-2">{videos?.[0]?.channel.name}</p>
        </div>
        <button
          type="button"
          aria-label={collapsed ? t('upNext.expand') : t('upNext.collapse')}
          aria-expanded={!collapsed}
          onClick={() => setCollapsed((c) => !c)}
          className="grid h-8 w-8 shrink-0 place-items-center rounded-full hover:bg-surface-hover"
        >
          <ChevronDown
            size={20}
            className="transition-transform duration-150 ease-out"
            style={{ transform: collapsed ? 'rotate(-90deg)' : undefined }}
          />
        </button>
      </div>

      {!collapsed && (
        <>
          {tabs}

          <ul className="flex flex-col gap-2">
            {videos?.map((video) => (
              <li key={video.id}>
                <SuggestionRow video={video} />
              </li>
            ))}
          </ul>

          <InfiniteList
            hasMore={Boolean(hasNextPage)}
            isLoading={isFetchingNextPage}
            onLoadMore={handleLoadMore}
          />
        </>
      )}
    </aside>
  )
}

/**
 * A rail with no tabs of its own (the queue, a show's episodes) with the agent
 * offered beside it: Ask and the rail's own name as two tabs.
 */
export function AskOrRail({ ask, children }: { ask: RailAsk; children: ReactNode }) {
  const { t } = useTranslation()
  const tabs = (
    <div role="tablist" className="flex shrink-0 gap-2">
      <Pill
        role="tab"
        aria-selected={ask.active}
        active={ask.active}
        onClick={ask.onAsk}
        className="h-8 gap-1.5 px-3 text-[13px]"
      >
        <Sparkles size={14} />
        {t('agent.ask')}
      </Pill>
      <Pill
        role="tab"
        aria-selected={!ask.active}
        active={!ask.active}
        onClick={ask.onLeave}
        className="h-8 px-3 text-[13px]"
      >
        {t('upNext.title')}
      </Pill>
    </div>
  )
  if (ask.active) {
    return (
      <aside
        aria-label={t('agent.askVideo')}
        className="sticky top-6 flex h-[calc(100dvh-var(--top-bar)-3rem)] w-full flex-col gap-3"
      >
        {tabs}
        <div className="min-h-0 flex-1">{ask.panel}</div>
      </aside>
    )
  }
  return (
    <div className="flex w-full flex-col gap-3">
      {tabs}
      {children}
    </div>
  )
}

function SuggestionRow({ video }: { video: Video }) {
  const { t } = useTranslation()
  const fmt = useFormat()
  // "New" means recently ingested, not recently published — keep the window
  // tight so the badge stays meaningful instead of decorating every row.
  const isNew = Date.now() - new Date(video.addedAt).getTime() < 2 * 86_400_000

  return (
    <PageLink
      to={`/watch/${video.id}`}
      className="flex gap-2 rounded-xl p-1 transition-colors duration-150 ease-out hover:bg-surface-hover"
    >
      <div className="w-[168px] shrink-0">
        <ThumbnailSurface
          hue={hueFromId(video.id)}
          src={mediaURL(video.thumbnailPath)}
          alt={video.title}
          channelName={video.channel.name}
          rounded="rounded-lg"
        >
          {/* Nothing when the length is not known — the same rule the queue
              rail beside it already followed. */}
          {video.durationSeconds > 0 && (
            <span className="absolute right-1 bottom-1 rounded bg-badge px-1 text-[11px] font-medium tabular-nums">
              {fmt.duration(video.durationSeconds)}
            </span>
          )}
        </ThumbnailSurface>
      </div>
      <div className="min-w-0 flex-1">
        <h4 className="clamp-2 text-sm leading-5 font-medium">{video.title}</h4>
        <p className="mt-1 text-xs text-text-2">{video.channel.name}</p>
        <p className="text-xs text-text-2">
          {[
            video.viewCount > 0 ? fmt.views(video.viewCount) : null,
            video.publishedAt ? fmt.relative(video.publishedAt) : null,
          ]
            .filter(Boolean)
            .join(' • ')}
        </p>
        {isNew && (
          <span className="mt-1 inline-block rounded bg-surface px-1.5 py-0.5 text-[11px] text-text-2">
            {t('more.newBadgeShort')}
          </span>
        )}
      </div>
    </PageLink>
  )
}
