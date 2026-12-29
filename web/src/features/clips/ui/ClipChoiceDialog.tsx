import clsx from 'clsx'
import { Check, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Dialog } from '@/shared/ui/dialog'
import { useClipChoices, type ClipChoiceKind } from '../application/queries'
import { useChoiceName } from './use-choice-name'

const TITLE = { genres: 'clips.genresTitle', regions: 'clips.regionsTitle' } as const
const DETAIL = { genres: 'clips.genresDetail', regions: 'clips.regionsDetail' } as const

/** Ticks what clips are chosen from. Each is told to the server as it is pressed: there is nothing to confirm. */
export function ClipChoiceDialog({ kind, onClose }: { kind: ClipChoiceKind; onClose: () => void }) {
  const { t } = useTranslation()
  const name = useChoiceName(kind)
  const { choices = [], isError, toggle } = useClipChoices(kind)
  // Clips have to come from somewhere, while no genre ticked is every genre.
  const only = kind === 'regions' && choices.filter((c) => c.chosen).length === 1

  return (
    <Dialog label={t(TITLE[kind])} onClose={onClose}>
      <div className="flex items-center justify-between">
        <h2 className="text-lg font-medium">{t(TITLE[kind])}</h2>
        <button
          type="button"
          autoFocus
          aria-label={t('common.close')}
          onClick={onClose}
          className="-m-2 grid h-11 w-11 place-items-center rounded-full hover:bg-surface-hover"
        >
          <X size={22} />
        </button>
      </div>
      <p className="pt-2 pb-3 text-sm text-text-2">{t(DETAIL[kind])}</p>
      <div className="-mx-3 -mb-3 max-h-[55dvh] overflow-y-auto overscroll-contain">
        {isError && choices.length === 0 && <p className="px-3 py-4 text-sm">{t('clips.unreachable')}</p>}
        {choices.map(({ key, chosen }) => (
          <button
            key={key}
            type="button"
            role="checkbox"
            aria-checked={chosen}
            disabled={only && chosen}
            onClick={() => void toggle(key)}
            className="flex h-12 w-full items-center justify-between rounded-lg px-3 text-left transition-colors duration-150 ease-out enabled:hover:bg-surface-hover disabled:opacity-60"
          >
            {name(key)}
            <span
              className={clsx(
                'grid size-5.5 place-items-center rounded-md border-2',
                chosen ? 'border-invert-bg bg-invert-bg text-invert-text' : 'border-line-strong',
              )}
            >
              {chosen && <Check size={16} strokeWidth={3} />}
            </span>
          </button>
        ))}
      </div>
    </Dialog>
  )
}
