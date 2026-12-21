import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { CommentSection } from './CommentSection'

const asked = vi.hoisted(() => ({ listing: [] as boolean[], fetch: vi.fn() }))

vi.mock('@/features/catalog/application/queries', () => ({
  useComments: (_id: string, open: boolean) => {
    asked.listing.push(open)
    return open
      ? { data: { comments: [], totalCount: 0 }, isPending: false, fetchNextPage: vi.fn(), hasNextPage: false, isFetchingNextPage: false }
      : { data: undefined, isPending: true, fetchNextPage: vi.fn(), hasNextPage: false, isFetchingNextPage: false }
  },
  useFetchComments: () => ({ mutate: asked.fetch, isPending: false, isError: false, data: undefined }),
}))

describe('the comments under a video', () => {
  beforeEach(() => {
    asked.listing = []
    asked.fetch.mockClear()
  })

  it('asks for nothing until the heading is pressed, as on the phone', () => {
    render(<CommentSection videoId="v" />)
    expect(asked.listing.every((open) => open === false)).toBe(true)
    expect(asked.fetch).not.toHaveBeenCalled()
    const heading = screen.getByRole('button', { name: /comments/i })
    expect(heading.getAttribute('aria-expanded')).toBe('false')

    fireEvent.click(heading)
    expect(asked.listing.at(-1)).toBe(true)
    expect(asked.fetch).toHaveBeenCalledTimes(1)
    expect(heading.getAttribute('aria-expanded')).toBe('true')
  })

  it('folds again without asking YouTube a second time', () => {
    render(<CommentSection videoId="v" />)
    const heading = screen.getByRole('button', { name: /comments/i })
    fireEvent.click(heading)
    fireEvent.click(heading)
    fireEvent.click(heading)
    expect(asked.fetch).toHaveBeenCalledTimes(1)
  })
})
