import { fetchVideoTranslation } from '@/features/watch/infrastructure/narration-cache'
import { choosingDoesSomething, type TranslationStyle } from '@/features/watch/domain/translation-style'
import { loadCaptions, saveCaptions } from '@/features/watch/application/caption-prefs'
import { loadNarrationPrefs, saveNarrationPrefs } from '@/features/watch/application/narration-prefs'
import { loadNarrationAudioPrefs } from '@/features/settings/application/settings-prefs'
import type { Clip, SpokenLine } from '../domain/clip'
import { clipSubtitles, isTranslated, storedSubtitles, type ClipSubtitles } from '../domain/captions'
import { readCues, type Cue } from '../domain/cues'
import { clipsRepository, type ClipsRepository } from '../infrastructure/clipsRepository'
import { loadClipStyle, saveClipStyle } from './clip-prefs'
import { Store } from './store'

/** What is written and said over the current clip. */
export type ReaderState = {
  /** The switch, whether or not this clip has anything to narrate. */
  narrating: boolean
  /** The browser's caption language; `clipSubtitles` says what it means for a clip. */
  captionLanguage: string | null
  style: TranslationStyle
  cues: Cue[]
  lines: SpokenLine[]
}

/** A clip flicked past in less than this asks the server for nothing. */
const SETTLE_MS = 300
const POLL_MS = 1_000
/** How many of the clips to come have their first lines made ready. */
const AHEAD = 3

type Pass = { videoId: string; style: TranslationStyle; voice: string; spoken: boolean }

const wait = (ms: number) => new Promise<void>((resolve) => window.setTimeout(resolve, ms))

/** What was asked, or null when the server did not answer. */
async function attempt<T>(ask: () => Promise<T>): Promise<T | null> {
  try {
    return await ask()
  } catch {
    return null
  }
}

/** A task and what it is of: asked for the same again it goes on, for another it is stopped. */
class Task {
  private key = ''
  private run = new AbortController()

  start(key: string, task: (signal: AbortSignal) => Promise<void>) {
    if (key === this.key) return
    this.key = key
    this.run.abort()
    this.run = new AbortController()
    if (key) void task(this.run.signal)
  }
}

/**
 * Reads the clips in Vietnamese, their subtitles and their narration, on the
 * switches the video player has. The server does the work, as it does for the
 * phone: a video's narration is this browser's own (`narration.ts`), and a
 * clip is over before that would have begun.
 */
export class ClipReader {
  readonly store: Store<ReaderState>

  private clip: Clip | null = null
  private coming: Clip[] = []
  private pass: Pass | null = null
  private track = ''
  private readonly voice = loadNarrationAudioPrefs().voice
  private readonly passing = new Task()
  private readonly loading = new Task()
  private readonly preparing = new Task()
  private readonly prepared = new Set<string>()

  constructor(private readonly server: ClipsRepository = clipsRepository) {
    this.store = new Store<ReaderState>({
      narrating: loadNarrationPrefs().speak,
      captionLanguage: loadCaptions(),
      style: loadClipStyle(),
      cues: [],
      lines: [],
    })
  }

  /** `clip` is on the screen, or none is. What was read of another is gone before this returns. */
  show(clip: Clip | null, coming: Clip[]) {
    if (clip?.id !== this.clip?.id) this.store.set({ cues: [], lines: [] })
    this.clip = clip
    this.coming = coming.slice(0, AHEAD)
    this.ask()
  }

  toggleNarration() {
    const narrating = !this.store.get().narrating
    saveNarrationPrefs({ speak: narrating })
    this.store.set({ narrating, lines: [] })
    this.ask()
  }

  chooseSubtitles(chosen: ClipSubtitles) {
    const captions = this.clip?.captions
    if (!captions) return
    const { captionLanguage } = this.store.get()
    const language = storedSubtitles(chosen, captionLanguage, captions)
    if (language === captionLanguage) return
    saveCaptions(language)
    this.store.set({ captionLanguage: language, cues: [] })
    this.ask()
  }

  chooseStyle(style: TranslationStyle) {
    if (style === this.store.get().style) return
    saveClipStyle(style)
    this.store.set({ style, lines: [] })
    this.ask()
  }

  /** Asks for what the clip showing needs, and for nothing it already has. */
  private ask() {
    const { narrating, captionLanguage, style } = this.store.get()
    const captions = this.clip?.captions ?? null
    const subtitles = captions ? clipSubtitles(captionLanguage, captions) : 'off'

    this.track = !captions || subtitles === 'off' ? '' : subtitles === 'original' ? captions.url : captions.vietnameseUrl
    this.loading.start(this.track, async (signal) => {
      await wait(SETTLE_MS)
      if (!signal.aborted) await this.load(this.track)
    })

    const { voice } = this
    this.pass =
      captions && isTranslated(captions) && (narrating || subtitles === 'vietnamese')
        ? { videoId: captions.videoId, style, voice, spoken: narrating }
        : null
    const { pass } = this
    this.passing.start(pass ? JSON.stringify(pass) : '', (signal) => this.follow(pass!, signal))

    const next = narrating ? this.coming.filter((c) => c.captions && isTranslated(c.captions)).map((c) => c.id) : []
    this.preparing.start(next.length ? JSON.stringify([next, style]) : '', async (signal) => {
      await wait(SETTLE_MS)
      for (const id of next) {
        const key = `${id} ${style}`
        if (signal.aborted || this.prepared.has(key)) continue
        this.prepared.add(key)
        await attempt(() => this.server.prepareSpeech(id, style, voice))
      }
    })
  }

  private async load(track: string) {
    const file = await attempt(() => this.server.captions(track))
    // Not there before the first translation of it is; the words shown stay.
    if (file !== null && track === this.track) this.store.set({ cues: readCues(file) })
  }

  private async follow(pass: Pass, signal: AbortSignal) {
    await wait(SETTLE_MS)
    if (signal.aborted) return
    if (!pass.spoken) {
      // Only to be read, and translated in this voice already: the file is there.
      const translation = await fetchVideoTranslation(pass.videoId)
      if (signal.aborted || (translation && !choosingDoesSomething(translation, pass.style))) return
    }
    let working = false
    signal.addEventListener('abort', () => {
      // Not one asked for again in another voice: a stop would reach that one.
      if (working && this.pass?.videoId !== pass.videoId) {
        void attempt(() => this.server.stopNarration(pass.videoId, pass.voice))
      }
    })
    let started = false
    let written = 0
    while (!signal.aborted) {
      if (!started) {
        working = true
        started = (await attempt(() => this.server.startNarration(pass.videoId, pass.style, pass.voice))) !== null
      }
      const now = started ? await attempt(() => this.server.narration(pass.videoId, pass.voice)) : null
      if (signal.aborted) return
      // The server restarted, and forgot it.
      if (now?.status === 'idle') started = false
      else if (now) {
        if (pass.spoken) this.store.set({ lines: now.lines })
        if (now.done > written && this.track) void this.load(this.track)
        written = now.done
        if (now.status === 'over') {
          working = false
          return
        }
      }
      await wait(POLL_MS)
    }
  }
}
