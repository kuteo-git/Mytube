import { describe, expect, it } from 'vitest'
import { pageStep, scrollEdges } from './scroll-edges'

describe('scrollEdges', () => {
  it('offers only forward at the start of a row longer than its window', () => {
    expect(scrollEdges(0, 1000, 2400)).toEqual({ back: false, forward: true })
  })

  it('offers both in the middle', () => {
    expect(scrollEdges(700, 1000, 2400)).toEqual({ back: true, forward: true })
  })

  it('offers only back at the end, a subpixel short counting as the end', () => {
    expect(scrollEdges(1399.5, 1000, 2400)).toEqual({ back: true, forward: false })
  })

  it('offers neither when everything fits', () => {
    expect(scrollEdges(0, 1000, 1000)).toEqual({ back: false, forward: false })
  })
})

describe('pageStep', () => {
  it('moves most of the window, never zero', () => {
    expect(pageStep(1000)).toBe(850)
    expect(pageStep(0)).toBe(1)
  })
})
