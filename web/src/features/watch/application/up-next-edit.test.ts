import { describe, expect, it } from 'vitest'
import { arranged, moving, removing, type UpNextEdit } from './up-next-edit'

const v = (id: string) => ({ id })
const ids = (list: { id: string }[]) => list.map((x) => x.id)

describe('up next as somebody arranged it', () => {
  it('is the list itself until it is touched', () => {
    expect(ids(arranged([v('a'), v('b')], undefined))).toEqual(['a', 'b'])
  })

  it('puts a dragged row where it was dropped', () => {
    const shown = [v('a'), v('b'), v('c')]
    expect(ids(arranged(shown, moving(undefined, shown, 2, 0)))).toEqual(['c', 'a', 'b'])
  })

  it('never shows a removed row again, however the list comes back', () => {
    const shown = [v('a'), v('b'), v('c')]
    const edit = removing(undefined, shown, 1)
    expect(ids(arranged(shown, edit))).toEqual(['a', 'c'])
    expect(ids(arranged([v('b'), v('c'), v('a')], edit))).toEqual(['a', 'c'])
  })

  it('keeps its arrangement when the list grows a page, the new rows after it', () => {
    const shown = [v('a'), v('b')]
    const edit = moving(undefined, shown, 1, 0)
    expect(ids(arranged([v('a'), v('b'), v('c'), v('d')], edit))).toEqual(['b', 'a', 'c', 'd'])
  })

  it('remembers what was taken away through a later move', () => {
    const shown = [v('a'), v('b'), v('c'), v('d')]
    let edit: UpNextEdit | undefined = removing(undefined, shown, 0)
    edit = moving(edit, arranged(shown, edit), 2, 0)
    expect(ids(arranged(shown, edit))).toEqual(['d', 'b', 'c'])
  })

  it('takes a row away that is not there as nothing', () => {
    const shown = [v('a')]
    expect(ids(arranged(shown, removing(undefined, shown, 5)))).toEqual(['a'])
  })
})
