import { apiFetch, apiJSON, HttpError } from '@/shared/api/http'
import type { TranslationStyle } from '@/features/watch/domain/translation-style'
import type {
  Clip,
  ClipCaptions,
  ClipChannel,
  ClipChoice,
  ClipWatch,
  NarrationStatus,
  Reaction,
} from '../domain/clip'

type RawClip = {
  id: string
  handle: string
  channelName?: string
  text?: string
  width?: number
  height?: number
  durationSeconds?: number
  likes?: number
  viewCount?: number
  publishedAt?: string
  reaction?: string
  saved?: boolean
  followed?: boolean
  captions?: { videoId?: string; url?: string; vietnameseUrl?: string }
}

type RawNarration = {
  status?: string
  done?: number
  cues?: { startSeconds?: number; durationSeconds?: number; clipUrl?: string }[]
}

function reactionOf(raw: string | undefined): Reaction {
  return raw === 'like' || raw === 'dislike' ? raw : 'none'
}

function captionsOf(raw: RawClip['captions']): ClipCaptions | null {
  if (!raw?.videoId || !raw.url) return null
  return {
    videoId: raw.videoId,
    url: raw.url,
    vietnameseUrl: raw.vietnameseUrl ?? '',
  }
}

export function toClip(raw: RawClip): Clip {
  return {
    id: raw.id,
    handle: raw.handle,
    channelName: raw.channelName || raw.handle,
    text: (raw.text ?? '').trim(),
    aspect: raw.width && raw.height ? raw.width / raw.height : 0,
    durationSeconds: raw.durationSeconds ?? 0,
    likes: raw.likes ?? 0,
    viewCount: raw.viewCount ?? 0,
    publishedAt: raw.publishedAt ?? '',
    reaction: reactionOf(raw.reaction),
    saved: raw.saved ?? false,
    followed: raw.followed ?? false,
    captions: captionsOf(raw.captions),
  }
}

export function toNarration(raw: RawNarration): NarrationStatus {
  return {
    status: raw.status === 'idle' ? 'idle' : raw.status === 'running' ? 'working' : 'over',
    done: raw.done ?? 0,
    lines: (raw.cues ?? []).flatMap((cue) =>
      cue.clipUrl
        ? [
            {
              startSeconds: cue.startSeconds ?? 0,
              durationSeconds: cue.durationSeconds ?? 0,
              url: cue.clipUrl,
            },
          ]
        : [],
    ),
  }
}

const clipPath = (id: string, rest: string) => `/api/clips/${encodeURIComponent(id)}/${rest}`

export const clipFileURL = (id: string) => clipPath(id, 'file')
export const clipCoverURL = (id: string) => clipPath(id, 'cover')
export const clipAvatarURL = (id: string) => clipPath(id, 'avatar')

const put = (path: string, body?: unknown) =>
  apiJSON<void>(path, { method: 'PUT', body: body === undefined ? undefined : JSON.stringify(body) })
const remove = (path: string) => apiJSON<void>(path, { method: 'DELETE' })

const narrationPath = (videoId: string, query: Record<string, string>) =>
  `/api/videos/${encodeURIComponent(videoId)}/narration?${new URLSearchParams(query)}`

export const clipsRepository = {
  async next(count: number, have: string[]): Promise<Clip[]> {
    const query = new URLSearchParams({ count: String(count), have: have.join(',') })
    const { clips } = await apiJSON<{ clips: RawClip[] | null }>(`/api/clips/next?${query}`)
    return (clips ?? []).map(toClip)
  },

  async saved(offset: number): Promise<Clip[]> {
    const { clips } = await apiJSON<{ clips: RawClip[] | null }>(`/api/clips/saved?offset=${offset}`)
    return (clips ?? []).map(toClip)
  },

  /**
   * As `profile`, whose watch it was, whoever is using the browser by now; and
   * kept alive, for the last one is sent by a page that is going away.
   */
  async watched({ clipId, seconds, loops }: ClipWatch, profile: string): Promise<void> {
    const response = await apiFetch(
      clipPath(clipId, 'view'),
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ watchedSeconds: seconds, loops }),
        keepalive: true,
      },
      profile,
    )
    if (!response.ok) throw new HttpError(response.status, response.statusText)
  },

  react: (id: string, reaction: Reaction) => put(clipPath(id, 'reaction'), { reaction }),
  save: (id: string, saved: boolean) => (saved ? put : remove)(clipPath(id, 'saved')),

  follow: (handle: string, followed: boolean) =>
    (followed ? put : remove)(`/api/clip-channels/${encodeURIComponent(handle)}`),
  async followed(): Promise<ClipChannel[]> {
    const { channels } = await apiJSON<{ channels: { handle: string; name?: string }[] | null }>('/api/clip-channels')
    return (channels ?? []).map(({ handle, name }) => ({ handle, name: name || handle }))
  },

  async genres(): Promise<ClipChoice[]> {
    return (await apiJSON<{ genres: ClipChoice[] | null }>('/api/clips/genres')).genres ?? []
  },
  chooseGenres: (keys: string[]) => put('/api/clips/genres', { keys }),
  async regions(): Promise<ClipChoice[]> {
    return (await apiJSON<{ regions: ClipChoice[] | null }>('/api/clips/regions')).regions ?? []
  },
  chooseRegions: (keys: string[]) => put('/api/clips/regions', { keys }),

  async captions(url: string): Promise<string> {
    const response = await apiFetch(url)
    if (!response.ok) throw new HttpError(response.status, response.statusText)
    return response.text()
  },

  /** Makes the clip's first lines ready before it is turned to. */
  prepareSpeech: (id: string, style: TranslationStyle, voice: string) => {
    const query = new URLSearchParams({ style, voice })
    return apiJSON<void>(clipPath(id, `speech?${query}`), { method: 'POST' })
  },

  startNarration: (videoId: string, style: TranslationStyle, voice: string) =>
    apiJSON<unknown>(narrationPath(videoId, { from: '0', style, voice }), { method: 'POST' }),
  narration: async (videoId: string, voice: string) =>
    toNarration(await apiJSON<RawNarration>(narrationPath(videoId, { voice }))),
  stopNarration: (videoId: string, voice: string) => remove(narrationPath(videoId, { voice })),
}

export type ClipsRepository = typeof clipsRepository
