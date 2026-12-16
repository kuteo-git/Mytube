/**
 * WebVTT → narration cues.
 *
 * Pure: a string in, cues out. It was previously welded to a `fetch` call, which
 * meant the only way to try it on a real caption file was to run the app and
 * listen — and listening is how "sometimes a line repeats, sometimes one goes
 * missing" stayed unresolved. Separated, it can be run against the actual files
 * on disk.
 *
 * Two caption shapes arrive from YouTube and they are not variations of one
 * format, they are different formats:
 *
 *   manual    one cue, one or more plain lines, cut where they wrap on screen
 *             rather than where sentences end
 *   automatic rolling cues, where each carries the tail of the previous line
 *             plus one new phrase, the new phrase timestamped word by word
 *
 * Both are cut into clauses by the same rules.
 *
 * The automatic shape is the awkward one. Its cues overlap by design, and the
 * per-word timestamps are the only accurate timing in the file.
 *
 * That overlap is handled where it arises — by reading only the new line of a
 * rolling block — and nowhere else. There used to be a pass at the end that
 * compared each cue with the one before it and stripped whatever prefix they
 * shared, if the shared part covered half the earlier cue. It could not tell a
 * rolling repeat from two lines that genuinely begin alike, so it deleted real
 * captions as readily as duplicated ones: one guess producing both the
 * complaints it was meant to prevent. A file where two speakers each say "Come
 * on." loses the second of them to a rule like that. Removing it costs nothing,
 * because reading only the new line leaves nothing for it to find.
 */

export interface CueText {
  start: number
  end: number
  text: string
}

/** WebVTT timestamp → seconds. "00:01:23.456" → 83.456, and "01:23.456" too: the hours are optional. */
export function parseVTTTime(raw: string): number {
  const parts = raw.split(':')
  if (parts.length !== 2 && parts.length !== 3) return NaN
  const [h, m] = parts.length === 3 ? [parts[0], parts[1]] : ['0', parts[0]]
  const s = Number.parseFloat(parts[parts.length - 1])
  return Number.parseInt(h, 10) * 3600 + Number.parseInt(m, 10) * 60 + s
}

/**
 * Strip WebVTT markup and the symbols a speech synthesiser would read out.
 *
 * `[cười]`, `[thở dài]`, `[hắng giọng]` survive: the TTS server understands
 * those as emotion. Other bracketed descriptions are removed by stripBrackets,
 * later, because a bracket can span several `<c>` tags and would not be whole
 * at this point.
 */
export function cleanCueText(raw: string): string {
  let s = raw
    // Entities first, so &gt;&gt; becomes >> in time to be recognised below.
    .replace(/&amp;/g, '&')
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&quot;/g, '"')
    .replace(/&#39;/g, "'")
    .replace(/&nbsp;/g, ' ')

  // The four quote marks are written as escapes on purpose. As literals they
  // were at some point flattened to straight " and ' — by an editor or a
  // formatter, silently — and the class then stripped the apostrophe out of
  // every contraction it saw: "they're" reached the translator as "theyre".
  s = s
    .replace(/<[^>]+>/g, '')
    .replace(/>>\s*/g, '')
    .replace(/[♪♫♬→←↑↓↔«»\u201C\u201D\u2018\u2019„‚]/g, '')
    .trim()

  return s.replace(/\s{2,}/g, ' ')
}

/** Remove [sound effects] but keep the emotion tags the TTS understands. */
export function stripBrackets(text: string): string {
  const EMOTION_TAGS = /\[(cười|thở dài|hắng giọng)\]/gi
  const placeholders: string[] = []
  let s = text.replace(EMOTION_TAGS, (match) => {
    placeholders.push(match)
    return `\x00${placeholders.length - 1}\x00`
  })
  s = s.replace(/\s*\[[^\]]*\]\s*/g, ' ')
  s = s.replace(/ \./g, '.')
  s = s.replace(/\x00(\d+)\x00/g, (_, i) => placeholders[+i] || '')
  s = s.replace(/\s{2,}/g, ' ')
  return s.trim()
}

/** Cues shorter than this are YouTube's clean-snapshot copies, not speech. */
const SNAPSHOT_MAX_SECONDS = 0.1

/** The clause a comma opens is not split off if it is shorter than this. */
const MIN_CLAUSE_WORDS = 3

/**
 * Nor is the clause a comma closes.
 *
 * Larger than MIN_CLAUSE_WORDS, and measured rather than chosen. The rule above
 * exists to stop a clause being voiced as a clip half a second long — and at 3
 * it was not stopping it: on one measured video thirteen clips came out under a
 * second and the shortest, "And of course,", was 0.40s. Every one of them was an
 * adverbial opener that had picked up three words and qualified.
 *
 * English ASR here runs at 3.37 words a second, so five words is about a second
 * and a half. At five, those thirteen become three — and the three that remain
 * are whole short sentences, which are allowed to be short.
 */
const MIN_CLAUSE_BEFORE = 5

/**
 * With no punctuation at all, a clause is cut once it reaches this length.
 *
 * A ceiling on speech that never punctuates, and nothing else: any boundary at
 * all is taken first, on the word it arrives. It was 30, which is low enough to
 * fire a word or two *before* a full stop — measured, it cut "...or maybe okay
 * maybe slightly" and left "below those." as a cue of its own, 0.72s long. A
 * blind cut that beats a real boundary to it by two words is the one thing this
 * constant must not do, so it has room to let a sentence finish.
 */
const FORCE_SPLIT_WORDS = 40

/**
 * In a track with no punctuation, a clause ends where the speaker pauses at
 * least this long between the starts of two words.
 *
 * Measured on t_YyrMV7SuE, old ASR with no mark in 3,577 words: the gap between
 * one word's start and the next runs 0.16s at the median and 0.48s at the 90th
 * percentile, so 0.7s is above nearly everything said without drawing breath.
 * With it, 90 cues that were all the 40-word ceiling (89 exactly) became 214 of
 * 14 words at the median, 13 of them still hitting the ceiling.
 */
const PAUSE_SECONDS = 0.7

/**
 * Below this many marks per hundred words a track is treated as having no
 * punctuation.
 *
 * The rate is bimodal across the 1,149 automatic English tracks in the library:
 * about 104 sit under one mark per hundred words, two between one and five, and
 * over 1,040 carry five or more. A track is either punctuated by its ASR or it
 * is not; Vietnamese ASR is often not. "None at all" is
 * the wrong test, because a bare track can carry a stray mark (0.01 per hundred
 * over 38,515 words in one), and a single comma would then switch the pause
 * rule off for an hour of speech.
 */
const PUNCTUATION_PER_HUNDRED_WORDS = 1

const ABBREVIATIONS = /^(Dr|Mr|Mrs|Ms|DR|Prof|Sr|Jr|vs|etc)$/i

/** One word or phrase with the time it is spoken. */
interface Piece {
  start: number
  end: number
  text: string
}

interface RawBlock {
  start: number
  end: number
  lines: string[]
}

/**
 * Split the file into timed blocks.
 *
 * The payload of a block ends at a blank line *or* at the next timing line —
 * files in the wild have both. Only the blank separator may be stepped over;
 * stepping over a timing line, which the previous version did unconditionally,
 * discards the whole cue that line introduced.
 */
function readBlocks(raw: string): RawBlock[] {
  const lines = raw.replace(/\r\n?/g, '\n').split('\n')
  const blocks: RawBlock[] = []
  let i = 0

  while (i < lines.length) {
    if (!lines[i]?.includes('-->')) {
      i++
      continue
    }

    const timing = lines[i]
    const arrow = timing.indexOf('-->')
    const start = parseVTTTime(timing.slice(0, arrow).trim())
    const end = parseVTTTime(timing.slice(arrow + 3).trim().split(/\s/)[0])
    i++

    // Leading blank lines belong to the separator, not to the payload.
    while (i < lines.length && lines[i].trim() === '') i++

    const payload: string[] = []
    while (i < lines.length && lines[i].trim() !== '' && !lines[i].includes('-->')) {
      payload.push(lines[i])
      i++
    }

    if (Number.isFinite(start) && Number.isFinite(end)) {
      blocks.push({ start, end, lines: payload })
    }
  }

  return blocks
}

/**
 * Turn one automatic-caption block into word-level pieces.
 *
 * Only the last payload line is read. In the rolling format the earlier lines
 * are the previous cue's text, repeated for the viewer's benefit — reading them
 * is what makes a phrase say itself twice.
 */
function piecesFromTagged(block: RawBlock): Piece[] {
  const line = block.lines[block.lines.length - 1] ?? ''
  const pieces: Piece[] = []

  // Text before the first timestamp tag is spoken from the cue's own start.
  const lead = line.match(/^([^<]+)</)
  if (lead) {
    const text = cleanCueText(lead[1])
    if (text) pieces.push({ start: block.start, end: 0, text })
  }

  const wordRe = /(\d{2}:\d{2}:\d{2}\.\d{3})><c>([^<]*)<\/c>/g
  let m: RegExpExecArray | null
  while ((m = wordRe.exec(line)) !== null) {
    const at = parseVTTTime(m[1])
    const text = cleanCueText(m[2])
    if (text && Number.isFinite(at)) pieces.push({ start: at, end: 0, text })
  }

  if (pieces.length === 0) {
    const text = cleanCueText(line)
    if (text) pieces.push({ start: block.start, end: block.end, text })
    return pieces
  }

  // Each word runs until the next one begins; the last runs to the cue's end.
  for (let k = 0; k < pieces.length; k++) {
    pieces[k].end = k + 1 < pieces.length ? pieces[k + 1].start : block.end
  }
  return pieces
}

/**
 * Where the first clause boundary in `text` is, or -1.
 *
 * The *first*, not the last. Taking the last swallowed every boundary before it,
 * so "Hello there, my friend. How are you" came out as a single cue instead of
 * the three the rule asks for.
 */
/** The text from just past `idx` to the next punctuation mark, or to the end. */
function segmentAfter(text: string, idx: number): string {
  const next = text.slice(idx + 1).search(/[.!?,]/)
  return next < 0 ? text.slice(idx + 1) : text.slice(idx + 1, idx + 1 + next)
}

export function firstClauseBoundary(text: string): number {
  const re = /[.!?,]/g
  let m: RegExpExecArray | null
  while ((m = re.exec(text)) !== null) {
    const ch = m[0]
    const idx = m.index
    const before = text[idx - 1]
    const after = text[idx + 1]

    // "2.5", "3.14" — a decimal point is not the end of anything.
    if (ch === '.' && before && /\d/.test(before) && after && /\d/.test(after)) continue

    if (ch === '.' && before && /[A-Za-z]/.test(before) && after === ' ') {
      const wordBefore = text.slice(0, idx).split(/\s+/).pop() ?? ''
      if (ABBREVIATIONS.test(wordBefore)) continue
    }

    // Mid-word punctuation is not a boundary.
    if (after && after !== ' ') continue

    // A comma is only a boundary when both sides can stand alone. Splitting
    // "Then, how are you" leaves "Then," to be translated with no sentence
    // around it and voiced as a clip half a second long — the opposite of what
    // splitting is for.
    //
    // The side that follows is the *next clause*, not everything left in the
    // buffer. Measured to the end it counted the whole rest of the sentence, so
    // a list separator always qualified: "the AirPods 4, 3, or 2" was cut after
    // "4," and left "3, or 2." to be spoken alone, 0.72s long.
    if (ch === ',') {
      const wordsBefore = text.slice(0, idx).trim().split(/\s+/).filter(Boolean).length
      const wordsAfter = segmentAfter(text, idx).trim().split(/\s+/).filter(Boolean).length
      if (wordsBefore < MIN_CLAUSE_BEFORE || wordsAfter < MIN_CLAUSE_WORDS) continue
    }

    return idx + 1
  }
  return -1
}

/**
 * Whether the track's ASR wrote no punctuation.
 *
 * Decided once over the whole track, not clause by clause: a punctuated track
 * has long comma-less stretches, and a pause inside one is breath or
 * hesitation, not the end of a clause. Those must keep cutting only at marks.
 */
export function lacksPunctuation(pieces: Piece[]): boolean {
  let words = 0
  let marks = 0
  for (const p of pieces) {
    words += p.text.split(/\s+/).filter(Boolean).length
    marks += p.text.match(/[.!?,]/g)?.length ?? 0
  }
  return marks * 100 < words * PUNCTUATION_PER_HUNDRED_WORDS
}

/**
 * The silence between the last piece in the buffer and `next`.
 *
 * A word's end is set to the next word's start, so inside a tagged block
 * `next.start - last.end` is zero and cannot see a pause; start to start can.
 * A piece holding several words (a line with no word timing) is the opposite:
 * its start is the line's, so start to start would be the whole line's
 * duration, and its end is the real one.
 */
function pauseBefore(last: Piece, next: Piece): number {
  const single = last.text.split(/\s+/).filter(Boolean).length === 1
  return single ? next.start - last.start : next.start - last.end
}

/**
 * Gather word pieces into clauses.
 *
 * Clauses end at punctuation and at the FORCE_SPLIT_WORDS ceiling. When `bare`
 * is set the track has no punctuation, and a pause of PAUSE_SECONDS ends a
 * clause too, once it holds MIN_CLAUSE_BEFORE words.
 *
 * A clause carries the start of its first word and the end of its last, which
 * is the whole point of keeping per-word timing this far: a clause that claimed
 * the timing of the block it came from would be wrong by however much of that
 * block belonged to the clause before it.
 */
function groupIntoClauses(pieces: Piece[], bare: boolean): CueText[] {
  const out: CueText[] = []
  let buf: Piece[] = []

  const emit = (upTo: number) => {
    // upTo is a character offset into the joined text.
    let consumed = 0
    let cut = -1
    let leftover: Piece | null = null

    for (let k = 0; k < buf.length; k++) {
      const next = consumed + (k > 0 ? 1 : 0) + buf[k].text.length
      if (upTo <= next) {
        cut = k
        const within = upTo - (consumed + (k > 0 ? 1 : 0))
        const rest = buf[k].text.slice(within).trim()
        if (rest) leftover = { start: buf[k].start, end: buf[k].end, text: rest }
        break
      }
      consumed = next
    }
    if (cut < 0) cut = buf.length - 1

    const taken = buf.slice(0, cut + 1)
    const text = stripBrackets(taken.map((p) => p.text).join(' ').slice(0, upTo).trim())
    if (text) {
      out.push({ start: taken[0].start, end: taken[taken.length - 1].end, text })
    }
    buf = leftover ? [leftover, ...buf.slice(cut + 1)] : buf.slice(cut + 1)
  }

  for (const piece of pieces) {
    // A piece that is nothing but a bracketed description is a timestamp with
    // no speech under it. Left in the buffer it is stripped at the end of emit,
    // by which time the clause has already taken its start — so the line after
    // it is spoken from the moment the music began.
    if (!stripBrackets(piece.text)) continue

    // Measured from the last piece kept, so the time a skipped [Applause] took
    // counts as the pause it was.
    if (bare && buf.length > 0 && pauseBefore(buf[buf.length - 1], piece) >= PAUSE_SECONDS) {
      const joined = buf.map((p) => p.text).join(' ')
      if (joined.trim().split(/\s+/).filter(Boolean).length >= MIN_CLAUSE_BEFORE) emit(joined.length)
    }
    buf.push(piece)

    // Loop: one block can complete more than one clause.
    for (;;) {
      const joined = buf.map((p) => p.text).join(' ')
      const at = firstClauseBoundary(joined)
      if (at < 0) break
      emit(at)
      if (buf.length === 0) break
    }

    const joined = buf.map((p) => p.text).join(' ')
    if (joined.trim().split(/\s+/).filter(Boolean).length >= FORCE_SPLIT_WORDS) {
      emit(joined.length)
    }
  }

  if (buf.length > 0) {
    const text = stripBrackets(buf.map((p) => p.text).join(' ').trim())
    if (text) out.push({ start: buf[0].start, end: buf[buf.length - 1].end, text })
  }

  return out
}

/**
 * Parse a WebVTT file into the cues the narration speaks.
 *
 * A transcription is cut into clauses whatever its language. The rules were
 * written for English and Vietnamese, and where they do not describe a language
 * they simply never fire. Before, any other language was left in the
 * transcription's pieces, which are single words, and was translated word by
 * word (XBRZRrlzwDU, Spanish, 2026-12-03).
 */
export function parseVTT(raw: string): CueText[] {
  const blocks = readBlocks(raw)
  const isAuto = blocks.some((b) => b.lines.some((l) => l.includes('<c>')))

  const pieces: Piece[] = []
  const manual: CueText[] = []

  for (const block of blocks) {
    // YouTube's ~10ms clean copies of a line already carried by a real cue.
    if (block.end - block.start < SNAPSHOT_MAX_SECONDS) continue
    if (block.lines.length === 0) continue

    const tagged = block.lines[block.lines.length - 1]?.includes('<c>') ?? false

    if (tagged) {
      pieces.push(...piecesFromTagged(block))
      continue
    }

    if (isAuto) {
      // Rolling text without tags: again only the last line is new.
      const text = cleanCueText(block.lines[block.lines.length - 1] ?? '')
      if (text) pieces.push({ start: block.start, end: block.end, text })
      continue
    }

    const text = cleanCueText(block.lines.join(' '))
    if (text) manual.push({ start: block.start, end: block.end, text })
  }

  if (!isAuto) return clausesFromLines(manual)

  return groupIntoClauses(pieces, lacksPunctuation(pieces))
}

/**
 * Cut an uploaded track into clauses across its cues.
 *
 * Its cues were taken for sentences and spoken one each, but they are lines,
 * cut where they wrap: my-iJ1aQWM8 (2026-12-15) ended 298 of its 397 cues
 * mid-clause, each a line said quickly and then a silence before the rest of
 * its sentence. A cue has no word timing, so each word is placed in proportion
 * to where its text sits in the cue, and the words are grouped by the rules a
 * transcription is.
 *
 * A silence between cues of PAUSE_SECONDS or more ends a clause whatever the
 * punctuation: words after it would otherwise be said before they are spoken.
 */
function clausesFromLines(lines: CueText[]): CueText[] {
  const runs: Piece[][] = []
  let run: Piece[] = []
  lines.forEach((line, i) => {
    const prev = lines[i - 1]
    if (prev && line.start - prev.end >= PAUSE_SECONDS && run.length > 0) {
      runs.push(run)
      run = []
    }
    run.push(...wordsOf(line))
  })
  if (run.length > 0) runs.push(run)

  const bare = lacksPunctuation(runs.flat())
  return runs.flatMap((r) => groupIntoClauses(r, bare))
}

/** One piece per word, each starting at the share of the cue's time the text before it takes. */
function wordsOf(line: CueText): Piece[] {
  const words = line.text.split(/\s+/).filter(Boolean)
  const total = words.join(' ').length
  if (total === 0) return []
  const at = (offset: number) => line.start + ((line.end - line.start) * offset) / total
  const pieces: Piece[] = []
  let offset = 0
  for (const text of words) {
    const start = at(offset)
    const prev = pieces[pieces.length - 1]
    if (prev) prev.end = start
    pieces.push({ start, end: line.end, text })
    offset += text.length + 1
  }
  return pieces
}
