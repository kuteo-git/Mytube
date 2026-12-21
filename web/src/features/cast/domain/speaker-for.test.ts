import { describe, expect, it } from 'vitest'
import { speakerFor, withSession, type CastSession } from './cast'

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

describe('a session a command answered with', () => {
  it('is this profile\'s speaker at once, before the list is asked again', () => {
    // Choosing another video starts a new session and ends the old one as
    // `replaced`; the list read before still shows the old one playing.
    const old = { ...session('u_me'), id: 'old' }
    const started = { ...session('u_me'), id: 'new' }
    expect(speakerFor(withSession([old], started), 'u_me')?.id).toBe('new')
  })

  it('replaces the listed one with the same id', () => {
    const before = session('u_me')
    const after = { ...before, state: 'ended' } as CastSession
    expect(withSession([before], after)).toEqual([after])
  })
})
