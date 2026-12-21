import { beforeEach, describe, expect, it } from 'vitest'
import { readSidebarExpanded, writeSidebarExpanded } from './sidebar-expanded'

describe('the rail as it was left', () => {
  beforeEach(() => window.localStorage.clear())

  it('is whole on a first visit', () => {
    expect(readSidebarExpanded()).toBe(true)
  })

  it('stays narrow once narrowed, and whole once widened again', () => {
    writeSidebarExpanded(false)
    expect(readSidebarExpanded()).toBe(false)
    writeSidebarExpanded(true)
    expect(readSidebarExpanded()).toBe(true)
  })
})
