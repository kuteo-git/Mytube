/**
 * The voice one video's translation is read in, chosen from the player for
 * that video alone (the gateway's translation_style.go).
 *
 * The draft is what the background sweep's local model wrote; the other three
 * are the configured model asked for a register. Each keeps its own partition
 * of the cache, so choosing one again costs nothing and a voice left half done
 * carries on where it stopped.
 */
export type TranslationStyle = 'draft' | 'chuan' | 'lay' | 'bua'

/** Every style, in the order the menu lists them. */
export const TRANSLATION_STYLES: readonly TranslationStyle[] = ['draft', 'chuan', 'lay', 'bua']

export function isTranslationStyle(value: unknown): value is TranslationStyle {
  return typeof value === 'string' && (TRANSLATION_STYLES as readonly string[]).includes(value)
}

/**
 * The cache partition a style's lines are kept in, for the configured model.
 *
 * Must match the gateway's stylePartition: the draft keeps the partition named
 * after the model, where every translation lived before there were styles; a
 * voice is named after itself, so a new prompt or a new model keeps its work.
 */
export function stylePartition(model: string, style: TranslationStyle): string {
  if (!model) return 'omniroute'
  return style === 'draft' ? `omniroute:${model}` : `style:${style}`
}

/** One style's row in the menu: how much of the video it has. */
export type StyleProgress = { id: TranslationStyle; translated: number; total: number }

/** What the gateway answers for a video's translation. */
export type VideoTranslation = {
  style: TranslationStyle
  /** False for a video already in Vietnamese, or with no captions. */
  translates: boolean
  styles: StyleProgress[]
}

/**
 * Whole percent of a style translated, or null when it is complete or not
 * begun: the menu marks only a voice left half done.
 */
export function partialPercent(row: StyleProgress): number | null {
  if (row.total <= 0 || row.translated <= 0 || row.translated >= row.total) return null
  return Math.min(99, Math.floor((row.translated / row.total) * 100))
}

/**
 * Whether choosing this style asks for anything: not when it is already the
 * one in use and has every line.
 */
export function choosingDoesSomething(current: VideoTranslation, style: TranslationStyle): boolean {
  if (current.style !== style) return true
  const row = current.styles.find((s) => s.id === style)
  return !row || row.translated < row.total
}
