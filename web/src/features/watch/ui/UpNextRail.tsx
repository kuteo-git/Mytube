import { ChevronDown, Sparkles } from 'lucide-react'
import { useCallback, useState, type ReactNode } from 'react'
import {} from 'react-router-dom'
import type { Video } from '@/features/catalog/domain/video'
import { useUpNext } from '@/features/catalog/application/queries'
import { InfiniteList } from '@/shared/ui/InfiniteList'
import { EditableQueue, QueueVideoRow } from '@/shared/ui/EditableQueue'
import { Pill } from '@/shared/ui/primitives'

import { mediaURL } from '@/shared/lib/media'
import { useTranslation } from 'react-i18next'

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
  videos,
  channelFilter,
  onChannelFilter,
  onMove,
  onRemove,
  rowSearch,
  onOpenRow,
  ask,
}: {
  current: Video
  /**
   * The rows as they are shown: not played this sitting, and as arranged by
   * hand (`useArrangedUpNext`). Their first is what plays next, so the button
   * and the top of this list always name the same video.
   */
  videos: Video[]
  /** The chip chosen: a channel's id, or undefined for All. */
  channelFilter: string | undefined
  onChannelFilter: (channel: string | undefined) => void
  onMove: (from: number, to: number) => void
  onRemove: (index: number) => void
  /** Carried by a row's link: the arranged list, once there is one. */
  rowSearch: string
  /** A row pressed, before its link is followed. */
  onOpenRow?: () => void
  ask?: RailAsk
}) {
  const { t } = useTranslation()
  const [collapsed, setCollapsed] = useState(false)
  // Asked again here only for its pages: the same query the page reads.
  const { fetchNextPage, hasNextPage, isFetchingNextPage } = useUpNext(current.id, channelFilter)
  const handleLoadMore = useCallback(() => {
    void fetchNextPage()
  }, [fetchNextPage])
  const asking = ask?.active === true
  const choose = (filter: string | undefined) => {
    onChannelFilter(filter)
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
            {t('upNext.nextIn', { title: videos[0]?.title ?? t('upNext.nothingQueued') })}
          </p>
          <p className="clamp-1 text-xs text-text-2">{videos[0]?.channel.name}</p>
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

          <EditableQueue items={videos} idOf={(v) => v.id} label={t('upNext.title')} onMove={onMove}>
            {(video, index, handle) => (
              <QueueVideoRow
                facts={{
                  id: video.id,
                  title: video.title,
                  subtitle: video.channel.name,
                  channelName: video.channel.name,
                  thumbnailUrl: mediaURL(video.thumbnailPath) ?? '',
                  durationSeconds: video.durationSeconds,
                  viewCount: video.viewCount,
                  publishedAt: video.publishedAt ?? '',
                  current: false,
                  isNew: isNewlyAdded(video.addedAt),
                }}
                handle={handle}
                to={`/watch/${video.id}${rowSearch}`}
                onOpen={onOpenRow}
                onRemove={() => onRemove(index)}
              />
            )}
          </EditableQueue>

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

/** "New" is recently ingested, not recently published: a tight window keeps the badge meaning something. */
function isNewlyAdded(addedAt: string): boolean {
  return Date.now() - new Date(addedAt).getTime() < 2 * 86_400_000
}
