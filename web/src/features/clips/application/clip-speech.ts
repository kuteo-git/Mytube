import { getAudioContext, onAudioGraphChanged, resumeAudio } from '@/features/watch/application/audio-graph'
import { connectOutput } from '@/features/watch/application/narration'

/** The voice over a clip: one line at a time. */
export interface Speech {
  /** Fetches a line not due yet, so it can start on time. */
  prepare(url: string): void
  /** Says a line; whatever is being said gives way. */
  speak(url: string, level: number): void
  silence(): void
}

/** A clip has a few dozen lines at most, and comes round to them again. */
const MOST_KEPT = 60

/**
 * Lines through the page's audio context rather than an element of their own:
 * a phone would ask for a press before each one.
 */
export class WebSpeech implements Speech {
  private readonly sounds = new Map<string, Promise<AudioBuffer | null>>()
  private readonly forget: () => void
  private bus: GainNode | null = null
  private saying: AudioBufferSourceNode | null = null
  /** The line asked for last: one fetched too late is not said over it. */
  private wanted = ''

  constructor() {
    this.forget = onAudioGraphChanged(() => {
      this.silence()
      this.bus = null
    })
  }

  close() {
    this.forget()
    this.silence()
  }

  prepare(url: string) {
    void this.sound(url)
  }

  speak(url: string, level: number) {
    this.silence()
    this.wanted = url
    resumeAudio()
    void this.sound(url).then((sound) => {
      const ctx = getAudioContext()
      if (!sound || !ctx || this.wanted !== url || this.saying) return
      if (!this.bus) {
        this.bus = ctx.createGain()
        connectOutput(ctx, this.bus)
      }
      this.bus.gain.value = level
      this.saying = ctx.createBufferSource()
      this.saying.buffer = sound
      this.saying.connect(this.bus)
      this.saying.start()
    })
  }

  silence() {
    this.wanted = ''
    this.saying?.stop()
    this.saying?.disconnect()
    this.saying = null
  }

  private sound(url: string): Promise<AudioBuffer | null> {
    const kept = this.sounds.get(url)
    if (kept) return kept
    const ctx = getAudioContext()
    const sound = fetch(url)
      .then((response) => (response.ok && ctx ? response.arrayBuffer() : null))
      .then((bytes) => (bytes && ctx ? ctx.decodeAudioData(bytes) : null))
      .catch(() => null)
    this.sounds.set(url, sound)
    // One that did not come is asked for again the next time round.
    void sound.then((got) => got ?? this.sounds.delete(url))
    if (this.sounds.size > MOST_KEPT) this.sounds.delete(this.sounds.keys().next().value!)
    return sound
  }
}
