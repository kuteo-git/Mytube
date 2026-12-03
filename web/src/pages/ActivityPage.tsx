import { AlertTriangle, RefreshCw } from 'lucide-react'
import {
  useClearScans,
  useRefreshTopics,
  useScanStatus,
  useScans,
} from '@/features/catalog/application/queries'
import { ShowMore } from '@/features/catalog/ui/ShowMore'
import type { ScanStatus } from '@/features/catalog/infrastructure/catalogRepository'

import { useToast } from '@/shared/ui/toast'
import { useFormat } from '@/shared/lib/useFormat'
import { useTranslation } from 'react-i18next'
import { PageHeading } from '@/shared/ui/PageHeading'
import { SettingsBackButton } from '@/features/settings/ui/SettingsBackButton'

/**
 * What the scanner has been doing, and what went wrong doing it.
 *
 * Its failures name the source that could not be read, which answers the only
 * two questions worth asking when something is missing — "did it try?" and
 * "what did it say?".
 *
 * Scans are a history rather than a single reading. The scanner used to keep
 * only its last result, in memory, so this page could say how the most recent
 * pass went and nothing else — not even that, across a restart. The question
 * people bring here spans days: a channel has stopped producing new videos, and
 * the first thing worth knowing is whether the scan has been running at all.
 *
 * This is not a log viewer. The four services log to stdout and that stays the
 * place to look for anything underneath the scanner.
 */
export function ActivityPage() {
  const { t } = useTranslation()
  const refresh = useRefreshTopics()
  const clearScans = useClearScans()
  const toast = useToast()
  const { data: scanStatus } = useScanStatus()
  const scanning = scanStatus?.running ?? false

  const handleClearScans = () => {
    clearScans.mutate(undefined, {
      onSuccess: () => toast(t('pages.activity.historyCleared')),
    })
  }

  return (
    <div className="mx-auto max-w-4xl px-4 py-6 min-[700px]:px-6">
      <SettingsBackButton />
      <PageHeading spacer={false}>{t('nav.activity')}</PageHeading>

      <ScanHistory
        refreshing={scanning || refresh.isPending}
        onRefresh={() => refresh.mutate()}
        onClearAll={handleClearScans}
      />
    </div>
  )
}

function ScanHistory({
  refreshing,
  onRefresh,
  onClearAll,
}: {
  refreshing: boolean
  onRefresh: () => void
  onClearAll: () => void
}) {
  const { t } = useTranslation()
  const { data, fetchNextPage, hasNextPage, isFetchingNextPage, isPending } = useScans()
  const scans = data?.pages.flatMap((page) => page.scans) ?? []
  const total = data?.pages[0]?.total ?? 0

  return (
    <section className="mt-6">
      <div className="flex items-center justify-between gap-3">
        <h2 className="text-lg font-medium">{t('ui.scans')}</h2>
        <div className="flex items-center gap-2">
          {scans.length > 0 && (
            <button
              type="button"
              onClick={onClearAll}
              className="rounded-full bg-surface px-4 py-2 text-sm font-medium transition-colors duration-150 ease-out hover:bg-surface-hover"
            >
              {t('more.clearAll')}
            </button>
          )}
          <button
            type="button"
            onClick={onRefresh}
            disabled={refreshing}
            className="flex items-center gap-2 rounded-full bg-surface px-4 py-2 text-sm font-medium transition-colors duration-150 ease-out hover:bg-surface-hover disabled:opacity-60"
          >
            <RefreshCw size={16} className={refreshing ? 'animate-spin' : undefined} />
            {refreshing ? t('ui.scanning') : t('pages.activity.scanNow')}
          </button>
        </div>
      </div>

      {isPending && <p className="mt-3 text-sm text-text-2">{t('common.loading')}</p>}

      {!isPending && scans.length === 0 && (
        <p className="mt-3 text-sm text-text-2">{t('pages.activity.neverScanned')}</p>
      )}

      {scans.length > 0 && (
        <>
          <ul className="mt-3 space-y-2">
            {scans.map((scan) => (
              <ScanRow key={scan.startedAt} scan={scan} />
            ))}
          </ul>
          <ShowMore
            remaining={hasNextPage ? total - scans.length : 0}
            busy={isFetchingNextPage}
            onClick={() => void fetchNextPage()}
          />
        </>
      )}
    </section>
  )
}

function ScanRow({ scan }: { scan: ScanStatus }) {
  const { t } = useTranslation()
  const fmt = useFormat()
  return (
    <li className="rounded-xl bg-surface p-4 text-sm">
      <p className="text-text-2">
        {fmt.relative(scan.startedAt)} · {Math.round(scan.durationMs / 1000)}s ·{' '}
        {t('more.scanLine', {
          sources: scan.sourcesScanned,
          seen: scan.videosSeen,
          added: scan.videosAdded,
        })}
      </p>
      {scan.sourcesFailed > 0 && (
        <ul className="mt-3 space-y-1.5">
          {scan.errors.map((message) => (
            <li key={message} className="flex gap-2 text-amber-400">
              <AlertTriangle size={16} className="mt-0.5 shrink-0" />
              <span className="break-words">{message}</span>
            </li>
          ))}
        </ul>
      )}
    </li>
  )
}
