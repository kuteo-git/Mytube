import clsx from 'clsx'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { feedFor } from '@/features/clips/application/clip-feed'
import { useFollowedChannels } from '@/features/clips/application/queries'
import type { ClipChannel } from '@/features/clips/domain/clip'
import { useProfileScope } from '@/features/identity/application/use-profile-scope'
import { hueFromId } from '@/shared/lib/hue'
import { PageHeading } from '@/shared/ui/PageHeading'
import { Avatar } from '@/shared/ui/primitives'

export function ClipChannelsPage() {
  const { t } = useTranslation()
  const { data: channels, isPending, isError } = useFollowedChannels()

  return (
    <div className="mx-auto max-w-3xl px-4 pb-16 min-[700px]:px-6">
      <PageHeading>{t('clips.followedTitle')}</PageHeading>
      {isPending && Array.from({ length: 6 }, (_, i) => <div key={i} className="my-2 h-14 animate-pulse rounded-xl bg-surface" />)}
      <ul>
        {channels?.map((channel) => (
          <ChannelRow key={channel.handle} channel={channel} />
        ))}
      </ul>
      {isError && <p className="py-16 text-center text-text-2">{t('clips.unreachable')}</p>}
      {channels?.length === 0 && (
        <div className="py-16 text-center">
          <p className="font-medium">{t('clips.noFollowed')}</p>
          <p className="mt-1 text-sm text-text-2">{t('clips.noFollowedDetail')}</p>
        </div>
      )}
    </div>
  )
}

/** Stays in the list once let go of, for a press that was a slip. */
function ChannelRow({ channel: { handle, name } }: { channel: ClipChannel }) {
  const { t } = useTranslation()
  const me = useProfileScope()
  const [followed, setFollowed] = useState(true)

  const press = async () => {
    setFollowed(!followed)
    // Through the feed, whose clips of the channel say it too.
    if (!(await feedFor(me).follow(handle, !followed))) setFollowed(followed)
  }

  return (
    <li className="flex items-center gap-4 py-2.5">
      <Avatar hue={hueFromId(handle)} name={name} size={44} />
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-medium">{name}</p>
        <p className="truncate text-xs text-text-2">@{handle}</p>
      </div>
      <button
        type="button"
        aria-pressed={followed}
        aria-label={t(followed ? 'clips.unfollow' : 'clips.follow', { name })}
        onClick={() => void press()}
        className={clsx(
          'shrink-0 rounded-full px-4 py-2 text-sm font-medium transition-colors duration-150 ease-out',
          followed ? 'bg-surface hover:bg-surface-hover' : 'bg-text text-bg hover:bg-text/90',
        )}
      >
        {t(followed ? 'clips.following' : 'clips.followShort')}
      </button>
    </li>
  )
}
