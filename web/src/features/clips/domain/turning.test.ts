import { describe, expect, it } from 'vitest'
import { playerOf, WheelTurns } from './turning'

/** Feeds a wheel events `[ms, px]` and counts the turns it makes. */
function turns(events: [number, number][]): number[] {
  const wheel = new WheelTurns()
  return events.map(([ms, px]) => wheel.turn(ms, px)).filter((turn) => turn !== 0)
}

/** A trackpad's own rolling: up to `peak`, then dying down over `ms`, an event a frame. */
function flick(from: number, peak: number, ms: number, sign = 1): [number, number][] {
  const events: [number, number][] = [[from, 5 * sign], [from + 16, (peak / 2) * sign]]
  for (let t = 32; t < ms; t += 16) events.push([from + t, sign * Math.max(1, peak * Math.exp((-4 * t) / ms))])
  return events
}

describe('WheelTurns', () => {
  it('turns one clip for one notch of a mouse', () => {
    expect(turns([[0, 100]])).toEqual([1])
    expect(turns([[0, -100]])).toEqual([-1])
  })

  it('turns one clip for a flick, however long the trackpad rolls on', () => {
    expect(turns(flick(0, 120, 600))).toEqual([1])
    expect(turns(flick(0, 200, 1500))).toEqual([1])
  })

  it('hears a second flick over the rolling left from the first', () => {
    const first = flick(0, 120, 1500).filter(([ms]) => ms < 700)
    expect(turns([...first, ...flick(700, 160, 1500)])).toEqual([1, 1])
  })

  it('hears a flick the other way', () => {
    const first = flick(0, 120, 1500).filter(([ms]) => ms < 600)
    expect(turns([...first, ...flick(600, 120, 600, -1)])).toEqual([1, -1])
  })

  it('goes on turning while a mouse wheel is turned, at most once in 400 ms', () => {
    const notches = Array.from({ length: 13 }, (_, i): [number, number] => [i * 100, 100])
    expect(turns(notches)).toEqual([1, 1, 1, 1])
  })

  it('takes no notice of a hand resting on a trackpad', () => {
    expect(turns([[0, 1], [16, 2], [32, 3], [500, -2]])).toEqual([])
  })
})

it('gives any three pages in a row a player each', () => {
  expect([4, 5, 6].map(playerOf).sort()).toEqual([0, 1, 2])
})
