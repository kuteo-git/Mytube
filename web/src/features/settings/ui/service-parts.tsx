import clsx from 'clsx'
import type { InputHTMLAttributes, ReactNode, TextareaHTMLAttributes } from 'react'
import { useId } from 'react'
import { useTranslation } from 'react-i18next'

import type { Health, ServiceFailure } from '@/features/settings/domain/agent-services'
import { useFailureWords } from '@/features/settings/ui/service-words'
import { useFormat } from '@/shared/lib/useFormat'

/** What the household's services and its Home Assistant are drawn with. */

const FIELD = 'block w-full min-w-0 rounded-lg bg-surface-input px-3 py-2 text-sm field'

export function Field({
  label,
  hint,
  mono = false,
  beside,
  ...input
}: {
  label: string
  hint?: string
  mono?: boolean
  /** A button on the label's own line, at its end. */
  beside?: ReactNode
} & (({ rows: number } & TextareaHTMLAttributes<HTMLTextAreaElement>) | ({ rows?: undefined } & InputHTMLAttributes<HTMLInputElement>))) {
  const id = useId()
  const shared = {
    id,
    'aria-describedby': hint ? `${id}-hint` : undefined,
    className: clsx(FIELD, mono && 'font-mono text-[13px]', 'read-only:text-text-2'),
    ...(mono && { spellCheck: false, autoComplete: 'off', autoCapitalize: 'off' }),
  }
  return (
    <div>
      <div className={clsx('flex items-center justify-between gap-3', beside ? 'min-h-11' : 'mb-1.5')}>
        <label htmlFor={id} className="text-sm text-text-2">
          {label}
        </label>
        {beside}
      </div>
      {input.rows ? (
        <textarea {...(input as TextareaHTMLAttributes<HTMLTextAreaElement>)} {...shared} />
      ) : (
        <input {...(input as InputHTMLAttributes<HTMLInputElement>)} {...shared} />
      )}
      {hint && (
        <p id={`${id}-hint`} className="mt-1 text-xs text-text-2">
          {hint}
        </p>
      )}
    </div>
  )
}

const DOTS: Record<Health, string> = {
  good: 'bg-green-400',
  failing: 'bg-red-400',
  off: 'bg-line-strong',
  unknown: 'bg-line-strong',
}

export function Dot({ health }: { health: Health }) {
  return <span aria-hidden="true" className={clsx('h-2 w-2 shrink-0 rounded-full', DOTS[health])} />
}

/** A dot and how it stands: "Connected · 2 minutes ago". */
export function HealthLine({
  health,
  failure,
  checkedAt,
  checking,
  name,
}: {
  health: Health
  failure: ServiceFailure | null
  checkedAt: string
  checking: boolean
  /** Whose state it is, where the line stands alone. */
  name?: string
}) {
  const { t } = useTranslation()
  const { relative } = useFormat()
  const { short } = useFailureWords()
  const words =
    health === 'off'
      ? t('agentServices.off')
      : health === 'unknown'
        ? t(checking ? 'agentServices.checking' : 'agentServices.unknown')
        : health === 'failing' && failure
          ? short(failure)
          : t('agentServices.good')
  const when = !name && checkedAt && (health === 'good' || health === 'failing') ? relative(checkedAt) : ''
  return (
    <span className={clsx('mt-1 flex items-center gap-1.5 text-xs', health === 'failing' ? 'text-red-300' : 'text-text-2')}>
      <Dot health={health} />
      <span className="min-w-0 truncate">{[name, words, when].filter(Boolean).join(' · ')}</span>
    </span>
  )
}

export function Spinner({ size = 15 }: { size?: number }) {
  return (
    <span
      aria-hidden="true"
      className="inline-block shrink-0 animate-spin rounded-full border-2 border-line-strong border-t-text"
      style={{ width: size, height: size }}
    />
  )
}

/** A button that turns to a spinner and says what it is doing while it does. */
export function ActionButton({
  label,
  busyLabel,
  busy = false,
  tone = 'quiet',
  icon,
  small = false,
  ...button
}: {
  label: string
  busyLabel?: string
  busy?: boolean
  tone?: 'quiet' | 'main' | 'danger'
  icon?: ReactNode
  small?: boolean
  disabled?: boolean
  onClick: () => void
}) {
  return (
    <button
      type="button"
      {...button}
      aria-busy={busy}
      className={clsx(
        'inline-flex shrink-0 items-center gap-2 rounded-lg font-medium transition-colors duration-150 ease-out disabled:cursor-not-allowed',
        small ? 'h-9 px-3 text-[13px]' : 'h-11 px-5 text-sm',
        tone === 'main' ? 'bg-invert-bg text-invert-text hover:opacity-90' : 'bg-surface-hover hover:bg-white/15',
        tone === 'danger' && 'text-red-300',
        !busy && 'disabled:opacity-50',
      )}
    >
      {busy ? <Spinner /> : icon}
      {busy && busyLabel ? busyLabel : label}
    </button>
  )
}

/** A switch with no label beside it, for a row or a bar that already has one. */
export function BareSwitch({
  label,
  on,
  disabled = false,
  onChange,
}: {
  label: string
  on: boolean
  disabled?: boolean
  onChange: (next: boolean) => void
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={on}
      aria-label={label}
      disabled={disabled}
      onClick={() => onChange(!on)}
      className="grid h-11 w-14 shrink-0 place-items-center disabled:cursor-not-allowed disabled:opacity-40"
    >
      <span
        className={clsx(
          'relative h-6 w-11 rounded-full transition-colors duration-150 ease-out',
          on ? 'bg-brand' : 'bg-line-strong',
        )}
      >
        <span
          className={clsx(
            'absolute left-0 top-1 h-4 w-4 rounded-full bg-white transition-transform duration-150 ease-out',
            on ? 'translate-x-6' : 'translate-x-1',
          )}
        />
      </span>
    </button>
  )
}

export function Problem({ children }: { children: ReactNode }) {
  return (
    <p role="alert" className="rounded-lg bg-red-400/15 px-3 py-2.5 text-sm text-red-300 [overflow-wrap:anywhere]">
      {children}
    </p>
  )
}
