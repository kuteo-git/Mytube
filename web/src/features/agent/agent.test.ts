import { describe, expect, it } from 'vitest'

import { searchPath, searchPress } from '@/features/agent/application/search-mode'
import {
  answerParts,
  cardNumbers,
  circled,
  exchangeAfter,
  newExchange,
  videoChips,
  withoutCues,
  type AgentEvent,
} from '@/features/agent/domain/agent'
import {
  ndjsonLines,
  toAgentCard,
  toAgentEvents,
  toExchanges,
  toVideoGuide,
} from '@/features/agent/infrastructure/agentRepository'
import { openingSecond } from '@/pages/WatchPage'

// Lines copied from the running gateway (`POST /api/agent/search`, "video nấu phở").
const STREAM = [
  '{"type":"reply","text":"Mình tìm video nấu phở cho bạn nhé!","code":"looking"}',
  '{"type":"cards","cards":[{"source":"youtube","video":{"id":"yJuQ4tS6O18","title":"Phở bò Việt Nam","channelName":"Natha Food","channelId":"UCb0Yq8CraMv619v-JfE6C4Q","durationSeconds":2091,"viewCount":3243141,"thumbnailUrl":"https://i.ytimg.com/vi/yJuQ4tS6O18/hqdefault.jpg","sourceUrl":"https://www.youtube.com/watch?v=yJuQ4tS6O18","publishedAt":"2018-12-21T00:00:00Z","inLibrary":false}},{"source":"youtube","video":{"id":"c9GfHgMk1ac","title":"Cách nấu PHỞ BÒ","channelName":"Cô Ba Bình Dương","durationSeconds":678,"viewCount":2324111,"thumbnailUrl":"https://i.ytimg.com/vi/c9GfHgMk1ac/hq720.jpg","sourceUrl":"https://www.youtube.com/watch?v=c9GfHgMk1ac","publishedAt":"2020-12-21T00:00:00Z","inLibrary":false}}]}',
  '{"type":"answer","delta":"[hắng gi"}',
  '{"type":"answer","delta":"ọng] Mình tìm được mấy video. Đầu tiên là "}',
  '{"type":"answer","delta":"⟦1⟧ của Natha Food, hoặc ⟦"}',
  '{"type":"answer","delta":"2⟧ nhé."}',
  '{"type":"done","intent":"find","moreQuery":"nấu phở bò"}',
]

const events = (lines: string[]): AgentEvent[] => lines.flatMap((l) => toAgentEvents(JSON.parse(l)))

describe('an answer read from the stream', () => {
  it('is folded into one exchange, its cards cited and its cue never shown', () => {
    const exchange = events(STREAM).reduce(exchangeAfter, newExchange(1, 'video nấu phở'))
    expect(exchange.status).toBe('answered')
    expect(exchange.reply).toBe('Mình tìm video nấu phở cho bạn nhé!')
    expect(exchange.cards.map((c) => c.id)).toEqual(['yJuQ4tS6O18', 'c9GfHgMk1ac'])
    expect(exchange.moreQuery).toBe('nấu phở bò')
    expect(answerParts(exchange.answer, exchange.cards.length)).toEqual([
      { kind: 'words', text: 'Mình tìm được mấy video. Đầu tiên là ' },
      { kind: 'cite', number: 1 },
      { kind: 'words', text: ' của Natha Food, hoặc ' },
      { kind: 'cite', number: 2 },
      { kind: 'words', text: ' nhé.' },
    ])
  })

  it('holds back half a cue or half a citation while it arrives', () => {
    const halfway = events(STREAM.slice(0, 3)).reduce(exchangeAfter, newExchange(1, 'q'))
    expect(answerParts(halfway.answer, 2)).toEqual([])
    const cut = events(STREAM.slice(0, 5)).reduce(exchangeAfter, newExchange(1, 'q'))
    expect(answerParts(cut.answer, 2).at(-1)).toEqual({ kind: 'words', text: ' của Natha Food, hoặc ' })
  })

  it('leaves out a citation of a card the answer does not have', () => {
    expect(answerParts('xem ⟦3⟧ đi', 2)).toEqual([
      { kind: 'words', text: 'xem ' },
      { kind: 'words', text: ' đi' },
    ])
  })

  it('is read line by line however the chunks cut it', async () => {
    const bytes = new TextEncoder().encode(STREAM.join('\n') + '\n')
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        // Cut inside a multibyte letter and inside a line.
        for (let at = 0; at < bytes.length; at += 7) controller.enqueue(bytes.slice(at, at + 7))
        controller.close()
      },
    })
    const lines: string[] = []
    for await (const line of ndjsonLines(body)) lines.push(line)
    expect(lines).toEqual(STREAM)
  })

  it('knows nothing of an event a newer gateway sends', () => {
    expect(toAgentEvents({ type: 'thinking' })).toEqual([])
  })
})

describe('a card', () => {
  it('found in the captions opens where it is said, zero included', () => {
    const passage = toAgentCard({ source: 'transcript', video: { id: 'a', sourceUrl: 'u' } })
    expect(passage).toMatchObject({ kind: 'video', startSeconds: 0 })
    const library = toAgentCard({ source: 'library', video: { id: 'b' }, startSeconds: 40 })
    expect(library).toMatchObject({ kind: 'video', source: 'library' })
    expect(library && 'startSeconds' in library).toBe(false)
  })

  it('is a channel or a film before it is a video, and nothing when none is set', () => {
    expect(toAgentCard({ channel: { id: 'UC1', name: 'Kênh' }, video: { id: 'x' } })?.kind).toBe('channel')
    expect(toAgentCard({ film: { id: 'plex-12', kind: 'movie', title: 'Phim' } })?.id).toBe('plex-12')
    expect(toAgentCard({ source: 'youtube' })).toBeUndefined()
  })

  it('kept twice in a turn is shown once', () => {
    const [turn] = toExchanges([{ question: 'q', cards: [{ video: { id: 'a' } }, { video: { id: 'a' } }] }])
    expect(turn.cards).toHaveLength(1)
    expect(turn.status).toBe('answered')
  })
})

describe('the way in and out', () => {
  it('sends a typed question to the agent only when this browser asks it', () => {
    expect(searchPath('phim hài tối nay', true)).toBe('/ask?q=phim%20h%C3%A0i%20t%E1%BB%91i%20nay')
    expect(searchPath('phở', false)).toBe('/results?q=ph%E1%BB%9F')
  })

  it('opens a video at the second its link names, and ignores nonsense', () => {
    expect(openingSecond('83')).toBe(83)
    expect(openingSecond('0')).toBe(0)
    expect(openingSecond(null)).toBeUndefined()
    expect(openingSecond('abc')).toBeUndefined()
    expect(openingSecond('-4')).toBeUndefined()
  })

  it('numbers a series by its episodes, any other answer by position once cited', () => {
    const wire = [{ video: { id: 'a' }, number: 1 }, { video: { id: 'b' }, number: 47 }, { film: undefined, video: { id: 'c' } }]
    const cards = wire.flatMap((w) => toAgentCard({ source: 'youtube', ...w }) ?? [])
    expect(cardNumbers({ answer: 'Danh sách đây', cards })).toEqual([1, 47, 0])
    expect(cardNumbers({ answer: 'Bài ⟦3⟧ nha', cards: [cards[2], cards[2]] })).toEqual([1, 2])
  })

  it('numbers a card as the answer cites it', () => {
    expect(circled(1)).toBe('①')
    expect(circled(20)).toBe('⑳')
    expect(circled(21)).toBe('21')
  })
})

describe('the quick line', () => {
  it('is shown without its sound cues', () => {
    // Seen on the TV, the same line the web shows while the agent looks.
    expect(withoutCues('[cười] Mình tìm lại nhạc Sơn Tùng M-TP cho bạn nha!')).toBe(
      'Mình tìm lại nhạc Sơn Tùng M-TP cho bạn nha!',
    )
    expect(withoutCues('Ừ, [hắng giọng] để mình xem. [thở dài]')).toBe('Ừ, để mình xem.')
  })
})

describe('an answer over a video', () => {
  it('names its moments as buttons, the cards still cited', () => {
    expect(answerParts('Gay cấn nhất là ⟦@754⟧, rồi ⟦1⟧.', 1)).toEqual([
      { kind: 'words', text: 'Gay cấn nhất là ' },
      { kind: 'moment', seconds: 754 },
      { kind: 'words', text: ', rồi ' },
      { kind: 'cite', number: 1 },
      { kind: 'words', text: '.' },
    ])
  })

  it('holds back a moment still arriving', () => {
    expect(answerParts('Ở ⟦@75', 0)).toEqual([{ kind: 'words', text: 'Ở ' }])
  })

  it('reads the second the end says to go to, and none when it says none', () => {
    expect(toAgentEvents({ type: 'done', seekSeconds: 83 })[0]).toMatchObject({ type: 'done', seekSeconds: 83 })
    expect(toAgentEvents({ type: 'done', seekSeconds: 0 })[0]).toMatchObject({ seekSeconds: 0 })
    expect(toAgentEvents({ type: 'done' })[0]).toMatchObject({ seekSeconds: undefined })
  })

  it('offers its own questions between the fixed chips, each once', () => {
    expect(videoChips(['Tóm tắt tới đây'], ['Ai thắng?', 'Tóm tắt tới đây', ' '], ['Mục lục'])).toEqual([
      'Tóm tắt tới đây',
      'Ai thắng?',
      'Mục lục',
    ])
  })

  it('reads a video guide as the gateway writes it', () => {
    expect(
      toVideoGuide({
        status: 'making',
        chapters: [{ startSeconds: 0, title: 'Mở đầu' }, { title: '' }, { startSeconds: 95, title: 'Trận đấu' }],
        questions: ['Ai thắng?', ''],
      }),
    ).toEqual({
      status: 'making',
      chapters: [
        { startSeconds: 0, title: 'Mở đầu' },
        { startSeconds: 95, title: 'Trận đấu' },
      ],
      questions: ['Ai thắng?'],
    })
    expect(toVideoGuide({ status: 'later' })).toEqual({ status: 'none', chapters: [], questions: [] })
  })
})

describe('square brackets in an answer', () => {
  it("keep a title's own, and only the voice's sounds are taken out", () => {
    expect(withoutCues('Nơi Này Có Anh [Official MV] và Lạc Trôi [Lyrics Video]')).toBe(
      'Nơi Này Có Anh [Official MV] và Lạc Trôi [Lyrics Video]',
    )
    expect(withoutCues('[ Thở Dài ] Mưa rồi.')).toBe('Mưa rồi.')
  })

  it('take out a sound the model varies, as the phone does', () => {
    expect(withoutCues('[Hắng giọng một cái] Xong rồi [thở dài].')).toBe('Xong rồi.')
    expect(withoutCues('[cười nhẹ] Nghe hay đấy.')).toBe('Nghe hay đấy.')
  })

  it("take the space before a sentence's end with a sound", () => {
    expect(withoutCues('Ba triệu view [cười]. Có cả bản live.')).toBe('Ba triệu view. Có cả bản live.')
  })
})

describe('a library card', () => {
  it('loads its thumbnail from the media root', () => {
    const card = toAgentCard({ source: 'library', video: { id: 'v', thumbnailUrl: 'thumbnails/v.jpg' } })
    expect(card?.kind === 'video' && card.video.thumbnailUrl).toBe('/media/thumbnails/v.jpg')
  })
})

describe('the search button', () => {
  it("opens the conversation with nothing typed, as the phone's does", () => {
    expect(searchPress('', true)).toEqual({ kind: 'agent', question: '' })
    expect(searchPress('   ', true)).toEqual({ kind: 'agent', question: '' })
  })

  it('asks what is typed in the conversation', () => {
    expect(searchPress(' nhạc J97 ', true)).toEqual({ kind: 'agent', question: 'nhạc J97' })
  })

  it('searches the words, or puts the caret in the box, when the box searches words', () => {
    expect(searchPress('', false)).toEqual({ kind: 'focus' })
    expect(searchPress('phở', false)).toEqual({ kind: 'results', path: '/results?q=ph%E1%BB%9F' })
  })
})
