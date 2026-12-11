import { describe, expect, it } from 'vitest'
import {
  type StyleProgress,
  type VideoTranslation,
  choosingDoesSomething,
  isTranslationStyle,
  partialPercent,
  stylePartition,
} from './translation-style'

const row = (translated: number, total: number): StyleProgress => ({ id: 'lay', translated, total })

describe('stylePartition', () => {
  it('keeps the draft in the partition every translation lived in before styles', () => {
    expect(stylePartition('m1', 'draft')).toBe('omniroute:m1')
  })

  it('names a voice after itself, so a new model keeps its work', () => {
    expect(stylePartition('m1', 'bua')).toBe('style:bua')
    expect(stylePartition('other-model', 'bua')).toBe('style:bua')
  })

  it('has one partition whatever the style when no model is set yet', () => {
    expect(stylePartition('', 'draft')).toBe('omniroute')
  })
})

describe('partialPercent', () => {
  it('marks only a voice left half done', () => {
    expect(partialPercent(row(5, 10))).toBe(50)
    expect(partialPercent(row(0, 10)), 'not begun').toBeNull()
    expect(partialPercent(row(10, 10)), 'complete').toBeNull()
    expect(partialPercent(row(0, 0)), 'nothing to translate').toBeNull()
  })

  it('never reads 100 for a voice that is not finished', () => {
    expect(partialPercent(row(999, 1000))).toBe(99)
    expect(partialPercent(row(1, 1000))).toBe(0)
  })

  it('is not fooled by a count above the total', () => {
    expect(partialPercent(row(12, 10))).toBeNull()
  })
})

describe('choosingDoesSomething', () => {
  const answer = (style: VideoTranslation['style'], lay: StyleProgress): VideoTranslation => ({
    style,
    translates: true,
    styles: [lay],
  })

  it('asks for nothing when the style in use already has every line', () => {
    expect(choosingDoesSomething(answer('lay', row(10, 10)), 'lay')).toBe(false)
  })

  it('continues the style in use when it is left half done', () => {
    expect(choosingDoesSomething(answer('lay', row(4, 10)), 'lay')).toBe(true)
  })

  it('always acts on a style that is not the one in use, however complete it is', () => {
    expect(choosingDoesSomething(answer('draft', row(10, 10)), 'lay')).toBe(true)
  })

  it('acts when the style in use has no row to say it is complete', () => {
    expect(choosingDoesSomething({ style: 'lay', translates: true, styles: [] }, 'lay')).toBe(true)
  })
})

describe('isTranslationStyle', () => {
  it('knows the four ids and nothing else', () => {
    for (const id of ['draft', 'chuan', 'lay', 'bua']) expect(isTranslationStyle(id)).toBe(true)
    for (const bad of ['loud', '', 'Draft', null, undefined, 3]) expect(isTranslationStyle(bad)).toBe(false)
  })
})
