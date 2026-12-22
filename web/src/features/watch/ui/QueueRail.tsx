import { useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import type { QueueItem } from '@/features/watch/application/queue'
import { EditableQueue, QueueVideoRow } from '@/shared/ui/EditableQueue'

/**
 * The list being played through, beside the player: where you are in it and
 * what is coming, each row dragged by its handle or taken away by its X, as
 * up next is. The one playing stays.
 */
export function QueueRail({
  items,
  currentIndex,
  search,
  label = '',
  onMove,
  onRemove,
  onOpenRow,
}: {
  items: QueueItem[]
  currentIndex: number
  /** Carried by a row's link: the list, as arranged once it is. */
  search: string
  /** The list's own name. Empty falls back to the generic wording. */
  label?: string
  onMove: (from: number, to: number) => void
  onRemove: (index: number) => void
  /** A row pressed, before its link is followed. */
  onOpenRow?: () => void
}) {
  const { t } = useTranslation()
  const listRef = useRef<HTMLDivElement>(null)

  // Deep into a long queue the playing item would otherwise be off-screen, and
  // the rail would look like it had stopped following along.
  useEffect(() => {
    if (currentIndex < 0) return
    listRef.current?.querySelectorAll(':scope > ol > li')[currentIndex]?.scrollIntoView({ block: 'nearest' })
  }, [currentIndex])

  return (
    <aside className="flex w-full flex-col rounded-xl bg-surface" aria-label={t('ui.queue')}>
      <div className="border-b border-line px-4 py-3">
        <p className="text-sm font-medium">{label ? t('ui.playingFrom', { name: label }) : t('upNext.playingFromQueue')}</p>
        <p className="mt-0.5 text-xs text-text-2">
          {currentIndex >= 0
            ? `${currentIndex + 1} / ${items.length}`
            : t('ui.videoCount', { count: items.length })}
        </p>
      </div>

      <div ref={listRef} className="max-h-[70vh] overflow-y-auto py-1 pr-1 no-scrollbar">
        <EditableQueue items={items} idOf={(it) => it.id} label={t('ui.queue')} onMove={onMove}>
          {(item, index, handle) => (
            <div className={index === currentIndex ? 'rounded-xl bg-surface-hover' : undefined}>
              <QueueVideoRow
                facts={{
                  id: item.id,
                  title: item.title,
                  subtitle: item.channelName,
                  channelName: item.channelName,
                  thumbnailUrl: item.thumbnailUrl,
                  durationSeconds: item.durationSeconds,
                  viewCount: 0,
                  publishedAt: item.publishedAt,
                  current: index === currentIndex,
                  isNew: false,
                }}
                handle={handle}
                to={`/watch/${item.id}${search}`}
                onOpen={onOpenRow}
                onRemove={index === currentIndex ? undefined : () => onRemove(index)}
              />
            </div>
          )}
        </EditableQueue>
      </div>
    </aside>
  )
}
