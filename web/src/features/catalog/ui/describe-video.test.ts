import { describe, expect, it } from 'vitest'
import { describeVideo } from '@/features/catalog/ui/describe-video'

const fmt = { views: (n: number) => `${n} views`, relative: () => '3 days ago' }

describe('what is said under a title', () => {
  it('is the views and the age, each only when it is known', () => {
    const publishedAt = '2026-12-29T00:00:00Z'
    expect(describeVideo({ viewCount: 12, publishedAt }, fmt)).toBe('12 views • 3 days ago')
    expect(describeVideo({ viewCount: 0, publishedAt }, fmt)).toBe('3 days ago')
    expect(describeVideo({ viewCount: 0, publishedAt: '' }, fmt)).toBe('')
  })
})
