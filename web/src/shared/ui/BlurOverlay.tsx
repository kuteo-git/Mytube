import clsx from 'clsx'
import { useEffect, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'

/** How long the overlay takes to fade in or out. */
const FADE_MS = 200

/**
 * A column over everything else on the screen, the page under it still seen
 * but blurred: the agent's conversation and the speaker's remote. Over the
 * corner window and the speaker's bar too, so nothing floats over what is
 * being read.
 *
 * The content sits in a grey box, the surface a card wears when pointed at,
 * with the same room above it as below. Nothing in it closes it: a press on
 * the blur around the box does, and Escape.
 *
 * Fades in and out; its children stay drawn while it fades out, so a caller
 * whose content is gone once closed keeps the last of it. `keep` leaves what
 * it holds mounted, unseen, once it has been opened: a conversation still
 * being answered is not ended by closing it.
 */
export function BlurOverlay({
  open,
  onClose,
  label,
  keep = false,
  children,
}: {
  open: boolean
  onClose: () => void
  label: string
  keep?: boolean
  children: ReactNode
}) {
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
      if (event.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [open, onClose])

  if (!present && !(keep && opened)) return null
  return createPortal(
    <div
      role="dialog"
      aria-modal="true"
      aria-label={label}
      aria-hidden={!present || undefined}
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
      <div className="flex w-full max-w-xl flex-col overflow-hidden rounded-2xl bg-surface shadow-2xl">
        {children}
      </div>
    </div>,
    document.body,
  )
}
