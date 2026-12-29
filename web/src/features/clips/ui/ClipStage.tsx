import clsx from 'clsx'
import { ArrowDown, ArrowUp, Loader2, Menu, Pause, Play, VolumeX, X } from 'lucide-react'
import { useCallback, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore, type MouseEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useAgentOverlay } from '@/features/agent/application/agent-overlay'
import { usePlayer } from '@/features/watch/application/player-context'
import { clipBars } from '../application/clip-bars'
import type { ClipFeed } from '../application/clip-feed'
import { ClipPager } from '../application/clip-pager'
import { loadFill, saveFill } from '../application/clip-prefs'
import type { ClipChoiceKind } from '../application/queries'
import { useStore } from '../application/store'
import { useClipControls } from '../application/use-clip-controls'
import { useClipGestures } from '../application/use-clip-gestures'
import { useClipPlayback } from '../application/use-clip-playback'
import { mayFill, type Clip } from '../domain/clip'
import { PLAYERS } from '../domain/turning'
import { clipCoverURL } from '../infrastructure/clipsRepository'
import { ClipButtons } from './ClipButtons'
import { ClipChoiceDialog } from './ClipChoiceDialog'
import { ClipsEndPage } from './ClipsEndPage'
import { ClipSubtitle } from './ClipSubtitle'
import { ClipTime } from './ClipTime'
import { CornerMenu } from './CornerMenu'

const STEP_SECONDS = 5
/** Between the two taps of a double one. */
const DOUBLE_MS = 280
/** A clip this long without a picture is said to be on its way. */
const LATE_MS = 1_000
/** The finger has meant it by then. */
const SLOP_PX = 12

/**
 * One clip to a screen. The sizes are the stage's own: an upright clip beside
 * its buttons on a wide window, all of the glass on a phone.
 */
const STAGE =
  '[container-type:size] [--clip-h:calc(100cqh-32px)] [--clip-w:min(calc(var(--clip-h)*9/16),calc(100cqw-336px))]' +
  ' max-[700px]:[--clip-h:100cqh] max-[700px]:[--clip-w:100cqw]'
const FRAME = 'h-(--clip-h) w-(--clip-w) min-[700px]:rounded-2xl'

const DISC = 'grid place-items-center rounded-full bg-[rgb(40_40_40/0.55)] backdrop-blur-sm'
const LEAVING = 'transition-[opacity,translate,visibility] duration-200 ease-out'
const PHONE_AWAY = 'max-[700px]:invisible max-[700px]:opacity-0'

const isHidden = () => document.visibilityState === 'hidden'
function onVisibility(listener: () => void) {
  document.addEventListener('visibilitychange', listener)
  return () => document.removeEventListener('visibilitychange', listener)
}

/**
 * Short clips, one to a screen, a swipe or a roll of the wheel apart, each
 * round and round until it is turned.
 *
 * The browser scrolls the pages; three players stand in the pages near the one
 * showing. What lies over them stays while they pass, inside the scroller all
 * the same: a swipe begun on a button turns the clip too.
 */
export function ClipStage({ feed, onClose }: { feed: ClipFeed; /** Of a shelf opened from its page; the corner has the menu without it. */ onClose?: () => void }) {
  const { t } = useTranslation()
  const { isWatch } = usePlayer()
  const { clips, page, end } = useStore(feed.store)
  const clip = clips[page] as Clip | undefined

  const [menu, setMenu] = useState<'corner' | 'captions' | null>(null)
  const [choosing, setChoosing] = useState<ClipChoiceKind | null>(null)
  const [fill, setFill] = useState(loadFill)
  const hidden = useSyncExternalStore(onVisibility, isHidden)
  // A video opened on a phone lies over this page, which stays.
  const covered = useAgentOverlay().open || hidden || isWatch || choosing !== null

  const stage = useRef<HTMLDivElement>(null)
  const reel = useRef<HTMLDivElement>(null)
  const over = useRef<HTMLDivElement>(null)
  const frames = useRef<(HTMLElement | null)[]>([])
  const pager = useRef<ClipPager | null>(null)
  const turnBy = useCallback((by: number) => pager.current?.goTo(pager.current.page + by), [])

  const playback = useClipPlayback(feed, frames, covered, () => turnBy(1))
  const { deck, reader } = playback
  const { pages, framed, muted, playing } = useStore(deck.store)
  const { cues } = useStore(reader.store)
  const drawn = !!clip && framed.includes(clip.id)
  const late = useLate(clip && !drawn ? clip.id : null)

  const controls = useClipControls(!playing || late || !clip || menu !== null)
  const { shown, show, hold, hide, toggle, touched } = controls

  // The page before the clips are drawn is the page they are drawn on.
  useLayoutEffect(() => {
    /** How far the finger has gone one way. */
    let dragged = 0
    let wasShown = true
    let from = 0
    const current = new ClipPager(reel.current!, () => feed.store.get().clips.length, {
      onTurn: (to) => {
        setMenu(null)
        playback.turnTo(to)
      },
      onRest: () => {
        // One only peeked at leaves things as they were.
        if (dragged !== 0 && current.page === from && wasShown) show()
        dragged = 0
        deck.openNeighbours()
      },
      onDrag: (px) => {
        if (px === 0) return
        if (dragged === 0) {
          from = current.page
          wasShown = !clipBars.get().away
        }
        dragged = Math.sign(px) === Math.sign(dragged) ? dragged + px : px
        if (Math.abs(dragged) < SLOP_PX) return
        if (px > 0) hide()
        else show()
      },
    })
    pager.current = current
    return () => current.close()
  }, [feed, playback, deck, show, hide])

  useLayoutEffect(() => {
    if (pager.current!.page !== page) pager.current!.place(page)
  }, [page])

  useEffect(() => {
    if (pager.current!.isResting) deck.openNeighbours()
  }, [deck, clips])

  useEffect(() => {
    clipBars.set({ away: !shown })
    return () => clipBars.set({ away: false })
  }, [shown])

  const pinch = useCallback((apart: boolean) => {
    setFill(apart)
    saveFill(apart)
  }, [])
  useClipGestures(stage, { onTurn: turnBy, onPinch: pinch })

  const seekBy = useCallback(
    (seconds: number) => {
      deck.seekTo(deck.positionSeconds + seconds)
      touched()
    },
    [deck, touched],
  )

  /** Whether the press being heard is the one that gave sound, which is all it was for. */
  const gaveSound = useRef(false)
  const hear = useCallback(() => {
    const { muted, playing } = deck.store.get()
    gaveSound.current = muted && playing
    deck.unlock()
  }, [deck])

  const playOrPause = useCallback(() => {
    if (!gaveSound.current) playback.toggle()
    gaveSound.current = false
    touched()
  }, [playback, touched])

  useEffect(() => {
    if (covered) return
    const pressed = (event: KeyboardEvent) => {
      if (event.metaKey || event.ctrlKey || event.altKey) return
      const target = event.target as HTMLElement
      if (target.closest('input, textarea, select, [contenteditable]')) return
      const acts: Record<string, () => void> = {
        ArrowDown: () => turnBy(1),
        ArrowUp: () => turnBy(-1),
        ArrowRight: () => seekBy(STEP_SECONDS),
        ArrowLeft: () => seekBy(-STEP_SECONDS),
        Escape: () => setMenu(null),
      }
      // On a button it presses that button.
      if (!target.closest('button')) acts[' '] = playOrPause
      hear()
      const act = acts[event.key]
      if (!act) return
      event.preventDefault()
      act()
    }
    document.addEventListener('keydown', pressed)
    return () => document.removeEventListener('keydown', pressed)
  }, [covered, turnBy, seekBy, playOrPause, hear])

  const byTouch = useRef(false)
  const tapped = useRef({ at: -Infinity, alone: 0 })
  const press = (event: MouseEvent) => {
    const target = event.target as Element
    if (menu && !target.closest('[data-clip-menu], button')) return setMenu(null)
    if (!target.closest('[data-clip]')) return
    if (!byTouch.current) return playOrPause()
    window.clearTimeout(tapped.current.alone)
    if (event.timeStamp - tapped.current.at < DOUBLE_MS) {
      seekBy(event.clientX > window.innerWidth / 2 ? STEP_SECONDS : -STEP_SECONDS)
    } else {
      tapped.current.alone = window.setTimeout(toggle, DOUBLE_MS)
    }
    tapped.current.at = event.timeStamp
  }

  return (
    <>
      <div
        ref={stage}
        data-testid="clip-stage"
        className={clsx('relative size-full overflow-hidden bg-bg', STAGE)}
        onPointerDownCapture={(e) => {
          byTouch.current = e.pointerType !== 'mouse'
        }}
        onPointerMove={(e) => {
          if (e.pointerType !== 'mouse') return
          const { left, right, top, bottom } = over.current!.getBoundingClientRect()
          if (e.clientX > left && e.clientX < right && e.clientY > top && e.clientY < bottom) hold()
          else hide()
        }}
        onPointerLeave={(e) => e.pointerType === 'mouse' && hide()}
        onClickCapture={hear}
        onClick={press}
      >
        <div
          ref={reel}
          data-testid="clip-reel"
          className="no-scrollbar absolute inset-0 touch-pan-y snap-y snap-mandatory overflow-y-scroll overscroll-none"
        >
          <div className="relative">
            <div className="pointer-events-none sticky top-0 z-10 -mb-[100cqh] grid h-[100cqh] place-items-center">
              <div ref={over} className={clsx('relative', FRAME)}>
                {clip && (
                  <>
                    {cues.length > 0 && <ClipSubtitle cues={cues} deck={deck} lifted={shown} />}
                    <div
                      className={clsx(
                        'absolute inset-x-0 top-0 bg-linear-to-b from-black/65 to-transparent px-4 pt-4 pb-12 text-[15px] leading-5 font-medium',
                        'min-[700px]:rounded-t-2xl max-[700px]:pt-[calc(var(--safe-top)+12px)] max-[700px]:pr-[72px]',
                        LEAVING,
                        !shown && 'invisible -translate-y-4 opacity-0',
                      )}
                    >
                      <p className="line-clamp-2">{clip.text}</p>
                      <p className="mt-1 text-[13px] text-text/85">{clip.channelName}</p>
                    </div>
                    <button
                      type="button"
                      aria-label={t(playing ? 'ui.pause' : 'ui.play')}
                      onClick={playOrPause}
                      className={clsx(
                        'pointer-events-auto absolute top-1/2 left-1/2 -mt-8 -ml-8 size-16',
                        DISC,
                        LEAVING,
                        !shown && 'invisible opacity-0',
                      )}
                    >
                      {late && playing ? (
                        <Loader2 size={28} className="animate-spin" />
                      ) : playing ? (
                        <Pause size={28} fill="currentColor" strokeWidth={1} />
                      ) : (
                        <Play size={28} fill="currentColor" strokeWidth={1} />
                      )}
                    </button>
                    <ClipTime
                      key={clip.id}
                      clip={clip}
                      deck={deck}
                      onUsed={touched}
                      className={clsx(LEAVING, !shown && 'invisible translate-y-4 opacity-0')}
                    />
                    {muted && (
                      <button
                        type="button"
                        className="pointer-events-auto absolute top-[76px] left-1/2 flex h-10 -translate-x-1/2 items-center gap-2 rounded-full bg-invert-bg pr-4.5 pl-3.5 text-sm font-medium whitespace-nowrap text-invert-text max-[700px]:top-[calc(var(--safe-top)+72px)]"
                      >
                        <VolumeX size={20} />
                        {t('clips.turnSoundOn')}
                      </button>
                    )}
                    <div
                      className={clsx(
                        'pointer-events-auto absolute bottom-0 left-[calc(100%+16px)] flex flex-col items-center gap-3.5',
                        'max-[700px]:top-1/2 max-[700px]:right-3 max-[700px]:bottom-auto max-[700px]:left-auto max-[700px]:-translate-y-1/2',
                        LEAVING,
                        !shown && [PHONE_AWAY, 'max-[700px]:translate-x-4'],
                      )}
                      onClick={touched}
                    >
                      <ClipButtons
                        clip={clip}
                        feed={feed}
                        reader={reader}
                        captionsOpen={menu === 'captions'}
                        onCaptions={() => setMenu(menu === 'captions' ? null : 'captions')}
                        onDisliked={() => turnBy(1)}
                      />
                    </div>
                  </>
                )}
                <button
                  type="button"
                  aria-label={t(onClose ? 'common.close' : 'clips.menu')}
                  aria-expanded={onClose ? undefined : menu === 'corner'}
                  onClick={onClose ?? (() => setMenu(menu === 'corner' ? null : 'corner'))}
                  className={clsx(
                    'pointer-events-auto absolute top-0 left-[calc(100%+18px)] grid size-13 place-items-center rounded-full bg-surface transition-colors hover:bg-surface-hover',
                    // On a phone held sideways the avatar reaches the top: this goes to the far side.
                  'min-[700px]:[@media(max-height:480px)]:left-[calc(50%+50cqw-80px)]',
                  'max-[700px]:top-[calc(var(--safe-top)+8px)] max-[700px]:right-3 max-[700px]:left-auto max-[700px]:size-12 max-[700px]:bg-[rgb(40_40_40/0.55)] max-[700px]:backdrop-blur-sm',
                    LEAVING,
                    !shown && PHONE_AWAY,
                  )}
                >
                  {onClose ? <X size={24} /> : <Menu size={24} />}
                </button>
                {menu === 'corner' && (
                  <CornerMenu
                    className="top-15 left-[min(calc(100%+18px),calc(50%+50cqw-276px))] max-[700px]:top-[calc(var(--safe-top)+64px)] max-[700px]:right-3 max-[700px]:left-auto"
                    onChoose={(kind) => {
                      setMenu(null)
                      setChoosing(kind)
                    }}
                  />
                )}
              </div>
              <div className="pointer-events-auto absolute top-1/2 right-7 flex -translate-y-1/2 flex-col gap-3 max-[700px]:hidden">
                <TurnButton up disabled={page === 0} label={t('clips.previous')} onClick={() => turnBy(-1)} />
                <TurnButton disabled={page >= clips.length} label={t('clips.next')} onClick={() => turnBy(1)} />
              </div>
            </div>

            {Array.from({ length: clips.length + 1 }, (_, i) => (
              <section key={i} className="grid h-[100cqh] snap-start snap-always place-items-center">
                {i === clips.length ? (
                  <ClipsEndPage end={end} onRetry={() => feed.retry()} />
                ) : (
                  <div data-clip className={clsx('overflow-hidden bg-black', FRAME)}>
                    {Math.abs(i - page) <= 2 && (
                      <img
                        src={clipCoverURL(clips[i].id)}
                        alt=""
                        draggable={false}
                        className={clsx('size-full', fill && mayFill(clips[i].aspect) ? 'object-cover' : 'object-contain')}
                      />
                    )}
                  </div>
                )}
              </section>
            ))}

            {Array.from({ length: PLAYERS }, (_, i) => {
              const held = clips[pages[i]] as Clip | undefined
              return (
                <div
                  key={i}
                  className="pointer-events-none absolute inset-x-0 grid h-[100cqh] place-items-center"
                  style={{ top: `calc(${Math.max(0, pages[i])} * 100cqh)`, visibility: held ? undefined : 'hidden' }}
                >
                  <div
                    ref={(element) => {
                      frames.current[i] = element
                    }}
                    data-clip
                    className={clsx(
                      'pointer-events-auto overflow-hidden',
                      FRAME,
                      held && fill && mayFill(held.aspect) ? '[&>video]:object-cover' : '[&>video]:object-contain',
                    )}
                  />
                </div>
              )
            })}
          </div>
        </div>
      </div>
      {/* Beside the stage, whose sizing would hold a fixed box inside it. */}
      {choosing && <ClipChoiceDialog kind={choosing} onClose={() => setChoosing(null)} />}
    </>
  )
}

function TurnButton({ up = false, disabled, label, onClick }: { up?: boolean; disabled: boolean; label: string; onClick: () => void }) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      disabled={disabled}
      onClick={onClick}
      className="grid size-13 place-items-center rounded-full bg-surface transition-colors enabled:hover:bg-surface-hover disabled:cursor-default disabled:opacity-40"
    >
      {up ? <ArrowUp size={24} /> : <ArrowDown size={24} />}
    </button>
  )
}

/** Whether `clipId` has been waited for longer than anybody should without being told. */
function useLate(clipId: string | null): boolean {
  const [late, setLate] = useState<string | null>(null)
  useEffect(() => {
    if (clipId === null) return
    const timer = window.setTimeout(() => setLate(clipId), LATE_MS)
    return () => window.clearTimeout(timer)
  }, [clipId])
  return clipId !== null && late === clipId
}
