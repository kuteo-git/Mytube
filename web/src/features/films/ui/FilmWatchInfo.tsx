import { Info } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'

import { useFilmPage } from '@/features/films/application/queries'
import type { FilmId } from '@/features/films/domain/film'
import { FilmActions } from '@/features/films/ui/FilmActions'
import { FilmFacts } from '@/features/films/ui/FilmFacts'
import { FilmSeasons } from '@/features/films/ui/FilmModal'
import { PageLink } from '@/shared/ui/PageLink'

/**
 * What sits under a film as it plays, in place of a YouTube video's channel,
 * likes and comments: its title (an episode's show above it), its facts, what
 * can be done to it, and its summary.
 */
export function FilmWatchInfo({ id }: { id: FilmId }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const { data: page } = useFilmPage(id)
  if (!page) return <div className="mt-3 h-24 animate-pulse rounded-xl bg-surface" />
  const episode = page.kind === 'episode'
  const pageId = episode && page.showId ? page.showId : page.id
  const code = page.play.kind === 'start' && episode ? t('films.episodeCode', { season: page.play.season, number: page.play.episode }) : ''
  return (
    <div className="mt-3 flex flex-col gap-3">
      {episode && page.showTitle && (
        <PageLink to={`/films/${pageId}`} className="text-sm font-medium text-text-2 hover:text-text">
          {page.showTitle}
        </PageLink>
      )}
      <h1 className="text-xl leading-7 font-bold">
        {code && <span className="mr-2 text-text-2">{code}</span>}
        {page.title}
      </h1>
      <FilmFacts film={page} className="text-text-2" />
      <div className="flex flex-wrap items-center gap-3">
        <FilmActions page={page} onDeleted={() => navigate('/films', { replace: true })} />
        <PageLink
          to={`/films/${pageId}`}
          className="inline-flex h-11 items-center gap-2 rounded-full bg-white/10 px-4 text-sm font-medium
                     transition-colors duration-150 ease-out hover:bg-white/20"
        >
          <Info size={18} aria-hidden="true" />
          {t('films.moreInfo')}
        </PageLink>
      </div>
      {page.summary && <p className="text-[15px] leading-6 whitespace-pre-line">{page.summary}</p>}
    </div>
  )
}

/** An episode's show, its seasons and episodes, beside the player. */
export function FilmEpisodePanel({ id }: { id: FilmId }) {
  const { data: page } = useFilmPage(id)
  if (!page || page.seasons.length === 0) return null
  return <FilmSeasons page={page} current={id} />
}
