/*
 * A queue rearranged by dragging a row by its handle: the speaker's queue and
 * up next. Rows are all one height (`QueueVideoRow`), so a height is enough to
 * count places by. The same rules as the phone's `QueueDrag`.
 */

/** Where a row held [offset] px from its place belongs: more than half a row is the next place. */
export function queueDropIndex(from: number, offset: number, rowPx: number, size: number): number {
  if (rowPx <= 0 || size <= 0) return from
  return Math.min(size - 1, Math.max(0, from + Math.round(offset / rowPx)))
}

/**
 * How far to scroll this frame while a row is held with the pointer at [y]:
 * nothing until it is within [edge] of the viewport's top or bottom, then
 * faster the further in, up to [most].
 */
export function edgeScrollStep(y: number, top: number, bottom: number, edge: number, most: number): number {
  const intoTop = top + edge - y
  const intoBottom = y - (bottom - edge)
  if (intoTop > 0) return -most * Math.min(1, intoTop / edge)
  if (intoBottom > 0) return most * Math.min(1, intoBottom / edge)
  return 0
}

export function moved<T>(list: readonly T[], from: number, to: number): T[] {
  const out = [...list]
  const [item] = out.splice(from, 1)
  out.splice(to, 0, item)
  return out
}

/**
 * Keys that stay with a row as it moves: never its index, or the held row
 * would be a new row at every place. The same video twice is told apart by
 * which time it is.
 */
export function queueKeys<T>(list: readonly T[], id: (item: T) => string): string[] {
  const seen = new Map<string, number>()
  return list.map((item) => {
    const video = id(item)
    const n = seen.get(video) ?? 0
    seen.set(video, n + 1)
    return `${video}#${n}`
  })
}
