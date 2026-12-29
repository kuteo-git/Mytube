import { HttpError } from '@/shared/api/http'
import type { Clip, ClipWatch, Reaction } from '../domain/clip'
import { clipsRepository, type ClipsRepository } from '../infrastructure/clipsRepository'
import { Store } from './store'

/** What the page after the last clip says. */
export type ClipsEnd =
  /** More are being asked for. */
  | 'asking'
  /** Every clip on the server has been seen; it is fetching new ones. */
  | 'all-seen'
  /** The end of a list with an end: the saved shelf. */
  | 'that-is-all'
  /** The server did not answer. */
  | 'unreachable'

export type FeedState = { clips: Clip[]; page: number; end: ClipsEnd }

/** Chosen for the profile without end, or the whole of its saved shelf from one clip on. */
export type ClipSource = { kind: 'for-you' } | { kind: 'saved'; from: string }

/** More are asked for once this few are left below the one showing. */
const FEW_LEFT = 6
/** Few enough that a clip liked or passed over counts for the ones asked for soon after. */
const PAGE = 5
/** While every clip has been seen, how often the server is asked for new ones. */
const ASK_AGAIN_MS = 10_000
/** Enough to name every clip not yet reported; the server knows the rest. */
const MOST_HELD = 60

/** The clips one profile is turning through, the one it is on, and what it did to them. */
export class ClipFeed {
  readonly store = new Store<FeedState>({ clips: [], page: 0, end: 'asking' })

  private asking = false
  private showing = false
  private reported = ''
  private askAgain: number | undefined

  /** The clip the page was last left on, and where in it; none once another is turned to. */
  private left: { clipId: string; seconds: number } | null = null

  /** Counts up when the clips to come were chosen by what is no longer chosen. */
  private choice = 0
  /** The choice the clips held were last answered for. */
  private answered = 0
  private unsent: ClipWatch[] = []

  constructor(
    private readonly profile: string,
    private readonly source: ClipSource,
    private readonly server: ClipsRepository = clipsRepository,
  ) {}

  get current(): Clip | undefined {
    const { clips, page } = this.store.get()
    return clips[page]
  }

  setShowing(showing: boolean) {
    this.showing = showing
    window.clearTimeout(this.askAgain)
    if (!showing) return
    this.reportShown()
    void this.askIfFew()
  }

  /** `page` has been turned to, `watchedSeconds` after the last one was. */
  turnTo(page: number, watchedSeconds: number) {
    const { clips, page: from } = this.store.get()
    if (page === from || page < 0 || page > clips.length) return
    this.left = null
    if (clips[from]) this.report(clips[from], watchedSeconds)
    this.store.set({ page })
    this.reportShown()
    void this.askIfFew()
  }

  /** The clips stopped being shown, the current one this long watched and standing here. */
  leave(watchedSeconds: number, positionSeconds: number) {
    const clip = this.current
    if (!clip) return
    this.left = { clipId: clip.id, seconds: positionSeconds }
    this.report(clip, watchedSeconds)
  }

  /** Where a clip goes on from when the page is opened again: where it was left, or its start. */
  leftAt(clipId: string): number {
    return this.left?.clipId === clipId ? this.left.seconds : 0
  }

  retry() {
    void this.askIfFew()
  }

  /** What clips are chosen from has changed: those after the one on the screen are chosen again. */
  chooseAgain() {
    this.choice++
    this.asking = false
    void this.ask()
  }

  react(clip: Clip, reaction: Reaction) {
    void this.change((c) => c.id === clip.id, { reaction }, { reaction: clip.reaction }, () =>
      this.server.react(clip.id, reaction),
    )
    // The server gives no more of a channel disliked, unless it is followed.
    if (reaction !== 'dislike' || clip.followed || this.source.kind === 'saved') return
    const { clips, page } = this.store.get()
    this.store.set({ clips: clips.filter((c, i) => i <= page || c.handle !== clip.handle) })
    void this.askIfFew()
  }

  save(clip: Clip, saved: boolean) {
    void this.change((c) => c.id === clip.id, { saved }, { saved: clip.saved }, () => this.server.save(clip.id, saved))
  }

  /** Every clip of the channel says so, not only the one pressed. */
  follow(handle: string, followed: boolean): Promise<boolean> {
    return this.change((c) => c.handle === handle, { followed }, { followed: !followed }, () =>
      this.server.follow(handle, followed),
    )
  }

  /** Shown at once, and put back when the server would not have it. */
  private async change(
    which: (clip: Clip) => boolean,
    to: Partial<Clip>,
    back: Partial<Clip>,
    tell: () => Promise<void>,
  ): Promise<boolean> {
    const mark = (change: Partial<Clip>) =>
      this.store.set({ clips: this.store.get().clips.map((c) => (which(c) ? { ...c, ...change } : c)) })
    mark(to)
    try {
      await tell()
      return true
    } catch {
      mark(back)
      return false
    }
  }

  /** Seen from the moment it is turned to, should the browser be closed on it. */
  private reportShown() {
    const clip = this.current
    if (!clip || !this.showing || this.reported === clip.id) return
    this.reported = clip.id
    this.report(clip, 0)
  }

  /** Safe to repeat: the server keeps the longest. What did not reach it goes with the next one. */
  private report(clip: Clip, seconds: number) {
    const loops = clip.durationSeconds > 0 ? Math.floor(seconds / clip.durationSeconds) : 0
    const watches = [...this.unsent, { clipId: clip.id, seconds, loops }]
    this.unsent = []
    for (const watch of watches) {
      this.server.watched(watch, this.profile).catch((error: unknown) => {
        const refused = error instanceof HttpError && error.status < 500
        if (!refused) this.unsent.push(watch)
      })
    }
  }

  private async askIfFew() {
    const { clips, page, end } = this.store.get()
    if (this.asking || end === 'that-is-all') return
    if (this.answered === this.choice && clips.length - page > FEW_LEFT) return
    await this.ask()
  }

  private async ask() {
    const { choice } = this
    this.asking = true
    window.clearTimeout(this.askAgain)
    if (this.store.get().end === 'unreachable') this.store.set({ end: 'asking' })
    let end: ClipsEnd
    try {
      end = this.source.kind === 'saved' ? await this.askSaved(this.source.from) : await this.askNext(choice)
    } catch {
      end = 'unreachable'
    }
    if (choice !== this.choice) return
    this.asking = false
    this.store.set({ end })
    this.reportShown()
    if (end === 'all-seen' && this.showing) this.askAgain = window.setTimeout(() => void this.ask(), ASK_AGAIN_MS)
  }

  private async askNext(choice: number): Promise<ClipsEnd> {
    const more = await this.server.next(
      PAGE,
      this.kept(choice)
        .slice(-MOST_HELD)
        .map((c) => c.id),
    )
    if (choice !== this.choice) return 'asking'
    const kept = this.kept(choice)
    // The server may answer before it has heard of what is held here.
    const held = new Set(kept.map((c) => c.id))
    this.answered = choice
    this.store.set({ clips: [...kept, ...more.filter((c) => !held.has(c.id))] })
    return more.length > 0 ? 'asking' : 'all-seen'
  }

  private kept(choice: number): Clip[] {
    const { clips, page } = this.store.get()
    return choice === this.answered ? clips : clips.slice(0, page + 1)
  }

  private async askSaved(from: string): Promise<ClipsEnd> {
    const clips: Clip[] = []
    for (;;) {
      const more = await this.server.saved(clips.length)
      if (more.length === 0) break
      clips.push(...more)
    }
    this.store.set({ clips, page: Math.max(0, clips.findIndex((c) => c.id === from)) })
    return 'that-is-all'
  }
}

let kept: { profile: string; feed: ClipFeed } | null = null

/** The profile's own feed, the same one for as long as the browser is its: leaving the page loses no place. */
export function feedFor(profile: string): ClipFeed {
  if (kept?.profile !== profile) kept = { profile, feed: new ClipFeed(profile, { kind: 'for-you' }) }
  return kept.feed
}
