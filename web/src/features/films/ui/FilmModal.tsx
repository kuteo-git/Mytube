import clsx from 'clsx'
import { Check, Play, X } from 'lucide-react'
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useParams } from 'react-router-dom'

import { useFilmPage, useSetFilmWatched } from '@/features/films/application/queries'
import { isFilmId, type FilmEpisode, type FilmId, type FilmPage, type FilmSeason } from '@/features/films/domain/film'
import { FilmActions } from '@/features/films/ui/FilmActions'
import { FilmFacts } from '@/features/films/ui/FilmFacts'
import { filmLength } from '@/features/films/ui/text'
import { usePlayer } from '@/features/watch/application/player-context'
import { BOTTOM_NAV_HEIGHT } from '@/features/watch/application/player-geometry'
import { mediaURL } from '@/shared/lib/media'
import { BlurOverlay } from '@/shared/ui/BlurOverlay'
import { navigateBack, navigateWithTransition } from '@/shared/ui/PageLink'
import { ScrollRow } from '@/shared/ui/ScrollRow'

/**
 * The film named by the route's `:filmId`, over the page the route draws
 * (Films, or a shelf's page), kept while its overlay fades out. Closing goes
 * back, or to `closeTo` when there is nothing to go back to.
 */
export function FilmOverlay({ closeTo }: { closeTo: string }) {
  const { filmId = '' } = useParams()
  const navigate = useNavigate()
  const close = useCallback(() => navigateBack(navigate, closeTo), [navigate, closeTo])
  const open = isFilmId(filmId)
  const [shown, setShown] = useState<FilmId | null>(open ? filmId : null)
  if (open && filmId !== shown) setShown(filmId)
  return shown ? <FilmModal key={shown} id={shown} open={open} onClose={close} /> : null
}

/**
 * A film opened from Films or a shelf's page, backed by its route
 * (`/films/:id`, `/films/shelf/:key/:id`), so Back closes it and a pasted link
 * opens it over the same page.
 *
 * On a computer it is the agent's overlay: the browse page blurred under a
 * grey box that scrolls, fading in and out, closed by a press on the blur
 * beside it or Escape, with no X. `open` false fades out the film last shown.
 *
 * On a phone it is a page between the bars, under the watch layer: the watch
 * screen there is a layer over the page it was opened from, which is this
 * one, and a modal above everything stayed over the film it had just
 * started (z-55 over the layer's z-20). The miniplayer and the bars sit over
 * it too.
 */
export function FilmModal({ id, open, onClose }: { id: FilmId; open: boolean; onClose: () => void }) {
  const { t } = useTranslation()
  const page = useFilmPage(id)
  const { isMobile } = usePlayer()
  const label = page.data?.title ?? t('nav.films')
  const content = page.isPending ? (
    <div className="aspect-video animate-pulse bg-surface-hover" />
  ) : page.isError ? (
    <p className="px-6 py-24 text-center text-text-2">{t('films.pageFailed')}</p>
  ) : (
    <FilmBody page={page.data} onDeleted={onClose} />
  )
  if (!isMobile) {
    return (
      <BlurOverlay open={open} onClose={onClose} label={label} scrolls>
        {content}
      </BlurOverlay>
    )
  }
  return open ? <FilmPhonePage label={label} onClose={onClose}>{content}</FilmPhonePage> : null
}

function FilmPhonePage({ label, onClose, children }: { label: string; onClose: () => void; children: ReactNode }) {
  const { t } = useTranslation()
  const closeRef = useRef<HTMLButtonElement>(null)
  const { mode, miniReserve } = usePlayer()

  useEffect(() => {
    closeRef.current?.focus()
    const escape = (e: KeyboardEvent) => {
      // A dialog opened over it (Delete, Save) answers its own Escape.
      if (e.key === 'Escape' && document.querySelectorAll('[role="dialog"]').length === 1) onClose()
    }
    document.addEventListener('keydown', escape)
    return () => document.removeEventListener('keydown', escape)
  }, [onClose])

  return (
    <div
      className="fixed inset-0 z-[15] overflow-y-auto overscroll-contain bg-surface"
      // Under the top bar, which a phone's Films keeps: started under the
      // status bar, the page's X sat beneath the avatar, out of reach.
      style={{ paddingTop: 'var(--top-bar)', paddingBottom: mode === 'mini' ? miniReserve : BOTTOM_NAV_HEIGHT }}
    >
      <div role="dialog" aria-modal="true" aria-label={label} className="relative min-h-full w-full overflow-hidden bg-surface">
        <button
          ref={closeRef}
          type="button"
          aria-label={t('common.close')}
          onClick={onClose}
          className="absolute top-3 right-3 z-10 grid h-10 w-10 place-items-center rounded-full bg-black/70 text-white
                     transition-colors duration-150 ease-out hover:bg-black focus-visible:outline-2 focus-visible:outline-white"
        >
          <X size={22} />
        </button>
        {children}
      </div>
    </div>
  )
}

function FilmBody({ page, onDeleted }: { page: FilmPage; onDeleted: () => void }) {
  return (
    <>
      <div className="relative aspect-video bg-black">
        <img src={mediaURL(page.backdropPath || page.posterPath)} alt="" className="h-full w-full object-cover" />
        <div className="absolute inset-0 bg-gradient-to-t from-surface via-surface/30 to-transparent" />
        <div className="absolute inset-x-0 bottom-0 flex flex-col gap-4 px-6 pb-6 min-[700px]:px-10">
          <h1 className="text-2xl font-bold leading-tight text-white min-[700px]:text-4xl">{page.title}</h1>
          <div className="flex flex-wrap items-center gap-3">
            <PlayButton page={page} />
            <FilmActions page={page} onDeleted={onDeleted} />
          </div>
        </div>
      </div>
      <div className="flex flex-col gap-6 px-6 pt-2 pb-10 min-[700px]:px-10">
        <div className="flex flex-col gap-3">
          <FilmFacts film={page} className="text-text-2" />
          {page.tagline && <p className="font-medium italic">{page.tagline}</p>}
          {page.summary && <p className="text-[15px] leading-6">{page.summary}</p>}
        </div>
        {page.seasons.length > 0 && <FilmSeasons page={page} />}
        <Credits page={page} />
        <Technical page={page} />
      </div>
    </>
  )
}

/** Play or Resume what the page says plays next: the movie, or the show's next episode. */
function PlayButton({ page }: { page: FilmPage }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const play = page.play
  if (play.kind !== 'start') return null
  const resuming = play.resumeAtSeconds > 0
  const code = t('films.episodeCode', { season: play.season, number: play.episode })
  const label =
    page.kind === 'show'
      ? resuming
        ? t('films.resumeEpisode', { code })
        : t('films.playEpisode', { code })
      : resuming
        ? t('films.resume')
        : t('films.play')
  return (
    <button
      type="button"
      onClick={() => navigateWithTransition(navigate, `/watch/${play.videoId}`)}
      className="inline-flex h-11 items-center gap-2 rounded-md bg-white px-6 font-semibold text-black
                 transition-colors duration-150 ease-out hover:bg-white/80 focus-visible:outline-2 focus-visible:outline-offset-2
                 focus-visible:outline-white"
    >
      <Play size={22} fill="currentColor" aria-hidden="true" />
      {label}
    </button>
  )
}

/**
 * A show's seasons as tabs over their episodes. `current` is the episode
 * playing, when the list sits beside the player: its season opens and its row
 * is marked.
 */
export function FilmSeasons({ page, current }: { page: FilmPage; current?: FilmId }) {
  const { t } = useTranslation()
  const playing =
    page.seasons.find((s) => s.episodes.some((e) => e.id === current))?.number ??
    (page.play.kind === 'start' ? page.play.season : undefined)
  const [chosen, setChosen] = useState<number>(
    () => page.seasons.find((s) => s.number === playing)?.number ?? page.seasons[0].number,
  )
  const season = page.seasons.find((s) => s.number === chosen) ?? page.seasons[0]
  return (
    <section className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div role="tablist" aria-label={t('films.seasons', { count: page.seasons.length })} className="flex flex-wrap gap-2">
          {page.seasons.map((s) => (
            <button
              key={s.id}
              type="button"
              role="tab"
              aria-selected={s.number === season.number}
              onClick={() => setChosen(s.number)}
              className={clsx(
                'h-9 rounded-full px-4 text-sm font-medium transition-colors duration-150 ease-out',
                s.number === season.number ? 'bg-white text-black' : 'bg-white/10 hover:bg-white/20',
              )}
            >
              {s.number > 0 ? t('films.season', { n: s.number }) : s.title}
            </button>
          ))}
        </div>
        <SeasonWatched season={season} />
      </div>
      <ol className="flex flex-col">
        {season.episodes.map((ep) => (
          <Episode key={ep.id} episode={ep} current={ep.id === current} />
        ))}
      </ol>
    </section>
  )
}

function SeasonWatched({ season }: { season: FilmSeason }) {
  const { t } = useTranslation()
  const setWatched = useSetFilmWatched()
  const all = season.episodes.length > 0 && season.episodes.every((e) => e.watched)
  return (
    <button
      type="button"
      disabled={setWatched.isPending}
      onClick={() => setWatched.mutate({ id: season.id, watched: !all })}
      className="inline-flex h-9 items-center gap-2 rounded-full px-3 text-sm text-text-2 transition-colors duration-150
                 ease-out hover:bg-white/10 hover:text-text"
    >
      <Check size={16} aria-hidden="true" />
      {all ? t('films.markUnwatched') : t('films.markWatched')}
    </button>
  )
}

function Episode({ episode, current }: { episode: FilmEpisode; current: boolean }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const setWatched = useSetFilmWatched()
  const progress = episode.progress > 0 && episode.progress < 1 && !episode.watched ? episode.progress : 0
  const watchedLabel = episode.watched ? t('films.markUnwatched') : t('films.markWatched')
  return (
    <li
      aria-current={current || undefined}
      className={clsx(
        'group/ep flex items-center gap-4 border-b border-white/10 py-4 last:border-b-0',
        current && '-mx-2 rounded-lg border-transparent bg-white/10 px-2',
      )}
    >
      <span className="w-6 shrink-0 text-center text-xl text-text-2">{episode.number}</span>
      <button
        type="button"
        onClick={() => navigateWithTransition(navigate, `/watch/${episode.id}`)}
        className="flex min-w-0 flex-1 items-center gap-4 rounded-md text-left focus-visible:outline-2 focus-visible:outline-white"
      >
        <div className="relative aspect-video w-32 shrink-0 overflow-hidden rounded-md bg-surface min-[700px]:w-40">
          {episode.stillPath && (
            <img src={mediaURL(episode.stillPath)} alt="" loading="lazy" className="h-full w-full object-cover" />
          )}
          <div className="absolute inset-0 grid place-items-center bg-black/40 opacity-0 transition-opacity duration-150 group-hover/ep:opacity-100">
            <Play size={28} fill="currentColor" className="text-white" aria-hidden="true" />
          </div>
          {progress > 0 && (
            <div className="absolute inset-x-0 bottom-0 h-1 bg-white/30">
              <div className="h-full bg-brand" style={{ width: `${progress * 100}%` }} />
            </div>
          )}
        </div>
        <div className="flex min-w-0 flex-1 flex-col gap-1">
          <span className="clamp-2 font-medium">{episode.title}</span>
          {episode.durationSeconds > 0 && (
            <span className="text-xs text-text-2">{filmLength(episode.durationSeconds, t)}</span>
          )}
          {episode.summary && <p className="clamp-2 text-sm text-text-2 max-[1100px]:hidden">{episode.summary}</p>}
        </div>
      </button>
      <button
        type="button"
        aria-label={watchedLabel}
        title={watchedLabel}
        aria-pressed={episode.watched}
        disabled={setWatched.isPending}
        onClick={() => setWatched.mutate({ id: episode.id, watched: !episode.watched })}
        className={clsx(
          'grid h-9 w-9 shrink-0 place-items-center rounded-full transition-colors duration-150 ease-out hover:bg-white/10',
          episode.watched ? 'text-text' : 'text-text-2/60',
        )}
      >
        <Check size={18} />
      </button>
    </li>
  )
}

function Credits({ page }: { page: FilmPage }) {
  const { t } = useTranslation()
  if (page.cast.length === 0 && page.directors.length === 0) return null
  return (
    <section className="flex flex-col gap-3">
      <h2 className="text-lg font-semibold">{t('films.cast')}</h2>
      {page.directors.length > 0 && (
        <p className="text-sm">
          <span className="text-text-2">{t('films.directedBy')}: </span>
          {page.directors.join(', ')}
        </p>
      )}
      {page.cast.length > 0 && (
        // Sideways, as on the phone app: a face, the name, the part. Out to the
        // sheet's edges, its margin inside the scroll.
        <ScrollRow className="-mx-6 flex gap-4 overflow-x-auto overscroll-x-contain no-scrollbar px-6 pb-1 min-[700px]:-mx-10 min-[700px]:px-10">
          {page.cast.slice(0, 20).map((p) => (
            <div key={`${p.name}-${p.role}`} className="flex w-24 shrink-0 flex-col items-center text-center">
              <div data-row-art className="h-20 w-20 overflow-hidden rounded-full bg-surface">
                {p.photoUrl && <img src={p.photoUrl} alt="" loading="lazy" className="h-full w-full object-cover" />}
              </div>
              <p className="clamp-2 mt-2 text-sm leading-tight">{p.name}</p>
              {p.role && <p className="clamp-2 mt-0.5 text-xs leading-tight text-text-2">{p.role}</p>}
            </div>
          ))}
        </ScrollRow>
      )}
    </section>
  )
}

function Technical({ page }: { page: FilmPage }) {
  const { t } = useTranslation()
  const { video, audio, subtitles } = page.tracks
  if (!video && audio.length === 0 && subtitles.length === 0) return null
  const rows: [string, string][] = [
    [t('films.videoTrack'), video],
    [t('films.audioTrack'), audio.join(' · ')],
    [t('films.subtitleTracks'), subtitles.join(' · ')],
  ]
  return (
    <section className="flex flex-col gap-2">
      <h2 className="text-lg font-semibold">{t('films.technical')}</h2>
      <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-sm">
        {rows
          .filter(([, value]) => value)
          .map(([label, value]) => (
            <div key={label} className="contents">
              <dt className="text-text-2">{label}</dt>
              <dd>{value}</dd>
            </div>
          ))}
      </dl>
    </section>
  )
}
