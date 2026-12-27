import { Globe, Loader2, Triangle } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'

import { useChart, useOpenExternal } from '@/features/catalog/application/queries'
import { CHART_LABEL, REGION_LABEL } from '@/features/catalog/application/chart-labels'
import { useChartRegion } from '@/features/catalog/application/chart-region'
import {
  CHART_KINDS,
  rankMove,
  type Chart,
  CHART_REGIONS,
  type ChartEntry,
  type ChartKind,
  type ChartRegion,
  type RankMove,
} from '@/features/catalog/domain/chart'
import { chartQueueSearch, openedAt } from '@/features/watch/application/queue'
import { hueFromId } from '@/shared/lib/hue'
import { useFormat } from '@/shared/lib/useFormat'
import { PageHeading } from '@/shared/ui/PageHeading'
import { Pill, ThumbnailSurface } from '@/shared/ui/primitives'

/**
 * YouTube's music charts: top videos, the day's videos and top songs, for
 * Vietnam or everyone.
 *
 * Laid out as the phone's Charts page is: the charts as chips, the country as
 * one button beside the heading, rows ranked with how far each moved. A row is
 * YouTube's rather than the library's, so opening one writes it to the
 * catalogue first, then plays it with the rest of its chart as the queue.
 */
export function ChartsPage() {
  const { t } = useTranslation()
  const [region, setRegion] = useChartRegion()
  const [kind, setKind] = useState<ChartKind>('top-videos')

  return (
    <div className="px-4 pb-16 min-[700px]:px-6">
      <PageHeading>{t('nav.charts')}</PageHeading>

      {/* The country on the charts' own row: on a phone the back bar carries
          the page's name, and a row for the button alone was a row of nothing. */}
      <div className="flex items-center gap-3 py-3">
        <div role="tablist" className="flex min-w-0 flex-1 gap-3 overflow-x-auto no-scrollbar">
          {CHART_KINDS.map((k) => (
            <Pill key={k} role="tab" aria-selected={k === kind} active={k === kind} onClick={() => setKind(k)}>
              {t(CHART_LABEL[k])}
            </Pill>
          ))}
        </div>
        <RegionMenu region={region} onSelect={setRegion} />
      </div>

      <ChartList kind={kind} region={region} />
    </div>
  )
}

/** The country in use; a press opens the others, as the phone's pill does. */
function RegionMenu({ region, onSelect }: { region: ChartRegion; onSelect: (region: ChartRegion) => void }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    const close = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('click', close)
    return () => document.removeEventListener('click', close)
  }, [open])

  return (
    <div className="relative shrink-0" ref={ref}>
      <Pill aria-label={t('charts.region')} aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
        <Globe size={16} />
        {t(REGION_LABEL[region])}
      </Pill>
      {open && (
        <ul role="menu" className="absolute right-0 top-11 z-40 min-w-40 overflow-hidden rounded-lg bg-surface py-1 text-sm shadow-lg ring-1 ring-line">
          {CHART_REGIONS.filter((r) => r !== region).map((r) => (
            <li key={r}>
              <button
                type="button"
                role="menuitem"
                onClick={() => {
                  onSelect(r)
                  setOpen(false)
                }}
                className="w-full px-4 py-2.5 text-left transition-colors duration-150 ease-out hover:bg-surface-hover"
              >
                {t(REGION_LABEL[r])}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

function ChartList({ kind, region }: { kind: ChartKind; region: Chart['region'] }) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const navigate = useNavigate()
  const open = useOpenExternal()
  const { data, isPending, isError } = useChart(kind, region)

  if (isPending) return (
    <ChartSkeleton />
  )
  if (isError) return (
    <p className="py-16 text-center text-text-2">{t('charts.couldNotLoad')}</p>
  )

  const play = (entry: ChartEntry) =>
    open.mutate(entry.video.sourceUrl, {
      onSuccess: (videoId) => navigate(`/watch/${videoId}${openedAt(chartQueueSearch(kind, region), videoId)}`),
    })
  const opening = open.isPending ? open.variables : ''

  return (
    <>
      <div className="flex items-center justify-between gap-4 py-2">
        <p className="text-sm text-text-2">{t('charts.updated', { ago: fmt.relative(data.checkedAt) })}</p>
        {data.entries.length > 0 && (
          <button
            type="button"
            disabled={open.isPending}
            onClick={() => play(data.entries[0])}
            className="rounded-full bg-brand px-4 py-2 text-sm font-medium text-white transition-colors duration-150 ease-out disabled:opacity-60"
          >
            {t('charts.playAll')}
          </button>
        )}
      </div>
      {open.isError && <p className="py-2 text-sm text-brand">{t('card.couldNotOpen')}</p>}

      <ol className="flex flex-col gap-2">
        {data.entries.map((entry) => (
          <li key={entry.video.id}>
            <ChartRow
              entry={entry}
              move={rankMove(entry.rank, entry.previousRank, data.hasPrevious)}
              opening={opening === entry.video.sourceUrl}
              disabled={open.isPending}
              onOpen={() => play(entry)}
            />
          </li>
        ))}
      </ol>
    </>
  )
}

function ChartRow({
  entry,
  move,
  opening,
  disabled,
  onOpen,
}: {
  entry: ChartEntry
  move: RankMove
  opening: boolean
  disabled: boolean
  onOpen: () => void
}) {
  const fmt = useFormat()
  const { video } = entry
  return (
    <button
      type="button"
      disabled={disabled}
      onClick={onOpen}
      className="flex w-full items-center gap-3 rounded-xl p-1 text-left transition-colors duration-150 ease-out hover:bg-surface-hover"
    >
      <div className="flex w-10 shrink-0 flex-col items-center gap-0.5">
        <span className="text-lg font-bold tabular-nums">{entry.rank}</span>
        <MoveMark move={move} />
      </div>
      <div className="w-32 shrink-0 min-[700px]:w-48">
        <ThumbnailSurface hue={hueFromId(video.id)} src={video.thumbnailUrl} alt={video.title} channelName={video.channelName}>
          {video.durationSeconds > 0 && (
            <span className="absolute right-1.5 bottom-1.5 rounded bg-badge px-1 py-0.5 text-xs font-medium tabular-nums">
              {fmt.duration(video.durationSeconds)}
            </span>
          )}
          {opening && (
            <span className="absolute inset-0 grid place-items-center bg-black/55">
              <Loader2 size={20} className="animate-spin" />
            </span>
          )}
        </ThumbnailSurface>
      </div>
      <div className="min-w-0 flex-1">
        <h3 className="clamp-2 text-sm leading-5 font-medium">{video.title}</h3>
        {video.channelName && <p className="mt-1 truncate text-xs text-text-2">{video.channelName}</p>}
      </div>
    </button>
  )
}

/** The phone's marks: a green triangle up, a red one down, a dash held, NEW in the link colour. */
function MoveMark({ move }: { move: RankMove }) {
  const { t } = useTranslation()
  switch (move.kind) {
    case 'up':
      return (
        <span className="flex items-center gap-0.5 text-xs text-[#2ba640]" aria-label={t('charts.up', { places: move.places })}>
          <Triangle size={8} fill="currentColor" aria-hidden />
          <span aria-hidden>{move.places}</span>
        </span>
      )
    case 'down':
      return (
        <span className="flex items-center gap-0.5 text-xs text-brand" aria-label={t('charts.down', { places: move.places })}>
          <Triangle size={8} fill="currentColor" className="rotate-180" aria-hidden />
          <span aria-hidden>{move.places}</span>
        </span>
      )
    case 'same':
      return (
        <span className="text-xs text-text-2" aria-label={t('charts.same')}>
          <span aria-hidden>–</span>
        </span>
      )
    case 'new':
      return (
        <span className="text-[10px] font-bold text-link">{t('charts.new')}</span>
      )
    case 'untracked':
      return null
  }
}

function ChartSkeleton() {
  return (
    <div className="flex animate-pulse flex-col gap-2 pt-12">
      {Array.from({ length: 8 }, (_, i) => (
        <div key={i} className="flex items-center gap-3 p-1">
          <div className="h-5 w-10 shrink-0 rounded bg-surface" />
          <div className="aspect-video w-32 shrink-0 rounded-xl bg-surface min-[700px]:w-48" />
          <div className="flex-1 space-y-2">
            <div className="h-4 w-full rounded bg-surface" />
            <div className="h-3 w-2/3 rounded bg-surface" />
          </div>
        </div>
      ))}
    </div>
  )
}
