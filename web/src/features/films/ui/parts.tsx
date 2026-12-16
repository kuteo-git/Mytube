import type { FilmCard } from '@/features/films/domain/film'
import { mediaURL } from '@/shared/lib/media'
import { PageLink } from '@/shared/ui/PageLink'

export function FilmPoster({ card, className }: { card: FilmCard; className?: string }) {
  return (
    <PageLink to={`/films/${card.id}`} className={className}>
      <img
        src={mediaURL(card.posterPath)}
        alt=""
        loading="lazy"
        className="aspect-[2/3] w-full rounded-lg bg-surface-hover object-cover"
      />
      <span className="clamp-1 mt-1.5 block text-sm">{card.title}</span>
    </PageLink>
  )
}

export function FilmsMessage({ title, detail }: { title: string; detail?: string }) {
  return (
    <div className="flex flex-col items-center gap-2 px-4 py-24 text-center">
      <p className="text-lg font-medium">{title}</p>
      {detail && <p className="text-text-2">{detail}</p>}
    </div>
  )
}
