import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { CommentSection } from './CommentSection'

const asked = vi.hoisted(() => ({ listing: [] as boolean[], fetch: vi.fn(), refetch: vi.fn(), listFails: false }))

vi.mock('@/features/catalog/application/queries', () => ({
  useComments: (_id: string, open: boolean) => {
    asked.listing.push(open)
    if (open && asked.listFails)
      return { data: undefined, isPending: false, isError: true, refetch: asked.refetch, fetchNextPage: vi.fn(), hasNextPage: false, isFetchingNextPage: false }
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
    asked.refetch.mockClear()
    asked.listFails = false
  })

  it('says the list could not be read, with a retry, rather than shimmering for ever', () => {
    asked.listFails = true
    render(<CommentSection videoId="v" />)
    fireEvent.click(screen.getByRole('button', { name: /comments/i }))
    expect(document.querySelector('.animate-pulse')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: /retry/i }))
    expect(asked.refetch).toHaveBeenCalledTimes(1)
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

describe('the comments heading', () => {
  it('counts only once YouTube has none left, not the first page read', async () => {
    vi.resetModules()
    vi.doMock('@/features/catalog/application/queries', () => ({
      useComments: (_id: string, open: boolean) => ({
        data: open ? { comments: [], totalCount: 20, complete: false } : undefined,
        isPending: !open,
        fetchNextPage: vi.fn(),
        hasNextPage: true,
        isFetchingNextPage: false,
      }),
      useFetchComments: () => ({ mutate: vi.fn(), isPending: false, isError: false, data: undefined }),
    }))
    const { CommentSection: Section } = await import('./CommentSection')
    render(<Section videoId="v" />)
    fireEvent.click(screen.getByRole('button', { name: /comments/i }))
    expect(screen.queryByText(/20/)).toBeNull()
  })
})

describe('a page YouTube refused while scrolling', () => {
  it('offers to ask again under the list, rather than ending it', async () => {
    vi.resetModules()
    const refetch = vi.fn()
    vi.doMock('@/features/catalog/application/queries', () => ({
      useComments: (_id: string, open: boolean) => ({
        data: open
          ? { comments: [{ id: 'c0', authorHandle: '@a', text: 'hi', publishedAt: '', likeCount: 0 }], totalCount: 1, moreRefused: true }
          : undefined,
        isPending: !open,
        refetch,
        fetchNextPage: vi.fn(),
        hasNextPage: false,
        isFetchingNextPage: false,
      }),
      useFetchComments: () => ({ mutate: vi.fn(), isPending: false, isError: false, data: undefined }),
    }))
    const { CommentSection: Section } = await import('./CommentSection')
    render(<Section videoId="v" />)
    fireEvent.click(screen.getByRole('button', { name: /comments/i }))
    fireEvent.click(screen.getByRole('button', { name: /retry/i }))
    expect(refetch).toHaveBeenCalledTimes(1)
  })
})
