import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ClipNarrator } from './clip-narrator'

const line = (startSeconds: number, durationSeconds: number, url: string) => ({ startSeconds, durationSeconds, url })
const clip = { isHeard: true, positionSeconds: 0, setLoudness: vi.fn<(share: number) => void>() }
const speech = {
  prepare: vi.fn<(url: string) => void>(),
  speak: vi.fn<(url: string, level: number) => void>(),
  silence: vi.fn<() => void>(),
}
let narrator: ClipNarrator
const at = (seconds: number) => {
  clip.positionSeconds = seconds
  narrator.tick()
}

beforeEach(() => {
  vi.clearAllMocks()
  Object.assign(clip, { isHeard: true, positionSeconds: 0 })
  narrator = new ClipNarrator(clip, speech, { voice: 0.5, duck: 0.4 })
  narrator.setLines([line(1, 2, 'a'), line(4, 2, 'b')])
})

describe('ClipNarrator', () => {
  it('says each line once at its moment, the clip turned down under it and up after', () => {
    at(0.5)
    expect(speech.speak).not.toHaveBeenCalled()
    expect(speech.prepare).toHaveBeenCalledWith('a')
    at(1.05)
    at(1.15)
    expect(speech.speak.mock.calls).toEqual([['a', 0.5]])
    expect(clip.setLoudness).toHaveBeenLastCalledWith(0.4)
    at(3.2)
    expect(clip.setLoudness).toHaveBeenLastCalledWith(1)
    at(4)
    expect(speech.speak).toHaveBeenLastCalledWith('b', 0.5)
  })

  it('makes the next line ready once, not at every look', () => {
    for (const seconds of [0.1, 0.2, 0.3]) at(seconds)
    expect(speech.prepare.mock.calls).toEqual([['a']])
    at(1.1)
    at(1.2)
    expect(speech.prepare.mock.calls).toEqual([['a'], ['b']])
  })

  it('is quiet while the clip stands still', () => {
    at(1.5)
    clip.isHeard = false
    at(1.5)
    expect(speech.silence).toHaveBeenCalled()
    expect(clip.setLoudness).toHaveBeenLastCalledWith(1)
  })

  it('says a line again when the clip comes round to it', () => {
    narrator.setLines([line(0, 10, 'only')])
    at(0.1)
    at(9.9)
    at(0.05)
    expect(speech.speak).toHaveBeenCalledTimes(2)
  })

  it('stops at once when there is nothing more to say', () => {
    at(1.5)
    narrator.setLines([])
    expect(speech.silence).toHaveBeenCalled()
    expect(clip.setLoudness).toHaveBeenLastCalledWith(1)
  })

  it('goes on with the line being said when more lines arrive', () => {
    at(1.5)
    narrator.setLines([line(1, 2, 'a'), line(4, 2, 'b'), line(7, 1, 'c')])
    at(1.6)
    expect(speech.speak).toHaveBeenCalledTimes(1)
  })
})
