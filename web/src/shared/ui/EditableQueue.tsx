import clsx from 'clsx'
import { Menu, X } from 'lucide-react'
import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { hueFromId } from '@/shared/lib/hue'
import { edgeScrollStep, queueDropIndex, queueKeys } from '@/shared/lib/queue-drag'
import { PageLink } from '@/shared/ui/PageLink'
import { ThumbnailSurface } from '@/shared/ui/primitives'
import { useFormat } from '@/shared/lib/useFormat'

/** How near an edge a held row starts the page scrolling, and how fast at most per frame. */
const SCROLL_EDGE = 72
const SCROLL_STEP = 18

/** The handle's props: a held row is dragged by it, and moved a place by the arrow keys on it. */
export interface QueueHandle {
  onPointerDown: (e: PointerEvent<HTMLButtonElement>) => void
  onPointerMove: (e: PointerEvent<HTMLButtonElement>) => void
  onPointerUp: (e: PointerEvent<HTMLButtonElement>) => void
  onPointerCancel: (e: PointerEvent<HTMLButtonElement>) => void
  onKeyDown: (e: KeyboardEvent<HTMLButtonElement>) => void
}

interface Held {
  from: number
  /** The place the row would take if let go now. */
  to: number
  /** How far the row is drawn from its place, px. */
  offset: number
  rowPx: number
}

/** The nearest ancestor that scrolls, or the page. */
function scrollerOf(el: Element | null): HTMLElement | Window {
  for (let node = el?.parentElement; node; node = node.parentElement) {
    const { overflowY } = getComputedStyle(node)
    if ((overflowY === 'auto' || overflowY === 'scroll') && node.scrollHeight > node.clientHeight) return node
  }
  return window
}

const isPage = (s: HTMLElement | Window): s is Window => s === window
const scrollTopOf = (s: HTMLElement | Window) => (isPage(s) ? s.scrollY : s.scrollTop)

/**
 * The rows of a queue somebody can rearrange: each dragged by its handle, the
 * page scrolling under a row held near its edge, and the row's place told to
 * [onMove] when it is let go. The speaker's queue and up next are both this,
 * as on the phone.
 */
export function EditableQueue<T>({
  items,
  idOf,
  label,
  onMove,
  children: row,
}: {
  items: readonly T[]
  idOf: (item: T) => string
  label: string
  onMove: (from: number, to: number) => void
  children: (item: T, index: number, handle: QueueHandle) => React.ReactNode
}) {
  const [held, setHeld] = useState<Held | null>(null)
  const start = useRef({ y: 0, scroll: 0, pointerY: 0, scroller: window as HTMLElement | Window })
  const heldRef = useRef(held)
  heldRef.current = held
  const size = useRef(items.length)
  size.current = items.length

  const follow = useRef((pointerY: number) => {
    const s = start.current
    s.pointerY = pointerY
    setHeld((h) => {
      if (!h) return h
      const offset = pointerY - s.y + (scrollTopOf(s.scroller) - s.scroll)
      return { ...h, offset, to: queueDropIndex(h.from, offset, h.rowPx, size.current) }
    })
  }).current

  // The page moves under a pointer that has not: the row keeps up. Started
  // once per hold; the loop reads the hold through refs.
  const holding = held !== null
  useEffect(() => {
    if (!holding) return
    let frame = 0
    const tick = () => {
      const s = start.current
      const box = isPage(s.scroller) ? { top: 0, bottom: window.innerHeight } : s.scroller.getBoundingClientRect()
      const top = box.top
      const bottom = box.bottom
      const step = edgeScrollStep(s.pointerY, top, bottom, SCROLL_EDGE, SCROLL_STEP)
      if (step !== 0) {
        s.scroller.scrollBy(0, step)
        follow(s.pointerY)
      }
      frame = requestAnimationFrame(tick)
    }
    frame = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(frame)
  }, [holding, follow])

  const handleFor = (index: number): QueueHandle => ({
    onPointerDown: (e) => {
      if (e.button !== 0) return
      e.preventDefault()
      e.currentTarget.setPointerCapture(e.pointerId)
      const rowEl = e.currentTarget.closest('li')
      const scroller = scrollerOf(rowEl)
      start.current = { y: e.clientY, scroll: scrollTopOf(scroller), pointerY: e.clientY, scroller }
      setHeld({ from: index, to: index, offset: 0, rowPx: rowEl?.getBoundingClientRect().height ?? 0 })
    },
    onPointerMove: (e) => {
      if (heldRef.current) follow(e.clientY)
    },
    onPointerUp: () => {
      const h = heldRef.current
      setHeld(null)
      if (h && h.to !== h.from) onMove(h.from, h.to)
    },
    onPointerCancel: () => setHeld(null),
    onKeyDown: (e) => {
      const to = e.key === 'ArrowUp' ? index - 1 : e.key === 'ArrowDown' ? index + 1 : -1
      if (to < 0 || to >= items.length) return
      e.preventDefault()
      onMove(index, to)
    },
  })

  const keys = queueKeys(items, idOf)
  return (
    <ol aria-label={label} className="flex flex-col">
      {items.map((item, index) => {
        const isHeld = held?.from === index
        // The rows between where the held one was and where it would go make
        // room for it, a row each.
        const shift = !held || isHeld
          ? 0
          : held.from < index && index <= held.to
            ? -held.rowPx
            : held.to <= index && index < held.from
              ? held.rowPx
              : 0
        return (
          <li
            key={keys[index]}
            style={{ transform: `translateY(${isHeld ? held.offset : shift}px)` }}
            className={clsx(
              'relative rounded-xl',
              isHeld ? 'z-10 bg-surface shadow-lg' : held && 'transition-transform duration-150 ease-out',
            )}
          >
            {row(item, index, handleFor(index))}
          </li>
        )
      })}
    </ol>
  )
}

/** What a row of a queue says, whichever queue it is in. */
export interface QueueRowFacts {
  id: string
  title: string
  /** The channel, or what is said in its place (the song playing now). */
  subtitle: string
  /** The channel's name over a thumbnail that failed. */
  channelName: string
  thumbnailUrl: string
  /** Zero draws no length. */
  durationSeconds: number
  viewCount: number
  /** ISO date, or '' when not known. */
  publishedAt: string
  current: boolean
  isNew: boolean
}

/**
 * A row of a queue: handle, picture with its length, title, channel, views
 * and age, and the X that takes it away. Opened by a link ([to]) or a press
 * ([onOpen]); neither is the row playing. No [onRemove] draws the X disabled
 * (the speaker's last song cannot be taken away).
 */
export function QueueVideoRow({
  facts,
  handle,
  to,
  onOpen,
  onRemove,
}: {
  facts: QueueRowFacts
  handle: QueueHandle
  to?: string
  onOpen?: () => void
  onRemove?: () => void
}) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const meta = [
    facts.viewCount > 0 ? fmt.views(facts.viewCount) : null,
    facts.publishedAt ? fmt.relative(facts.publishedAt) : null,
  ]
    .filter(Boolean)
    .join(' • ')
  const body = (
    <>
      <div className="w-[120px] shrink-0">
        <ThumbnailSurface
          hue={hueFromId(facts.id)}
          src={facts.thumbnailUrl || undefined}
          alt={facts.title}
          channelName={facts.channelName}
          rounded="rounded-lg"
        >
          {facts.durationSeconds > 0 && (
            <span className="absolute right-1 bottom-1 rounded bg-badge px-1 text-[11px] font-medium tabular-nums">
              {fmt.duration(facts.durationSeconds)}
            </span>
          )}
          {/* "New" is recently ingested, not recently published. */}
          {facts.isNew && (
            <span className="absolute bottom-1 left-1 rounded bg-badge px-1 text-[11px] font-medium">
              {t('more.newBadgeShort')}
            </span>
          )}
        </ThumbnailSurface>
      </div>
      {/* One height for every row, the picture's, so a drag counts places by it. */}
      <span className="flex h-[67.5px] min-w-0 flex-1 flex-col">
        <span className={clsx('clamp-2 text-[13px] leading-[17px]', facts.current ? 'font-semibold' : 'font-medium')}>
          {facts.title}
        </span>
        <span className="truncate text-xs leading-4 text-text-2">{facts.subtitle}</span>
        {meta && <span className="truncate text-xs leading-4 text-text-2">{meta}</span>}
      </span>
    </>
  )
  const open = 'flex min-w-0 flex-1 gap-2 rounded-xl p-1 text-left transition-colors duration-150 ease-out'
  return (
    <div className="flex items-center">
      <button
        type="button"
        aria-label={t('queue.reorder', { title: facts.title })}
        {...handle}
        style={{ touchAction: 'none' }}
        className="grid h-12 w-9 shrink-0 cursor-grab place-items-center rounded-full text-text-2 hover:bg-surface-hover active:cursor-grabbing"
      >
        <Menu size={18} />
      </button>
      {to ? (
        <PageLink to={to} onClick={onOpen} className={clsx(open, 'hover:bg-surface-hover')}>
          {body}
        </PageLink>
      ) : (
        <button
          type="button"
          aria-label={facts.current ? undefined : t('queue.play', { title: facts.title })}
          aria-current={facts.current ? 'true' : undefined}
          disabled={!onOpen}
          onClick={onOpen}
          className={clsx(open, onOpen && 'hover:bg-surface-hover')}
        >
          {body}
        </button>
      )}
      <button
        type="button"
        aria-label={t('queue.remove', { title: facts.title })}
        disabled={!onRemove}
        onClick={onRemove}
        className="grid size-10 shrink-0 place-items-center rounded-full text-text-2 hover:bg-surface-hover disabled:opacity-30"
      >
        <X size={18} />
      </button>
    </div>
  )
}
