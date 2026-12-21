import { describe, expect, it } from 'vitest'
import type { AgentCard } from '@/features/agent/domain/agent'
import { answerList, cardSearch } from './AgentExchangeView'

const video = (id: string, startSeconds?: number): AgentCard => ({
  kind: 'video',
  id,
  source: 'youtube' as never,
  startSeconds,
  video: {
    id,
    title: `title ${id}`,
    channelName: 'J97',
    durationSeconds: 200,
    viewCount: 0,
    thumbnailUrl: `https://i.ytimg.com/vi/${id}/hqdefault.jpg`,
    sourceUrl: `https://www.youtube.com/watch?v=${id}`,
    inLibrary: false,
  },
})

describe("an answer's videos", () => {
  it('are a list to play through, in their order, named by the question', () => {
    const list = answerList({ question: 'nhạc J97', cards: [video('a'), { kind: 'channel' } as AgentCard, video('b')] })
    expect(list?.label).toBe('nhạc J97')
    expect(list?.items.map((i) => i.id)).toEqual(['a', 'b'])
  })

  it('are no list when there is only one', () => {
    expect(answerList({ question: 'x', cards: [video('a')] })).toBeUndefined()
  })

  it('open with the list, and a passage at its second', () => {
    expect(cardSearch(video('a'), '?list=kept:abc')).toBe('?list=kept%3Aabc')
    expect(cardSearch(video('a', 42), '?list=kept:abc')).toBe('?list=kept%3Aabc&t=42')
    expect(cardSearch(video('a', 42), '')).toBe('?t=42')
    expect(cardSearch(video('a'), '')).toBe('')
  })
})
