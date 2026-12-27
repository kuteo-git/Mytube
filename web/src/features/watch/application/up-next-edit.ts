import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useUpNext } from '@/features/catalog/application/queries'
import type { Video } from '@/features/catalog/domain/video'
import { fromCatalogVideo, type KeptList, type QueueItem } from './queue'

/**
 * Up next as somebody arranged it: rows dragged by their handle and rows
 * taken away, for this viewing only. One edit per chip (All, From the
 * channel), so switching keeps each. The phone's `UpNextEdit`.
 */
export interface UpNextEdit<T extends { id: string } = { id: string }> {
  /** The rows in the order they were left, as shown when last touched. */
  order: T[]
  removed: ReadonlySet<string>
}

/** The list shown: the arranged rows first, then any that arrived since (a new page), never a removed one. */
export function arranged<T extends { id: string }>(base: readonly T[], edit: UpNextEdit<T> | undefined): T[] {
  if (!edit) return [...base]
  const ordered = edit.order.filter((it) => !edit.removed.has(it.id))
  const held = new Set(ordered.map((it) => it.id))
  return [...ordered, ...base.filter((it) => !held.has(it.id) && !edit.removed.has(it.id))]
}

export function moving<T extends { id: string }>(
  edit: UpNextEdit<T> | undefined,
  shown: readonly T[],
  from: number,
  to: number,
): UpNextEdit<T> {
  const order = [...shown]
  const [item] = order.splice(from, 1)
  if (item) order.splice(to, 0, item)
  return { order, removed: edit?.removed ?? new Set() }
}

export function removing<T extends { id: string }>(
  edit: UpNextEdit<T> | undefined,
  shown: readonly T[],
  index: number,
): UpNextEdit<T> {
  const gone = shown[index]
  if (!gone) return edit ?? { order: [...shown], removed: new Set() }
  return { order: [...shown], removed: new Set([...(edit?.removed ?? []), gone.id]) }
}

/**
 * The rail's videos: those not played this sitting, or all of them once every
 * one has been, so the rail and "next" still agree about what plays.
 */
export function railVideos(data: readonly Video[] | undefined, played: ReadonlySet<string>): Video[] {
  const unseen = (data ?? []).filter((v) => !played.has(v.id))
  return unseen.length > 0 ? unseen : [...(data ?? [])]
}

/**
 * Up next for [current] under the chip chosen, as it was arranged by hand.
 * Edits are this viewing's: one per chip, kept through switching, gone with
 * the next video. Once touched, every row shown is the list played through
 * ([edited]): its first row next, and a speaker sent the same. [listed] are
 * the rows of the list being played through, which it never suggests again.
 */
export function useArrangedUpNext(
  current: Video | undefined,
  channelFilter: string | undefined,
  played: ReadonlySet<string>,
  listed: ReadonlySet<string>,
) {
  const { t } = useTranslation()
  const videoId = current?.id ?? ''
  const { data, isPending } = useUpNext(current?.id, channelFilter)
  const [held, setHeld] = useState<{ videoId: string; edits: Record<string, UpNextEdit<Video>> }>({
    videoId,
    edits: {},
  })
  const edits = held.videoId === videoId ? held.edits : {}
  const chip = channelFilter ?? ''
  const edit = edits[chip]
  const shown = arranged(railVideos(data?.filter((v) => !listed.has(v.id)), played), edit)
  const keep = (next: UpNextEdit<Video>) => setHeld({ videoId, edits: { ...edits, [chip]: next } })
  return {
    shown,
    pending: isPending,
    edited:
      current && edit && shown.length > 0
        ? {
            next: shown[0],
            list: {
              label: t('upNext.title'),
              items: [current, ...shown].map(fromCatalogVideo),
              removed: [...edit.removed],
            } satisfies KeptList,
          }
        : undefined,
    move: (from: number, to: number) => keep(moving(edit, shown, from, to)),
    remove: (index: number) => keep(removing(edit, shown, index)),
  }
}

/**
 * The list being played through (an agent's answer, a playlist, a channel)
 * as it was arranged by hand: rows dragged and taken away, never the one
 * playing. Once touched it is a list of its own ([edited]), kept under the
 * same name, so the next video and a speaker play it as it was left. The
 * arrangement belongs to the list opened ([queue.search]).
 */
export function useArrangedQueue(
  queue: { items: QueueItem[]; search: string; label: string; removed?: readonly string[] },
  currentId: string | undefined,
) {
  const [held, setHeld] = useState<{ search: string; edit?: UpNextEdit<QueueItem> }>({ search: queue.search })
  const edit = held.search === queue.search ? held.edit : undefined
  const items = arranged(queue.items, edit)
  const currentIndex = currentId ? items.findIndex((it) => it.id === currentId) : -1
  const keep = (next: UpNextEdit<QueueItem>) => setHeld({ search: queue.search, edit: next })
  return {
    items,
    currentIndex,
    next: currentIndex >= 0 ? items[currentIndex + 1] : undefined,
    edited:
      edit && items.length > 0
        ? ({ label: queue.label, items, removed: [...(queue.removed ?? []), ...edit.removed] } satisfies KeptList)
        : undefined,
    move: (from: number, to: number) => keep(moving(edit, items, from, to)),
    remove: (index: number) => {
      if (index !== currentIndex) keep(removing(edit, items, index))
    },
  }
}
