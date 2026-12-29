import {
  attachElement,
  audioState,
  getAudioContext,
  isAttached,
  onAudioGraphChanged,
  resumeAudio,
  setElementGain,
} from '@/features/watch/application/audio-graph'
import { PLAYERS, playerOf } from '../domain/turning'
import { Store } from './store'

export type DeckClip = { id: string; url: string }

export type DeckState = {
  /** The page each player holds, -1 for none: where its picture stands. */
  pages: number[]
  /** Clips whose own picture is up, so their cover can go. */
  framed: string[]
  /** The browser gave no sound, for nobody has pressed anything yet. */
  muted: boolean
  playing: boolean
}

const NO_PICTURE_MS = 4_000

let videos: HTMLVideoElement[] | null = null

/**
 * The three elements every clip of this page load is played in.
 *
 * Kept between visits: a phone gives sound to an element somebody has pressed
 * for, not to the page, so new ones would be silent again every time.
 */
function clipVideos(): HTMLVideoElement[] {
  videos ??= Array.from({ length: PLAYERS }, makeVideo)
  return videos
}

function makeVideo(): HTMLVideoElement {
  const video = document.createElement('video')
  video.playsInline = true
  video.loop = true
  video.preload = 'auto'
  video.disableRemotePlayback = true
  video.className = 'size-full'
  return video
}

/**
 * Three players for the clip showing and its neighbours: the next is open and
 * on its first frame before it is asked for, so turning to it is only play.
 */
export class ClipDeck {
  readonly store = new Store<DeckState>({
    pages: Array(PLAYERS).fill(-1),
    framed: [],
    muted: false,
    playing: false,
  })

  private readonly held: (DeckClip | null)[] = Array(PLAYERS).fill(null)
  private readonly cleanups: (() => void)[] = []
  private readonly routed = new WeakSet<HTMLVideoElement>()
  private frames: HTMLElement[] = []
  private clips: DeckClip[] = []
  private page = -1
  private wanted = false
  private loudness = 1
  private watchdog: number | undefined
  /** One clip was given up with no picture seen since: the next is not its own fault. */
  private gaveUpLast = false
  private watchedMs = 0
  private movingSince: number | null = null

  constructor(
    /** The viewer's own level, 0 to 1. */
    private readonly master: number,
    private readonly leftAt: (clipId: string) => number,
    /** The clip on the current page will not play. */
    private readonly onGivenUp: (page: number) => void,
  ) {}

  /** Puts a player in each frame. */
  mount(frames: HTMLElement[]) {
    this.frames = frames
    clipVideos().forEach((video, i) => this.fit(video, i))
    this.cleanups.push(onAudioGraphChanged(() => this.afterGraphChange()))
    // Pressing the menu was a press: loading in it is what an iPhone asks for,
    // and by the time the clips are here it is over.
    if (!navigator.userActivation?.isActive) return
    clipVideos().forEach((video) => video.load())
    this.wakeSound()
  }

  private fit(video: HTMLVideoElement, index: number) {
    const refresh = () => this.refresh()
    const events = ['loadeddata', 'playing', 'pause', 'waiting', 'error', 'emptied'] as const
    events.forEach((name) => video.addEventListener(name, refresh))
    // Headphones taken out, a call, a media key: it stands, and has to say so,
    // or the next press only catches up with it. Chrome pauses a clip that will
    // not load too, and that one is the watchdog's.
    const stopped = () => {
      if (this.wanted && video === this.current && video.paused && !video.error) this.setPlaying(false)
    }
    video.addEventListener('pause', stopped)
    this.cleanups.push(() => {
      events.forEach((name) => video.removeEventListener(name, refresh))
      video.removeEventListener('pause', stopped)
    })
    this.frames[index].append(video)
  }

  /** Lets go of the players, which another deck may take. */
  close() {
    window.clearTimeout(this.watchdog)
    this.cleanups.splice(0).forEach((clean) => clean())
    this.page = -1
    this.clips = []
    this.held.fill(null)
    for (const video of clipVideos()) {
      video.pause()
      video.removeAttribute('src')
      video.load()
      video.remove()
    }
  }

  private get current(): HTMLVideoElement | null {
    return this.clips[this.page] ? clipVideos()[playerOf(this.page)] : null
  }

  get positionSeconds(): number {
    return this.current?.currentTime ?? 0
  }

  get isMoving(): boolean {
    const video = this.current
    return this.wanted && !!video && !video.paused && !video.error && video.readyState >= 3
  }

  /** Moving, and with its sound: what a voice may be spoken over. */
  get isHeard(): boolean {
    return this.isMoving && !this.store.get().muted
  }

  /** Seconds the current clip has been seen moving. */
  get watchedSeconds(): number {
    return (this.watchedMs + (this.movingSince === null ? 0 : performance.now() - this.movingSince)) / 1000
  }

  seekTo(seconds: number) {
    const video = this.current
    if (!video) return
    // Never its very end, from where it would come round at once.
    const last = Number.isFinite(video.duration) ? Math.max(0, video.duration - 0.1) : seconds
    video.currentTime = Math.min(Math.max(0, seconds), last)
  }

  /** The list as it is now. A clip already open stays open; another in the current page's place starts. */
  deal(clips: DeckClip[]) {
    const was = this.clips[this.page]
    this.clips = clips
    const now = clips[this.page]
    if (was?.id === now?.id) return
    if (now) this.start()
    else clipVideos()[playerOf(this.page)].pause()
  }

  /** Plays `page`, and quiets the one it leaves. */
  turnTo(page: number) {
    if (page === this.page) return
    const left = this.current
    this.page = page
    left?.pause()
    this.watchedMs = 0
    this.movingSince = null
    window.clearTimeout(this.watchdog)
    if (this.current) this.start()
    else this.refresh()
  }

  /** Opens both neighbours on their first frames, for when the page rests. */
  openNeighbours() {
    for (const near of [this.page + 1, this.page - 1]) {
      if (!this.clips[near]) continue
      if (!this.hold(near, 0)) clipVideos()[playerOf(near)].currentTime = 0
    }
    this.refresh()
  }

  setPlaying(playing: boolean) {
    this.wanted = playing
    if (playing) void this.play()
    else this.current?.pause()
    this.refresh()
    this.watch()
  }

  /** An iPhone starts the page's own sound, the voice's, in a press and nowhere else. */
  private wakeSound() {
    getAudioContext()
    resumeAudio()
  }

  /**
   * Gives sound to all three, inside the press that allows it: an element not
   * asked to play in one is refused later, when a swipe turns to it.
   */
  unlock() {
    this.wakeSound()
    if (!this.store.get().muted) return
    this.store.set({ muted: false })
    clipVideos().forEach((video, i) => {
      video.muted = false
      if (i === playerOf(Math.max(0, this.page))) return
      video.play().catch(() => undefined)
      video.pause()
    })
    if (this.wanted) void this.play()
  }

  /** How loud the clip is, as a share of the viewer's level. */
  setLoudness(share: number) {
    this.loudness = share
    this.applyLoudness()
  }

  private applyLoudness() {
    const video = this.current
    if (!video) return
    const level = this.master * this.loudness
    video.volume = isAttached(video) ? 1 : level
    // An iPhone keeps its own volume whatever a page sets, so there the clip
    // goes through the audio graph, and only from its first line: an element
    // once in it stands still for as long as the graph sleeps.
    const kept = Math.abs(video.volume - level) > 0.01
    if (kept && this.loudness < 1 && audioState() === 'running') attachElement(video, { equalised: false })
    if (!isAttached(video)) return
    this.routed.add(video)
    setElementGain(video, level)
  }

  /** A graph built again does not always take an element it had: that one is replaced. */
  private afterGraphChange() {
    clipVideos().forEach((video, i) => {
      if (!this.routed.has(video) || isAttached(video)) return
      const next = makeVideo()
      next.muted = video.muted
      video.pause()
      video.remove()
      clipVideos()[i] = next
      this.fit(next, i)
      this.held[i] = null
    })
    if (this.current && !this.held[playerOf(this.page)]) this.start()
    this.applyLoudness()
  }

  private start() {
    const clip = this.clips[this.page]
    this.hold(this.page, this.leftAt(clip.id))
    this.applyLoudness()
    if (this.wanted) void this.play()
    this.refresh()
    this.watch()
  }

  private async play(): Promise<void> {
    const video = this.current
    if (!video) return
    const { muted } = this.store.get()
    video.muted = muted
    resumeAudio()
    try {
      await video.play()
    } catch (error) {
      // A pause or another source came first: not the browser's refusal.
      if (!(error instanceof DOMException) || error.name !== 'NotAllowedError' || video !== this.current) return
      if (!muted) {
        this.store.set({ muted: true })
        return this.play()
      }
      // Not even without sound, as on an iPhone saving its battery: it waits for a press.
      this.wanted = false
      this.refresh()
    }
  }

  /** True when the page's clip had to be opened, which it is at `seconds`. */
  private hold(page: number, seconds: number): boolean {
    const index = playerOf(page)
    const video = clipVideos()[index]
    const clip = this.clips[page]
    const { pages } = this.store.get()
    if (pages[index] !== page) this.store.set({ pages: pages.map((p, i) => (i === index ? page : p)) })
    if (this.held[index]?.id === clip.id && !video.error) return false
    this.held[index] = clip
    this.open(video, clip, seconds)
    return true
  }

  private open(video: HTMLVideoElement, clip: DeckClip, seconds: number) {
    video.src = clip.url
    if (seconds > 0) video.currentTime = seconds
  }

  private refresh() {
    const framed = this.held.flatMap((clip, i) => (clip && clipVideos()[i].readyState >= 2 ? [clip.id] : []))
    const moving = this.isMoving
    if (moving) this.gaveUpLast = false
    if (moving && this.movingSince === null) this.movingSince = performance.now()
    if (!moving && this.movingSince !== null) {
      this.watchedMs += performance.now() - this.movingSince
      this.movingSince = null
    }
    const now = this.store.get()
    if (now.playing !== this.wanted || framed.join() !== now.framed.join()) {
      this.store.set({ framed, playing: this.wanted })
    }
    if (this.wanted && this.current?.error && this.watchdog === undefined) this.watch()
  }

  /**
   * A clip with no picture is opened once more, then given up, or its cover
   * would stand there for ever. Two in a row is no fault of the clips but the
   * wifi: that one is tried until it is back, or every clip waiting would be
   * passed, and counted as seen, with nobody watching.
   */
  private watch(openedAgain = false) {
    window.clearTimeout(this.watchdog)
    this.watchdog = undefined
    const { page, current: video } = this
    if (!this.wanted || !video) return
    this.watchdog = window.setTimeout(() => {
      this.watchdog = undefined
      if (video.readyState >= 2 && !video.error) return
      if (openedAgain && !this.gaveUpLast) {
        this.gaveUpLast = true
        this.onGivenUp(page)
        return
      }
      if (!openedAgain || video.error) {
        const clip = this.clips[page]
        this.open(video, clip, video.currentTime || this.leftAt(clip.id))
        void this.play()
      }
      this.watch(true)
    }, NO_PICTURE_MS)
  }
}
