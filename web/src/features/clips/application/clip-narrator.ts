import type { SpokenLine } from '../domain/clip'
import type { Speech } from './clip-speech'

/** The clip being spoken over. */
export interface SpokenClip {
  readonly isHeard: boolean
  readonly positionSeconds: number
  /** As a share of the viewer's level. */
  setLoudness(share: number): void
}

export type VoiceLevels = { voice: number; duck: number }

/** Often enough that a line starts on time and is cut by the next one alone. */
export const TICK_MS = 100
/** Further than a player's clock steps back on its own. */
const GONE_BACK_SECONDS = 1

const lineAt = (lines: SpokenLine[], at: number) =>
  lines.find((line) => at >= line.startSeconds && at < line.startSeconds + line.durationSeconds)

/**
 * Says each line at its moment in the clip, the clip turned down under it.
 *
 * It looks at the playhead rather than setting a timer for each line: the list
 * grows as the server makes it, and a seek, a pause or the clip coming round
 * again needs nothing of its own.
 */
export class ClipNarrator {
  private lines: SpokenLine[] = []
  private saying: SpokenLine | null = null
  private last = 0
  /** The line made ready last: asked for once, one that fails is not asked for at every tick. */
  private readied = ''

  constructor(
    private readonly clip: SpokenClip,
    private readonly speech: Speech,
    private readonly levels: VoiceLevels,
  ) {}

  /** What there is to say so far; nothing at all stops it at once. */
  setLines(lines: SpokenLine[]) {
    this.lines = lines
    if (lines.length === 0) this.hush()
  }

  tick() {
    if (this.lines.length === 0) return
    if (!this.clip.isHeard) return this.hush()
    const at = this.clip.positionSeconds
    // Gone back into the line being said, it is said again: a clip comes round
    // to its start, and one line may be all there is in it.
    if (at < this.last - GONE_BACK_SECONDS) this.hush()
    this.last = at
    const due = lineAt(this.lines, at)
    if (!due) this.hush()
    else if (due.url !== this.saying?.url) this.say(due)
    const next = this.lines.find((line) => line.startSeconds > at)?.url ?? ''
    if (next && next !== this.readied) this.speech.prepare(next)
    this.readied = next
  }

  private say(line: SpokenLine) {
    this.saying = line
    this.clip.setLoudness(this.levels.duck)
    this.speech.speak(line.url, this.levels.voice)
  }

  hush() {
    if (!this.saying) return
    this.saying = null
    this.speech.silence()
    this.clip.setLoudness(1)
  }
}
