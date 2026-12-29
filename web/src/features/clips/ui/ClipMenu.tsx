import clsx from 'clsx'
import { Check, type LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'

/** Over a clip, opened by a button beside it; `className` says where. */
export function ClipMenu({ label, className, children }: { label: string; className: string; children: ReactNode }) {
  return (
    <div
      role="menu"
      aria-label={label}
      data-clip-menu
      className={clsx(
        'pointer-events-auto absolute z-20 max-h-[calc(100cqh-24px)] w-66 overflow-y-auto overscroll-contain',
        'rounded-xl border border-line bg-surface py-2 text-sm shadow-lg motion-safe:animate-[menu-in_150ms_ease-out]',
        className,
      )}
    >
      {children}
    </div>
  )
}

const ROW =
  'flex h-11 w-full items-center gap-3.5 px-4 text-left whitespace-nowrap transition-colors duration-150 ease-out hover:bg-surface-hover'

/** Opens something else; `detail` is what is chosen there now. */
export function MenuRow({
  icon: Icon,
  label,
  detail,
  onClick,
}: {
  icon: LucideIcon
  label: string
  detail?: string
  onClick: () => void
}) {
  return (
    <button type="button" role="menuitem" onClick={onClick} className={ROW}>
      <Icon size={22} className="shrink-0" />
      {label}
      <span className="ml-auto truncate text-[13px] text-text-2">{detail}</span>
    </button>
  )
}

/** One of several, ticked when it is the one. */
export function MenuChoice({ label, chosen, onClick }: { label: string; chosen: boolean; onClick: () => void }) {
  return (
    <button type="button" role="menuitemradio" aria-checked={chosen} onClick={onClick} className={ROW}>
      <Check size={22} className={clsx('shrink-0', !chosen && 'invisible')} />
      {label}
    </button>
  )
}

export function MenuGroup({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div role="group" aria-label={title} className="mt-2 border-t border-line pt-2">
      <h3 className="px-4 pt-1 pb-1.5 text-xs font-medium text-text-2">{title}</h3>
      {children}
    </div>
  )
}
