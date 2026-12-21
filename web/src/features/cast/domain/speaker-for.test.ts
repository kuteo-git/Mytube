import { describe, expect, it } from 'vitest'
import { speakerFor, type CastSession } from './cast'

const session = (startedBy: string, state: CastSession['state'] = 'playing') =>
  ({ id: `${startedBy}-${state}`, startedBy, state, queue: [], currentIndex: 0 }) as unknown as CastSession

describe('the speaker a video chosen here plays on', () => {
  it("is this profile's cast while it runs", () => {
    expect(speakerFor([session('u_other'), session('u_me', 'paused')], 'u_me')?.id).toBe('u_me-paused')
  })

  it("is never another profile's cast", () => {
    expect(speakerFor([session('u_other')], 'u_me')).toBeUndefined()
  })

  it('is none once the cast has ended', () => {
    expect(speakerFor([session('u_me', 'ended')], 'u_me')).toBeUndefined()
  })
})
