/** The clip before, the one showing and the next each have a player. */
export const PLAYERS = 3

/** The player a page is drawn by: any three pages in a row have one each. */
export function playerOf(page: number): number {
  return page % PLAYERS
}

/** What moves less than this is a hand resting on a trackpad. */
const LEAST_PX = 4
/** A trackpad's own rolling comes every frame; a mouse's notches and a new push come after a gap. */
const QUIET_MS = 80
/** Shorter than this after a turn, whatever comes belongs to it. */
const TURN_MS = 400
/** A push on top of the rolling left from the last one: this much more than it had died down to. */
const RISE = 1.5
const RISE_LEAST_PX = 20

/**
 * One roll of the wheel is one clip.
 *
 * A trackpad goes on rolling by itself for a second or more after the fingers
 * have left it, and native snapping reads that as several pages; a single notch
 * of a mouse is too short for it to turn at all.
 */
export class WheelTurns {
  private lastEvent = -Infinity
  private lastTurn = -Infinity
  private direction = 0
  private lowest = Infinity

  /** -1, 0 or 1: how far to turn for an event at `time` ms that moved `px`. */
  turn(time: number, px: number): -1 | 0 | 1 {
    const quiet = time - this.lastEvent > QUIET_MS
    this.lastEvent = time
    const size = Math.abs(px)
    if (size < LEAST_PX) return 0
    const direction = px > 0 ? 1 : -1
    if (time - this.lastTurn < TURN_MS) return 0
    const pushed = size >= RISE_LEAST_PX && size >= RISE * this.lowest
    if (!quiet && direction === this.direction && !pushed) {
      this.lowest = Math.min(this.lowest, size)
      return 0
    }
    this.lastTurn = time
    this.direction = direction
    this.lowest = Infinity
    return direction
  }
}
