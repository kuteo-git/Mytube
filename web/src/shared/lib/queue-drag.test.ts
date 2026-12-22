import { describe, expect, it } from 'vitest'
import { edgeScrollStep, moved, queueDropIndex, queueKeys } from './queue-drag'

describe('a held row of a queue', () => {
  it('takes the next place past half a row, and never leaves the list', () => {
    expect(queueDropIndex(2, 40, 100, 6)).toBe(2)
    expect(queueDropIndex(2, 60, 100, 6)).toBe(3)
    expect(queueDropIndex(2, -160, 100, 6)).toBe(0)
    expect(queueDropIndex(2, 900, 100, 6)).toBe(5)
    expect(queueDropIndex(2, 300, 0, 6)).toBe(2)
  })

  it('scrolls the list only near an edge, faster the further in', () => {
    expect(edgeScrollStep(300, 0, 1000, 72, 18)).toBe(0)
    expect(edgeScrollStep(36, 0, 1000, 72, 18)).toBe(-9)
    expect(edgeScrollStep(-50, 0, 1000, 72, 18)).toBe(-18)
    expect(edgeScrollStep(964, 0, 1000, 72, 18)).toBe(9)
  })

  it('moves one item and keeps the rest in their order', () => {
    expect(moved(['a', 'b', 'c', 'd'], 0, 2)).toEqual(['b', 'c', 'a', 'd'])
    expect(moved(['a', 'b', 'c', 'd'], 3, 1)).toEqual(['a', 'd', 'b', 'c'])
    expect(moved(['a', 'b'], 1, 1)).toEqual(['a', 'b'])
  })

  it('keys the same video queued twice apart, by which time it is', () => {
    expect(queueKeys(['a', 'b', 'a'], (x) => x)).toEqual(['a#0', 'b#0', 'a#1'])
  })
})
