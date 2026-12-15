import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { VOICE_SAMPLE_EVENT, voiceRows } from '@/features/settings/application/voice-sample'
import { VoicePicker } from './VoicePicker'

vi.mock('@/features/settings/application/queries', () => ({
  useVoices: () => ({ data: { default: 'Đức Trí', voices: ['Ngọc Linh', 'Đức Trí', 'Adam', 'Mai Anh'] } }),
}))

class FakeAudio {
  static made: FakeAudio[] = []
  oncanplaythrough: (() => void) | null = null
  onended: (() => void) | null = null
  onerror: (() => void) | null = null
  played = false
  paused = false
  constructor(public src: string) {
    FakeAudio.made.push(this)
  }
  load() {}
  play() {
    this.played = true
    return Promise.resolve()
  }
  pause() {
    this.paused = true
  }
}

beforeEach(() => {
  FakeAudio.made = []
  vi.stubGlobal('Audio', FakeAudio)
})
afterEach(() => vi.unstubAllGlobals())

describe('voiceRows', () => {
  it('puts the default first, then a chosen voice no longer listed, then the rest by name', () => {
    expect(voiceRows(['Ngọc Linh', 'Đức Trí', 'Adam'], 'Lê Yến')).toEqual([
      { voice: '', listed: true },
      { voice: 'Lê Yến', listed: false },
      { voice: 'Adam', listed: true },
      { voice: 'Đức Trí', listed: true },
      { voice: 'Ngọc Linh', listed: true },
    ])
  })
})

describe('VoicePicker', () => {
  it('chooses a voice from the list', () => {
    const onChange = vi.fn()
    render(<VoicePicker value="" onChange={onChange} />)
    fireEvent.click(screen.getByRole('button', { name: 'Voice' }))
    fireEvent.click(screen.getByRole('button', { name: 'Mai Anh' }))
    expect(onChange).toHaveBeenCalledWith('Mai Anh')
  })

  it('plays a sample, pausing the video only once it can be heard, and stops it on a second press', () => {
    const paused = vi.fn()
    window.addEventListener(VOICE_SAMPLE_EVENT, paused)
    render(<VoicePicker value="" onChange={() => {}} />)
    fireEvent.click(screen.getByRole('button', { name: 'Voice' }))

    fireEvent.click(screen.getByRole('button', { name: 'Play Mai Anh' }))
    const clip = FakeAudio.made[0]
    expect(clip.src).toBe('/api/tts/voices/sample?voice=Mai%20Anh')
    expect(paused).not.toHaveBeenCalled()

    clip.oncanplaythrough?.()
    expect(paused).toHaveBeenCalledTimes(1)
    expect(clip.played).toBe(true)

    fireEvent.click(screen.getByRole('button', { name: 'Stop sample' }))
    expect(clip.paused).toBe(true)
    window.removeEventListener(VOICE_SAMPLE_EVENT, paused)
  })

  it("plays the household's default for the default row", () => {
    render(<VoicePicker value="" onChange={() => {}} />)
    fireEvent.click(screen.getByRole('button', { name: 'Voice' }))
    fireEvent.click(screen.getByRole('button', { name: 'Play Default (Đức Trí)' }))
    expect(FakeAudio.made[0].src).toBe('/api/tts/voices/sample?voice=%C4%90%E1%BB%A9c%20Tr%C3%AD')
  })
})
