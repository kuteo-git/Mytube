export type Reaction = 'none' | 'like' | 'dislike'

/** A clip's words, as the library keeps them for a video of its own. */
export type ClipCaptions = {
  /** The video its translation and its narration are asked for under. */
  videoId: string
  url: string
  /** Empty for a clip that speaks Vietnamese, which has its own words only. */
  vietnameseUrl: string
}

export type Clip = {
  id: string
  handle: string
  channelName: string
  text: string
  /** Width over height, 0 when the server does not know it. */
  aspect: number
  durationSeconds: number
  likes: number
  /** 0 when TikTok did not say. */
  viewCount: number
  /** Empty when TikTok did not say. */
  publishedAt: string
  reaction: Reaction
  saved: boolean
  followed: boolean
  captions: ClipCaptions | null
}

/** A genre or a country by the server's key, ticked or not. */
export type ClipChoice = { key: string; chosen: boolean }

export type ClipChannel = { handle: string; name: string }

/** One line of a clip's narration: a sound the server has made, and when it is due. */
export type SpokenLine = { startSeconds: number; durationSeconds: number; url: string }

export type NarrationStatus = {
  /** `idle` is a server that knows of no pass: it has restarted, or was never asked. */
  status: 'idle' | 'working' | 'over'
  done: number
  lines: SpokenLine[]
}

export type ClipWatch = { clipId: string; seconds: number; loops: number }

/** The clip on TikTok, for somebody outside the house. */
export function originalLink(clip: Pick<Clip, 'handle' | 'id'>): string {
  return `https://www.tiktok.com/@${clip.handle}/video/${clip.id}`
}

/**
 * Whether a clip may fill an upright screen, a little cut from its sides. A
 * wider one is always whole: filled, it would lose two thirds of itself.
 */
export function mayFill(aspect: number): boolean {
  return aspect >= 0.01 && aspect <= 0.65
}
