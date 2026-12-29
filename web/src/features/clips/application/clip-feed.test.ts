import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { HttpError } from '@/shared/api/http'
import type { Clip } from '../domain/clip'
import { ClipFeed, feedFor } from './clip-feed'
import { clip, fakeServer, settled } from './clips.test-kit'

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  vi.useFakeTimers()
  server = fakeServer()
})
afterEach(() => vi.useRealTimers())

async function open(clips: Clip[]) {
  server.next.mockResolvedValueOnce(clips)
  const feed = new ClipFeed('u_one', { kind: 'for-you' }, server)
  feed.setShowing(true)
  await settled()
  return feed
}
const ids = (feed: ClipFeed) => feed.store.get().clips.map((c) => c.id)
const many = (from: number, count: number) => Array.from({ length: count }, (_, i) => clip(String(from + i)))

describe('ClipFeed', () => {
  it('asks for more when few are left, naming those it holds, and repeats none', async () => {
    const feed = await open(many(1, 8))
    expect(server.next).toHaveBeenCalledTimes(1)
    server.next.mockResolvedValueOnce([clip('8'), clip('9')])
    feed.turnTo(1, 3)
    feed.turnTo(2, 3)
    await settled()
    expect(server.next).toHaveBeenLastCalledWith(5, ['1', '2', '3', '4', '5', '6', '7', '8'])
    expect(ids(feed)).toEqual(['1', '2', '3', '4', '5', '6', '7', '8', '9'])
  })

  it('says a clip is seen as it is turned to, and how long as it is left', async () => {
    const feed = await open(many(1, 8))
    expect(server.watched).toHaveBeenCalledWith({ clipId: '1', seconds: 0, loops: 0 }, 'u_one')
    feed.turnTo(1, 25)
    expect(server.watched).toHaveBeenCalledWith({ clipId: '1', seconds: 25, loops: 2 }, 'u_one')
    expect(server.watched).toHaveBeenCalledWith({ clipId: '2', seconds: 0, loops: 0 }, 'u_one')
  })

  it('tells again what did not arrive, and drops what the server refuses', async () => {
    const feed = await open(many(1, 8))
    server.watched.mockRejectedValueOnce(new TypeError('no network')).mockRejectedValueOnce(new HttpError(404, 'gone'))
    feed.turnTo(1, 5)
    await settled()
    server.watched.mockClear()
    feed.turnTo(2, 6)
    expect(server.watched.mock.calls.map(([w]) => [w.clipId, w.seconds])).toEqual([['1', 5], ['2', 6], ['3', 0]])
  })

  it('goes on from where a clip was left, until another is turned to', async () => {
    const feed = await open(many(1, 8))
    feed.leave(8, 8)
    expect(feed.leftAt('1')).toBe(8)
    expect(feed.leftAt('2')).toBe(0)
    feed.turnTo(1, 0)
    expect(feed.leftAt('1')).toBe(0)
  })

  it('waits for new clips when every one is seen, asking every ten seconds while it shows', async () => {
    const feed = await open([])
    expect(feed.store.get().end).toBe('all-seen')
    server.next.mockResolvedValueOnce([])
    await vi.advanceTimersByTimeAsync(10_000)
    expect(server.next).toHaveBeenCalledTimes(2)
    feed.setShowing(false)
    await vi.advanceTimersByTimeAsync(60_000)
    expect(server.next).toHaveBeenCalledTimes(2)
  })

  it('says the server cannot be reached, and asks again when told to', async () => {
    server.next.mockRejectedValueOnce(new TypeError('down'))
    const feed = new ClipFeed('u_one', { kind: 'for-you' }, server)
    feed.setShowing(true)
    await settled()
    expect(feed.store.get().end).toBe('unreachable')
    server.next.mockResolvedValueOnce([clip('1')])
    feed.retry()
    await settled()
    expect(ids(feed)).toEqual(['1'])
  })

  it('shows a press at once and takes it back when the server would not have it', async () => {
    const feed = await open([clip('1'), clip('2')])
    server.react.mockRejectedValueOnce(new HttpError(500, 'no'))
    feed.react(feed.current!, 'like')
    expect(feed.current!.reaction).toBe('like')
    await settled()
    expect(feed.current!.reaction).toBe('none')
  })

  it('drops the clips to come of a channel disliked, but not of one followed', async () => {
    const clips = [clip('1', { handle: 'a' }), clip('2', { handle: 'a' }), clip('3', { handle: 'b' })]
    const feed = await open(clips)
    feed.react(feed.current!, 'dislike')
    expect(ids(feed)).toEqual(['1', '3'])
    const other = await open(clips.map((c) => ({ ...c, followed: true })))
    other.react(other.current!, 'dislike')
    expect(ids(other)).toEqual(['1', '2', '3'])
  })

  it('marks every clip of a channel followed', async () => {
    const feed = await open([clip('1', { handle: 'a' }), clip('2', { handle: 'b' }), clip('3', { handle: 'a' })])
    await feed.follow('a', true)
    expect(feed.store.get().clips.map((c) => c.followed)).toEqual([true, false, true])
  })

  it('chooses the clips to come again, keeping the one on the screen', async () => {
    const feed = await open(many(1, 8))
    server.next.mockResolvedValueOnce([clip('90'), clip('91')])
    feed.chooseAgain()
    expect(ids(feed)).toHaveLength(8)
    await settled()
    expect(ids(feed)).toEqual(['1', '90', '91'])
    expect(server.next).toHaveBeenLastCalledWith(5, ['1'])
  })

  it('takes the last choice when an earlier one is answered late', async () => {
    const feed = await open(many(1, 8))
    let late!: (clips: Clip[]) => void
    server.next.mockReturnValueOnce(new Promise((resolve) => (late = resolve)))
    feed.chooseAgain()
    server.next.mockResolvedValueOnce([clip('90')])
    feed.chooseAgain()
    await settled()
    late([clip('70')])
    await settled()
    expect(ids(feed)).toEqual(['1', '90'])
  })

  it('opens the saved shelf at a clip, reads it to its end, and starts over for one no longer there', async () => {
    const shelf = many(1, 61)
    server.saved.mockImplementation(async (offset) => shelf.slice(offset, offset + 60))
    const feed = new ClipFeed('u_one', { kind: 'saved', from: '61' }, server)
    feed.setShowing(true)
    await settled()
    expect(feed.store.get()).toMatchObject({ page: 60, end: 'that-is-all' })
    const gone = new ClipFeed('u_one', { kind: 'saved', from: 'x' }, server)
    gone.setShowing(true)
    await settled()
    expect(gone.store.get().page).toBe(0)
  })
})

it('keeps a profile its feed, and gives another its own', () => {
  const mine = feedFor('u_one')
  expect(feedFor('u_one')).toBe(mine)
  expect(feedFor('u_two')).not.toBe(mine)
})
