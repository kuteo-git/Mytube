import clsx from 'clsx'
import { Bookmark, Captions, Check, Plus, Share2, ThumbsDown, ThumbsUp, type LucideIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { TRANSLATION_STYLES, type TranslationStyle } from '@/features/watch/domain/translation-style'
import { useCoarsePointer } from '@/shared/lib/pointer'
import { hueFromId } from '@/shared/lib/hue'
import { useFormat } from '@/shared/lib/useFormat'
import { Avatar } from '@/shared/ui/primitives'
import { useToast } from '@/shared/ui/toast'
import { shareVideo } from '@/features/watch/application/share-link'
import type { ClipFeed } from '../application/clip-feed'
import type { ClipReader } from '../application/clip-reader'
import { useStore } from '../application/store'
import { clipSubtitles, isTranslated, type ClipSubtitles } from '../domain/captions'
import { originalLink, type Clip, type ClipCaptions } from '../domain/clip'
import { clipAvatarURL } from '../infrastructure/clipsRepository'
import { ClipMenu, MenuChoice, MenuGroup } from './ClipMenu'

/** What can be done to a clip: whose it is over a capsule of the rest. */
export function ClipButtons({
  clip,
  feed,
  reader,
  captionsOpen,
  onCaptions,
  onDisliked,
}: {
  clip: Clip
  feed: ClipFeed
  reader: ClipReader
  captionsOpen: boolean
  onCaptions: () => void
  onDisliked: () => void
}) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const toast = useToast()
  const coarse = useCoarsePointer()
  const reading = useStore(reader.store)
  const liked = clip.reaction === 'like'
  const disliked = clip.reaction === 'dislike'
  const { captions } = clip
  const reads =
    !!captions &&
    (clipSubtitles(reading.captionLanguage, captions) !== 'off' || (reading.narrating && isTranslated(captions)))

  const share = async () => {
    const outcome = await shareVideo({ url: originalLink(clip), title: clip.text, canShare: coarse })
    if (outcome === 'copied') toast(t('clips.linkCopied'))
    if (outcome === 'failed') toast(t('actions.couldNotCopy'))
  }

  return (
    <>
      <button
        type="button"
        aria-pressed={clip.followed}
        aria-label={t(clip.followed ? 'clips.unfollow' : 'clips.follow', { name: clip.channelName })}
        title={clip.channelName}
        onClick={() => void feed.follow(clip.handle, !clip.followed)}
        className="relative h-[58px] w-12"
      >
        <Avatar key={clip.handle} hue={hueFromId(clip.handle)} name={clip.channelName} src={clipAvatarURL(clip.id)} size={48} />
        <span
          className={clsx(
            'absolute bottom-0 left-3.5 grid size-5 place-items-center rounded-full',
            clip.followed ? 'bg-invert-bg text-invert-text' : 'bg-brand text-white',
          )}
        >
          {clip.followed ? <Check size={14} strokeWidth={3} /> : <Plus size={14} strokeWidth={3} />}
        </span>
      </button>

      <div className="relative">
        <div className="flex flex-col items-center rounded-full bg-surface py-1.5 max-[700px]:bg-[rgb(40_40_40/0.55)] max-[700px]:backdrop-blur-sm">
          <Action icon={ThumbsUp} label={t('ui.like')} on={liked} onClick={() => feed.react(clip, liked ? 'none' : 'like')} />
          <span className="-mt-2 mb-1 text-[11px] leading-3.5 font-medium">{fmt.count(clip.likes + (liked ? 1 : 0))}</span>
          <Action
            icon={ThumbsDown}
            label={t('ui.dislike')}
            on={disliked}
            onClick={() => {
              feed.react(clip, disliked ? 'none' : 'dislike')
              if (!disliked) onDisliked()
            }}
          />
          <Action icon={Bookmark} label={t('common.save')} on={clip.saved} onClick={() => feed.save(clip, !clip.saved)} />
          <Action icon={Share2} label={t('ui.share')} onClick={() => void share()} />
          {captions && (
            <Action icon={Captions} label={t('ui.subtitles')} on={reads} expanded={captionsOpen} onClick={onCaptions} />
          )}
        </div>
        {captions && captionsOpen && <CaptionsMenu captions={captions} reader={reader} />}
      </div>
    </>
  )
}

function Action({
  icon: Icon,
  label,
  on,
  expanded,
  onClick,
}: {
  icon: LucideIcon
  label: string
  on?: boolean
  /** Of a menu it opens. */
  expanded?: boolean
  onClick: () => void
}) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      aria-pressed={on}
      aria-expanded={expanded}
      onClick={onClick}
      className="grid h-12 w-14 place-items-center transition-opacity duration-150 ease-out hover:opacity-75 max-[700px]:w-12 [@media(max-height:480px)]:h-9"
    >
      {/* The captions icon is drawn in lines: filled whole, it would be a white block. */}
      <Icon size={24} fill={on && Icon !== Captions ? 'currentColor' : 'none'} className={clsx(on && Icon === Captions && 'text-link')} />
    </button>
  )
}

const SUBTITLES: Record<ClipSubtitles, 'ui.off' | 'clips.originalWords' | 'clips.vietnamese'> = {
  off: 'ui.off',
  original: 'clips.originalWords',
  vietnamese: 'clips.vietnamese',
}

const STYLES: Record<
  TranslationStyle,
  'player.styleDraft' | 'player.styleStandard' | 'player.stylePlayful' | 'player.styleCrude'
> = {
  draft: 'player.styleDraft',
  chuan: 'player.styleStandard',
  lay: 'player.stylePlayful',
  bua: 'player.styleCrude',
}

/** The voice, the words, and what both are translated in; a clip in Vietnamese has its own words only. */
function CaptionsMenu({ captions, reader }: { captions: ClipCaptions; reader: ClipReader }) {
  const { t } = useTranslation()
  const { narrating, captionLanguage, style } = useStore(reader.store)
  const translated = isTranslated(captions)
  const written = clipSubtitles(captionLanguage, captions)
  const words = (['off', 'original', 'vietnamese'] as const)
    .filter((choice) => translated || choice !== 'vietnamese')
    .map((choice) => (
      <MenuChoice
        key={choice}
        label={t(SUBTITLES[choice])}
        chosen={choice === written}
        onClick={() => reader.chooseSubtitles(choice)}
      />
    ))
  return (
    <ClipMenu label={t('ui.subtitles')} className="right-[calc(100%+12px)] bottom-0">
      {translated && (
        <button
          type="button"
          role="menuitemcheckbox"
          aria-checked={narrating}
          onClick={() => reader.toggleNarration()}
          className="flex h-11 w-full items-center justify-between px-4 hover:bg-surface-hover"
        >
          {t('player.vietnameseNarration')}
          <span className={clsx('h-5 w-9 rounded-full p-0.5 transition-colors', narrating ? 'bg-brand' : 'bg-line-strong')}>
            <span className={clsx('block size-4 rounded-full bg-white transition-transform', narrating && 'translate-x-4')} />
          </span>
        </button>
      )}
      {translated ? <MenuGroup title={t('ui.subtitles')}>{words}</MenuGroup> : words}
      {translated && (
        <MenuGroup title={t('player.translationStyle')}>
          {TRANSLATION_STYLES.map((id) => (
            <MenuChoice key={id} label={t(STYLES[id])} chosen={id === style} onClick={() => reader.chooseStyle(id)} />
          ))}
        </MenuGroup>
      )}
    </ClipMenu>
  )
}
