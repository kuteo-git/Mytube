import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { BANDS } from './eq-presets'

/**
 * A stand-in for Web Audio, recording what was built and what it was connected
 * to. Only the parts `audio-graph.ts` touches, and one behaviour copied
 * faithfully on purpose: `createMediaElementSource` throws the second time it is
 * handed the same element, which is what the module's once-per-element rule
 * exists to avoid.
 */
class FakeParam {
  value = 0
  targets: number[] = []
  setTargetAtTime(value: number) {
    this.value = value
    this.targets.push(value)
  }
  setValueAtTime(value: number) {
    this.value = value
  }
}

class FakeNode {
  outputs: FakeNode[] = []
  connect(node: FakeNode) {
    this.outputs.push(node)
    return node
  }
  disconnect() {
    this.outputs = []
  }
}

class FakeGain extends FakeNode {
  gain = new FakeParam()
}

class FakeFilter extends FakeNode {
  type = ''
  frequency = new FakeParam()
  Q = new FakeParam()
  gain = new FakeParam()
}

class FakeConvolver extends FakeNode {
  buffer: unknown = null
  normalize = true
}

class FakeContext {
  static sources = new Set<unknown>()
  static gains: FakeGain[] = []
  static filters: FakeFilter[] = []
  static convolvers: FakeConvolver[] = []
  static buffersBuilt = 0

  state: AudioContextState = 'suspended'
  currentTime = 0
  sampleRate = 48000
  destination = new FakeNode()
  resume = vi.fn(async () => {
    this.state = 'running'
  })
  addEventListener = vi.fn()
  close = vi.fn(async () => {
    this.state = 'closed'
  })

  createGain() {
    const g = new FakeGain()
    FakeContext.gains.push(g)
    return g
  }
  createConvolver() {
    const c = new FakeConvolver()
    FakeContext.convolvers.push(c)
    return c
  }
  createBuffer(channels: number, length: number, rate: number) {
    FakeContext.buffersBuilt++
    const data = Array.from({ length: channels }, () => new Float32Array(length))
    return {
      numberOfChannels: channels,
      length,
      sampleRate: rate,
      duration: length / rate,
      getChannelData: (i: number) => data[i],
    }
  }
  createBiquadFilter() {
    const f = new FakeFilter()
    FakeContext.filters.push(f)
    return f
  }
  createMediaElementSource(el: unknown) {
    if (FakeContext.sources.has(el)) {
      throw new Error('already connected')
    }
    FakeContext.sources.add(el)
    return new FakeNode()
  }
}

async function loadModule() {
  vi.resetModules()
  FakeContext.sources = new Set()
  FakeContext.gains = []
  FakeContext.filters = []
  FakeContext.convolvers = []
  FakeContext.buffersBuilt = 0
  vi.stubGlobal('AudioContext', FakeContext)
  return import('./audio-graph')
}

function media(): HTMLMediaElement {
  return document.createElement('video')
}

beforeEach(() => {
  vi.unstubAllGlobals()
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('the graph', () => {
  it('builds one filter per band, in the order the bands are declared', async () => {
    const { getAudioContext } = await loadModule()
    getAudioContext()
    expect(FakeContext.filters).toHaveLength(BANDS.length)
    expect(FakeContext.filters.map((f) => f.type)).toEqual(BANDS.map((b) => b.kind))
    expect(FakeContext.filters.map((f) => f.frequency.value)).toEqual(
      BANDS.map((b) => b.frequency),
    )
  })

  it('starts transparent, so switching the equaliser on cannot be what breaks it', async () => {
    const { getAudioContext } = await loadModule()
    getAudioContext()
    expect(FakeContext.filters.every((f) => f.gain.value === 0)).toBe(true)
  })

  it('keeps one context across calls', async () => {
    const { getAudioContext } = await loadModule()
    expect(getAudioContext()).toBe(getAudioContext())
  })
})

describe('attachElement', () => {
  it('routes an element exactly once, however often it is asked', async () => {
    // The invariant the whole design rests on. `createMediaElementSource` throws
    // on a second call for one element and cannot be undone, and this is called
    // from an effect in a component that re-renders freely — so a guard that
    // failed here would take the player's sound out and there would be no way
    // back short of a reload.
    const { attachElement } = await loadModule()
    const el = media()
    expect(attachElement(el)).toBe(true)
    expect(attachElement(el)).toBe(true)
    expect(attachElement(el)).toBe(true)
    expect(FakeContext.sources.size).toBe(1)
  })

  it('routes both layers separately', async () => {
    const { attachElement, isAttached } = await loadModule()
    const a = media()
    const b = media()
    attachElement(a)
    attachElement(b)
    expect(FakeContext.sources.size).toBe(2)
    expect(isAttached(a)).toBe(true)
    expect(isAttached(b)).toBe(true)
  })

  it('starts an element silent, so a hidden layer is never heard on the way in', async () => {
    const { attachElement } = await loadModule()
    attachElement(media())
    const elementGain = FakeContext.gains[FakeContext.gains.length - 1]
    expect(elementGain.gain.value).toBe(0)
  })

  it('reports nothing attached when there is no Web Audio at all', async () => {
    // The player reads this to decide whether the volume slider drives a gain
    // node or the element's own volume. Getting it wrong on a television with no
    // Web Audio means a volume control that does nothing.
    vi.resetModules()
    vi.stubGlobal('AudioContext', undefined)
    vi.stubGlobal('webkitAudioContext', undefined)
    const { attachElement, isAttached, getAudioContext } = await import('./audio-graph')
    const el = media()
    expect(attachElement(el)).toBe(false)
    expect(isAttached(el)).toBe(false)
    expect(getAudioContext()).toBeNull()
  })

  it('says no to nothing', async () => {
    const { attachElement, isAttached } = await loadModule()
    expect(attachElement(null)).toBe(false)
    expect(isAttached(undefined)).toBe(false)
  })
})

describe('setElementGain', () => {
  it('gives each layer its own level', async () => {
    const { attachElement, setElementGain } = await loadModule()
    const front = media()
    const hidden = media()
    attachElement(front)
    const frontGain = FakeContext.gains[FakeContext.gains.length - 1]
    attachElement(hidden)
    const hiddenGain = FakeContext.gains[FakeContext.gains.length - 1]

    setElementGain(front, 0.8)
    setElementGain(hidden, 0)

    expect(frontGain.gain.value).toBeCloseTo(0.8)
    expect(hiddenGain.gain.value).toBe(0)
  })

  it('refuses a level below silence', async () => {
    const { attachElement, setElementGain } = await loadModule()
    const el = media()
    attachElement(el)
    const gain = FakeContext.gains[FakeContext.gains.length - 1]
    setElementGain(el, -2)
    expect(gain.gain.value).toBe(0)
  })

  it('ignores an element that never made it into the graph', async () => {
    const { setElementGain, getAudioContext } = await loadModule()
    getAudioContext()
    expect(() => setElementGain(media(), 0.5)).not.toThrow()
  })
})

describe('applyEq', () => {
  it('writes each band to its own filter', async () => {
    const { getAudioContext, applyEq } = await loadModule()
    getAudioContext()
    const gains = BANDS.map((_, i) => i - 4)
    applyEq({ enabled: true, gains, preamp: -6, preset: 'custom' })
    expect(FakeContext.filters.map((f) => f.gain.value)).toEqual(gains)
  })

  it('flattens every band when switched off rather than rerouting anything', async () => {
    // "Off" and "on, flat" are deliberately the same signal path — see
    // buildGraph. If this ever started disconnecting nodes, the two states could
    // fail differently and the working one would hide the broken one.
    const { getAudioContext, applyEq } = await loadModule()
    getAudioContext()
    applyEq({ enabled: true, gains: BANDS.map(() => 8), preamp: -8, preset: 'custom' })
    applyEq({ enabled: false, gains: BANDS.map(() => 8), preamp: -8, preset: 'custom' })
    expect(FakeContext.filters.every((f) => f.gain.value === 0)).toBe(true)
  })

  it('turns the preamp into a linear multiplier', async () => {
    const { getAudioContext, applyEq } = await loadModule()
    getAudioContext()
    // Second gain the graph builds, after eqInput. It used to be the last one,
    // until the reverb added dry and wet behind it.
    const preamp = FakeContext.gains[1]
    applyEq({ enabled: true, gains: BANDS.map(() => 0), preamp: -6, preset: 'custom' })
    expect(preamp.gain.value).toBeCloseTo(0.501, 3)
  })

  it('does nothing at all before a graph exists', async () => {
    const { applyEq } = await loadModule()
    expect(() =>
      applyEq({ enabled: true, gains: BANDS.map(() => 3), preamp: 0, preset: 'custom' }),
    ).not.toThrow()
    expect(FakeContext.filters).toHaveLength(0)
  })
})

describe('resumeAudio', () => {
  it('asks a suspended context to start', async () => {
    const { getAudioContext, resumeAudio } = await loadModule()
    const ctx = getAudioContext() as unknown as FakeContext
    resumeAudio()
    expect(ctx.resume).toHaveBeenCalled()
  })

  it('does not pester one that is already running', async () => {
    const { getAudioContext, resumeAudio } = await loadModule()
    const ctx = getAudioContext() as unknown as FakeContext
    ctx.state = 'running'
    resumeAudio()
    expect(ctx.resume).not.toHaveBeenCalled()
  })

  it('is safe before anything built a context', async () => {
    const { resumeAudio } = await loadModule()
    expect(() => resumeAudio()).not.toThrow()
  })
})

describe('applyReverb', () => {
  const room = { enabled: true, preset: 'hall' as const, wet: 0.4 }

  /**
   * The dry and wet gains, by the order the graph builds them in:
   * eqInput, preamp, dry, wet — element gains are appended after those.
   */
  const mixGains = () => ({ dry: FakeContext.gains[2], wet: FakeContext.gains[3] })

  it('crossfades dry against wet so the two always sum to one', async () => {
    const { getAudioContext, applyReverb } = await loadModule()
    getAudioContext()
    const convolver = FakeContext.convolvers[0]
    applyReverb(room)
    expect(convolver.buffer).not.toBeNull()
    const { dry, wet } = mixGains()
    expect(wet.gain.value).toBeCloseTo(0.4)
    expect(dry.gain.value).toBeCloseTo(0.6)
  })

  it('goes fully dry when switched off', async () => {
    const { getAudioContext, applyReverb } = await loadModule()
    getAudioContext()
    applyReverb(room)
    applyReverb({ ...room, enabled: false })
    const { dry, wet } = mixGains()
    expect(wet.gain.value).toBe(0)
    expect(dry.gain.value).toBe(1)
  })

  it('builds each impulse response once and keeps it', async () => {
    // Seconds of stereo audio filled a sample at a time. Affordable when
    // somebody picks a room; not affordable on every drag of the wet slider.
    const { getAudioContext, applyReverb } = await loadModule()
    getAudioContext()
    applyReverb(room)
    const afterFirst = FakeContext.buffersBuilt
    applyReverb({ ...room, wet: 0.5 })
    applyReverb({ ...room, wet: 0.6 })
    expect(FakeContext.buffersBuilt).toBe(afterFirst)
  })

  it('builds a second response for a second room', async () => {
    const { getAudioContext, applyReverb } = await loadModule()
    getAudioContext()
    applyReverb(room)
    const afterFirst = FakeContext.buffersBuilt
    applyReverb({ ...room, preset: 'cathedral' })
    expect(FakeContext.buffersBuilt).toBeGreaterThan(afterFirst)
  })

  it('loads no response at all until a room is chosen', async () => {
    // A convolver holding a buffer convolves whatever reaches it even at zero
    // wet gain, which is the one cost in this graph worth avoiding on a TV.
    const { getAudioContext, applyReverb } = await loadModule()
    getAudioContext()
    applyReverb({ enabled: false, preset: 'room', wet: 0.25 })
    expect(FakeContext.convolvers[0].buffer).toBeNull()
    expect(FakeContext.buffersBuilt).toBe(0)
  })

  it('ignores a room that no longer exists rather than throwing', async () => {
    const { getAudioContext, applyReverb } = await loadModule()
    getAudioContext()
    applyReverb({ enabled: true, preset: 'cavern' as never, wet: 0.5 })
    expect(FakeContext.convolvers[0].buffer).toBeNull()
  })

  it('does nothing at all before a graph exists', async () => {
    const { applyReverb } = await loadModule()
    expect(() => applyReverb(room)).not.toThrow()
    expect(FakeContext.convolvers).toHaveLength(0)
  })
})

describe('the clock watch', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  // Measured on an iPhone, 2026-12-21: every tap that started the context was
  // followed 0.1 s later by "audio clock stopped" at 0.08 s, and the context
  // just started was thrown away for a new one born suspended. The video,
  // routed through it, stayed at 0:00 however often play was pressed.
  it('does not take a context started a moment ago for a dead one', async () => {
    const { getAudioContext } = await loadModule()
    const ctx = getAudioContext() as unknown as FakeContext
    vi.advanceTimersByTime(2000)
    vi.advanceTimersByTime(1900)
    ctx.state = 'running'
    ctx.currentTime = 0.08
    vi.advanceTimersByTime(100)
    expect(ctx.close).not.toHaveBeenCalled()
    expect(getAudioContext()).toBe(ctx)
  })

  it('still replaces a running context whose clock has stopped', async () => {
    const { getAudioContext } = await loadModule()
    const ctx = getAudioContext() as unknown as FakeContext
    ctx.state = 'running'
    ctx.currentTime = 53
    vi.advanceTimersByTime(2000)
    vi.advanceTimersByTime(2000)
    expect(ctx.close).toHaveBeenCalled()
    expect(getAudioContext()).not.toBe(ctx)
  })

  it('leaves a running context whose clock moves', async () => {
    const { getAudioContext } = await loadModule()
    const ctx = getAudioContext() as unknown as FakeContext
    ctx.state = 'running'
    for (let i = 0; i < 5; i++) {
      ctx.currentTime += 2
      vi.advanceTimersByTime(2000)
    }
    expect(ctx.close).not.toHaveBeenCalled()
  })
})
