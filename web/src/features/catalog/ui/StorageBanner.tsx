import { Info, X } from 'lucide-react'
import { useState } from 'react'
import {} from 'react-router-dom'
import { formatBytes } from '@/shared/lib/format'
import { useTranslation } from 'react-i18next'
import { PageLink } from '@/shared/ui/PageLink'

/**
 * Dismissible alert banner. On youtube.com this slot carries billing notices;
 * here it surfaces the constraint that actually matters for this project —
 * a cache that no longer fits its budget (CLAUDE.md, "Eviction").
 */
export function StorageBanner({
  usedBytes,
  budgetBytes,
}: {
  usedBytes: number
  budgetBytes: number
}) {
  const { t } = useTranslation()
  const [dismissed, setDismissed] = useState(false)
  if (dismissed) return null

  const ratio = usedBytes / budgetBytes
  // The sweep keeps a full cache between nine tenths and all of its budget, so
  // only past it is there anything to say: what is left may not be removed.
  if (ratio <= 1.05) return null

  return (
    <div className="flex items-start gap-3 py-3">
      <Info size={20} className="mt-0.5 shrink-0 text-text-2" />
      <div className="flex-1">
        <p className="text-sm">
          {t('storagePage.bannerFull', {
            percent: Math.round(ratio * 100),
            used: formatBytes(usedBytes),
            budget: formatBytes(budgetBytes),
          })}
        </p>
        <PageLink
          to="/settings/storage"
          className="mt-2 inline-block text-sm font-medium text-link hover:underline"
        >
          {t('storagePage.manage')}
        </PageLink>
      </div>
      <button
        type="button"
        aria-label={t('ui.dismiss')}
        onClick={() => setDismissed(true)}
        className="grid h-9 w-9 shrink-0 place-items-center rounded-full hover:bg-surface-hover"
      >
        <X size={20} />
      </button>
    </div>
  )
}
