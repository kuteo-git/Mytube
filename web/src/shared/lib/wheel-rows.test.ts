import { afterEach, describe, expect, it, vi } from 'vitest'
import { installWheelRows, sidewaysStep } from './wheel-rows'

describe('sidewaysStep', () => {
  const row = { scrollLeft: 0, clientWidth: 1000, scrollWidth: 2400 }

  it('turns a mouse wheel down into a move forward along the row', () => {
    expect(sidewaysStep({ dx: 0, dy: 100, shift: false }, row)).toBe(100)
  })

  it('turns a wheel up into a move back once the row has moved', () => {
    expect(sidewaysStep({ dx: 0, dy: -100, shift: false }, { ...row, scrollLeft: 700 })).toBe(-100)
  })

  it('hands the wheel to the page at the end the wheel points past', () => {
    expect(sidewaysStep({ dx: 0, dy: -100, shift: false }, row)).toBe(0)
    expect(sidewaysStep({ dx: 0, dy: 100, shift: false }, { ...row, scrollLeft: 1399.5 })).toBe(0)
  })

  it('leaves a sideways swipe and a shifted wheel to the browser', () => {
    expect(sidewaysStep({ dx: 80, dy: 20, shift: false }, row)).toBe(0)
    expect(sidewaysStep({ dx: 0, dy: 100, shift: true }, row)).toBe(0)
  })

  it('does nothing for a row that fits', () => {
    expect(sidewaysStep({ dx: 0, dy: 100, shift: false }, { ...row, scrollWidth: 1000 })).toBe(0)
  })
})

describe('installWheelRows', () => {
  let remove: (() => void) | null = null
  afterEach(() => {
    remove?.()
    document.body.innerHTML = ''
  })

  function sideways(): { row: HTMLDivElement; card: HTMLDivElement } {
    const row = document.createElement('div')
    row.style.overflowX = 'auto'
    Object.defineProperty(row, 'clientWidth', { value: 1000 })
    Object.defineProperty(row, 'scrollWidth', { value: 2400 })
    const card = document.createElement('div')
    row.appendChild(card)
    document.body.appendChild(row)
    return { row, card }
  }

  it('moves the row under the pointer and keeps the page still', () => {
    remove = installWheelRows(window)
    const { row, card } = sideways()
    const wheel = new WheelEvent('wheel', { deltaY: 120, bubbles: true, cancelable: true })
    card.dispatchEvent(wheel)
    expect(row.scrollLeft).toBe(120)
    expect(wheel.defaultPrevented).toBe(true)
  })

  it('moves a row that snaps to its cards, and lets it snap again once the wheel rests', () => {
    // A snapping row pulled each small step back to the card it was on: Continue watching never moved.
    vi.useFakeTimers()
    remove = installWheelRows(window)
    const { row, card } = sideways()
    row.style.scrollSnapType = 'x proximity'
    card.dispatchEvent(new WheelEvent('wheel', { deltaY: 120, bubbles: true, cancelable: true }))
    expect(row.style.scrollSnapType).toBe('none')
    expect(row.scrollLeft).toBe(120)
    vi.advanceTimersByTime(1000)
    expect(row.style.scrollSnapType).toBe('x proximity')
    vi.useRealTimers()
  })

  it('lets the page scroll when the pointer is over no sideways row', () => {
    remove = installWheelRows(window)
    const plain = document.createElement('div')
    document.body.appendChild(plain)
    const wheel = new WheelEvent('wheel', { deltaY: 120, bubbles: true, cancelable: true })
    plain.dispatchEvent(wheel)
    expect(wheel.defaultPrevented).toBe(false)
  })
})
