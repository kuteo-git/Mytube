import { cleanCueText, parseVTTTime } from '@/features/watch/application/narration-vtt'

export type Cue = { start: number; end: number; text: string }

/**
 * A caption file's lines as they are written. The narration's own reader cuts
 * them again where a voice would breathe, which is not what is on the screen.
 */
export function readCues(vtt: string): Cue[] {
  return vtt
    .replace(/\r\n?/g, '\n')
    .split(/\n{2,}/)
    .flatMap((block) => {
      const lines = block.split('\n')
      const at = lines.findIndex((line) => line.includes('-->'))
      if (at < 0) return []
      const [from, to] = lines[at].split('-->')
      const start = parseVTTTime(from.trim())
      const end = parseVTTTime(to.trim().split(/\s+/)[0])
      const text = lines
        .slice(at + 1)
        .map(cleanCueText)
        .filter(Boolean)
        .join('\n')
      return text && end > start ? [{ start, end, text }] : []
    })
}

export function cueAt(cues: Cue[], seconds: number): string {
  return cues.find((cue) => seconds >= cue.start && seconds < cue.end)?.text ?? ''
}
