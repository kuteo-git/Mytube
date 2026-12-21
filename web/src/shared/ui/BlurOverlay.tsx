import clsx from 'clsx'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'

/** How long the overlay takes to fade in or out. */
const FADE_MS = 200

/**
 * A column over everything else on the screen, the page under it still seen
 * but blurred: the agent's conversation, and a film's page on a computer.
 * Over the corner window too, so nothing floats over what is being read.
 *
 * The content sits in a grey box, the surface a card wears when pointed at,
 * with the same room above it as below. Nothing in it closes it: a press on
 * the blur around the box does, and Escape.
 *
 * Fades in and out; its children stay drawn while it fades out, so a caller
 * whose content is gone once closed keeps the last of it. `keep` leaves what
 * it holds mounted, unseen, once it has been opened: a conversation still
 * being answered is not ended by closing it. One width for both, a film's
 * page's. `scrolls` is a film's page: the box itself scrolls, its bar hidden;
 * the conversation scrolls its own list inside a fixed column.
 */
export function BlurOverlay({
  open,
  onClose,
  label,
  keep = false,
  scrolls = false,
  children,
}: {
  open: boolean
  onClose: () => void
  label: string
  keep?: boolean
  scrolls?: boolean
  children: ReactNode
}) {
  const ground = useRef<HTMLDivElement>(null)
  const [present, setPresent] = useState(open)
  const [opened, setOpened] = useState(open)
  const [shown, setShown] = useState(false)
  if (open && !present) setPresent(true)
  if (open && !opened) setOpened(true)

  useEffect(() => {
    if (!present) return
    if (open) {
      // A frame drawn at 0 first, or there is nothing to fade from.
      const frame = requestAnimationFrame(() => setShown(true))
      return () => cancelAnimationFrame(frame)
    }
    setShown(false)
    const gone = setTimeout(() => setPresent(false), FADE_MS)
    return () => clearTimeout(gone)
  }, [open, present])

  useEffect(() => {
    if (!open) return
    const onKeyDown = (event: KeyboardEvent) => {
      // A dialog opened inside it (a film's Delete, Save) answers its own Escape.
      if (event.key === 'Escape' && !ground.current?.querySelector('[role="dialog"]')) onClose()
    }
    // Heard while capturing, before the inner dialog's own listener has taken
    // it away: read after, the dialog was gone and the film closed with it.
    window.addEventListener('keydown', onKeyDown, true)
    return () => window.removeEventListener('keydown', onKeyDown, true)
  }, [open, onClose])

  if (!present && !(keep && opened)) return null
  return createPortal(
    <div
      ref={ground}
      role="dialog"
      aria-modal="true"
      aria-label={label}
      aria-hidden={!present || undefined}
      // Read by index.css: a video under it is kept where a blur can see it.
      data-blurs-video={present || undefined}
      onClick={(event) => {
        if (event.target === event.currentTarget) onClose()
      }}
      style={{ transitionDuration: `${FADE_MS}ms` }}
      className={clsx(
        'fixed inset-0 z-[65] flex justify-center bg-bg/70 px-4 backdrop-blur-xl transition-opacity ease-out',
        'pt-[max(1.5rem,env(safe-area-inset-top))] pb-[max(1.5rem,env(safe-area-inset-bottom))]',
        shown ? 'opacity-100' : 'pointer-events-none opacity-0',
        !present && 'invisible',
      )}
    >
      <div
        className={clsx(
          'w-full max-w-[920px] rounded-2xl bg-surface shadow-2xl',
          scrolls
            ? 'no-scrollbar overflow-x-hidden overflow-y-auto overscroll-contain'
            : 'flex flex-col overflow-hidden',
        )}
      >
        {children}
      </div>
    </div>,
    document.body,
  )
}
