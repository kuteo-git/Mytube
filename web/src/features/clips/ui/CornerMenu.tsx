import { Bookmark, Globe, Tag, Users } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'
import { navigateWithTransition } from '@/shared/ui/PageLink'
import { useClipChoices, useFollowedChannels, useSavedClips, type ClipChoiceKind } from '../application/queries'
import { ClipMenu, MenuRow } from './ClipMenu'
import { useChoiceName } from './use-choice-name'

/** Where clips are kept, whose are followed, and what the ones to come are chosen from. */
export function CornerMenu({ className, onChoose }: { className: string; onChoose: (kind: ClipChoiceKind) => void }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const saved = useSavedClips().data?.pages[0]
  const followed = useFollowedChannels().data
  return (
    <ClipMenu label={t('clips.menu')} className={className}>
      <MenuRow
        icon={Bookmark}
        label={t('clips.savedTitle')}
        // Its first page: nobody counts past it.
        detail={saved && (saved.length < 60 ? String(saved.length) : `${saved.length}+`)}
        onClick={() => navigateWithTransition(navigate, '/tiktok/saved')}
      />
      <MenuRow
        icon={Users}
        label={t('clips.followedTitle')}
        detail={followed && String(followed.length)}
        onClick={() => navigateWithTransition(navigate, '/tiktok/channels')}
      />
      <MenuRow icon={Tag} label={t('clips.genresTitle')} detail={useChosen('genres')} onClick={() => onChoose('genres')} />
      <MenuRow
        icon={Globe}
        label={t('clips.regionsTitle')}
        detail={useChosen('regions')}
        onClick={() => onChoose('regions')}
      />
    </ClipMenu>
  )
}

function useChosen(kind: ClipChoiceKind): string | undefined {
  const { choices } = useClipChoices(kind)
  const name = useChoiceName(kind)
  return choices
    ?.filter((c) => c.chosen)
    .map((c) => name(c.key))
    .join(', ')
}
