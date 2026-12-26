import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useLocation, useNavigate } from 'react-router-dom'
import { keepList, keptTokenOf, listQuery, type QueueItem } from '@/features/watch/application/queue'
import { useProfileScope } from '@/features/identity/application/use-profile-scope'
import { useToast } from '@/shared/ui/toast'
import {
  currentItem,
  endNeedsSaying,
  speakerFor,
  withSession,
  type CastDevice,
  type CastSession,
  type CastSong,
} from '../domain/cast'
import { castRepository } from '../infrastructure/cast-repository'

/**
 * How often a session is asked about.
 *
 * Every second while the remote is open, so a pause pressed on another phone
 * shows here within two; every five otherwise, which is only for the mini
 * bar's "something is playing on the R1". Neither runs in a hidden tab: React
 * Query stops a refetch interval while the document is hidden.
 */
export const REMOTE_POLL_MS = 1000
export const IDLE_POLL_MS = 5000

const devicesKey = ['cast', 'devices'] as const
const sessionsKey = ['cast', 'sessions'] as const
const sessionKey = (id: string) => ['cast', 'session', id] as const

/**
 * The speakers answering now.
 *
 * Asked once when a player appears and kept for a minute, because whether to
 * draw the cast button at all depends on it, and asked again whenever the
 * picker opens so the list in it is fresh.
 */
export function useCastDevices(enabled = true) {
  return useQuery<CastDevice[]>({
    queryKey: devicesKey,
    queryFn: castRepository.devices,
    enabled,
    staleTime: 60_000,
    retry: false,
  })
}

/** Sessions running anywhere in the house, for the mini bar. */
export function useCastSessions() {
  return useQuery<CastSession[]>({
    queryKey: sessionsKey,
    queryFn: castRepository.sessions,
    refetchInterval: IDLE_POLL_MS,
    retry: false,
  })
}

/**
 * The session the remote shows, ended ones included, so it can say why. Asked
 * every second while something shows it; `poll` false reads what was last
 * asked and asks nothing more.
 */
export function useCastSession(id: string | null, poll = true) {
  return useQuery<CastSession>({
    queryKey: sessionKey(id ?? ''),
    queryFn: () => castRepository.session(id!),
    enabled: Boolean(id),
    refetchInterval: poll ? REMOTE_POLL_MS : false,
    retry: false,
  })
}

/**
 * The cast this profile has running, as freshly as anything here has asked:
 * the session itself when a card or remote polls it, the house's list
 * otherwise. None once it has ended.
 */
export function useMySpeaker(poll = false): CastSession | undefined {
  const me = useProfileScope()
  const { data: sessions } = useCastSessions()
  const listed = speakerFor(sessions ?? [], me)
  const { data: live } = useCastSession(listed?.id ?? null, poll)
  const session = live && live.id === listed?.id ? live : listed
  return session && session.state !== 'ended' ? session : undefined
}

/**
 * This profile's cast while it plays `videoId`: the watch page then draws the
 * speaker's card where the picture is, as the phone does, and no player here.
 */
export function useSpeakerPlaying(videoId: string | undefined, poll = false): CastSession | undefined {
  const speaker = useMySpeaker(poll)
  return speaker && videoId !== undefined && currentItem(speaker)?.videoId === videoId ? speaker : undefined
}

/**
 * The watch page follows the speaker's song: showing the song the speaker was
 * on, it moves to the one the speaker moved to.
 */
export function useFollowSpeaker(videoId: string) {
  const speaker = useMySpeaker()
  const playing = speaker ? currentItem(speaker)?.videoId : undefined
  const navigate = useNavigate()
  const { search } = useLocation()
  const last = useRef(playing)
  useEffect(() => {
    const was = last.current
    last.current = playing
    if (was === videoId && playing && playing !== videoId) {
      // The list it was opened from goes along (the agent's answer, a
      // playlist): the speaker plays through it, and up next is still it
      // once the cast ends.
      navigate(`/watch/${encodeURIComponent(playing)}${listQuery(search)}`, { replace: true })
    }
  }, [playing, videoId, navigate, search])
}

/** A list's rows as a speaker is handed them. */
export const castSongs = (items: readonly QueueItem[]): CastSong[] =>
  items.map((it) => ({
    videoId: it.id,
    title: it.title,
    channelId: it.channelId,
    channel: it.channelName,
    durationSeconds: it.durationSeconds,
    viewCount: it.viewCount,
    publishedAt: it.publishedAt,
  }))

/**
 * One list, wherever it plays. While the speaker plays this page's video, what
 * follows it there is what follows it here: a list arranged at the speaker,
 * started from the phone, or lost with a browser restarted becomes the page's
 * own, so up next is still it once the cast ends. `upcoming` is what this page
 * would play next, undefined until known.
 */
export function useKeepSpeakersList(
  stage: CastSession | undefined,
  upcoming: readonly { videoId: string }[] | undefined,
  label: string,
) {
  const navigate = useNavigate()
  const { search } = useLocation()
  const playing = stage ? currentItem(stage)?.videoId : undefined
  const there = stage?.queue.slice(stage.currentIndex + 1).map((it) => it.videoId).join(',')
  const here = upcoming?.map((it) => it.videoId).join(',')
  const latest = useRef({ stage, label })
  useEffect(() => {
    latest.current = { stage, label }
  })
  useEffect(() => {
    const { stage: speaker, label: name } = latest.current
    if (!speaker || !playing || !there || here === undefined || here === there) return
    const items = speaker.queue.map(
      (it): QueueItem => ({
        id: it.videoId,
        title: it.title,
        channelName: it.channel,
        thumbnailUrl: it.thumbnailUrl,
        durationSeconds: it.durationSeconds,
        viewCount: it.viewCount,
        publishedAt: it.publishedAt,
      }),
    )
    const kept = keepList({ label: name, items })
    if (keptTokenOf(kept) !== keptTokenOf(search)) navigate(`/watch/${encodeURIComponent(playing)}${kept}`, { replace: true })
  }, [playing, there, here, search, navigate])
}

function useRemember() {
  const queryClient = useQueryClient()
  return (session: CastSession) => {
    queryClient.setQueryData(sessionKey(session.id), session)
    queryClient.setQueryData<CastSession[]>(sessionsKey, (listed) => withSession(listed ?? [], session))
    void queryClient.invalidateQueries({ queryKey: sessionsKey })
  }
}

export interface StartCastInput {
  device: Pick<CastDevice, 'id'>
  songs: CastSong[]
  startPositionSeconds: number
}

/**
 * Starts playing on a speaker. Only the watch page starts one, and there the
 * picture becomes the speaker's card (`useSpeakerPlaying`), so no remote opens.
 */
export function useStartCast() {
  const remember = useRemember()
  return useMutation({
    mutationFn: (input: StartCastInput) =>
      castRepository.start({
        deviceId: input.device.id,
        songs: input.songs,
        startIndex: 0,
        startPositionSeconds: Math.max(0, Math.round(input.startPositionSeconds)),
      }),
    onSuccess: remember,
  })
}

/**
 * A film never goes to a speaker: opening one ends this profile's cast, as
 * its stop button would, and the film plays here, as on the phone
 * (`CastStore.filmOpened`). Once per film opened.
 */
export function useFilmEndsCast(filmId: string | undefined) {
  const mine = useMySpeaker()
  const onSuccess = useRemember()
  const { mutate: stop } = useMutation({ mutationFn: (id: string) => castRepository.stop(id), onSuccess })
  const ended = useRef('')
  useEffect(() => {
    if (!filmId || !mine || ended.current === filmId) return
    ended.current = filmId
    stop(mine.id)
  }, [filmId, mine, stop])
}

/** Every command the remote sends, each answering with the session. */
export function useCastControls(id: string) {
  const onSuccess = useRemember()
  return {
    pause: useMutation({ mutationFn: () => castRepository.pause(id), onSuccess }),
    resume: useMutation({ mutationFn: () => castRepository.resume(id), onSuccess }),
    next: useMutation({ mutationFn: () => castRepository.next(id), onSuccess }),
    stop: useMutation({ mutationFn: () => castRepository.stop(id), onSuccess }),
    seek: useMutation({ mutationFn: (seconds: number) => castRepository.seek(id, seconds), onSuccess }),
    volume: useMutation({ mutationFn: (percent: number) => castRepository.volume(id, percent), onSuccess }),
    jump: useMutation({ mutationFn: (index: number) => castRepository.jump(id, index), onSuccess }),
    replaceQueue: useMutation({
      mutationFn: (edit: { version: number; videoIds: string[]; currentIndex: number }) =>
        castRepository.replaceQueue(id, edit.version, edit.videoIds, edit.currentIndex),
      onSuccess,
    }),
  }
}

/**
 * Says why this profile's cast ended when the viewer did not end it (the
 * speaker taken by another source, gone offline, failed: `endNeedsSaying`).
 * Mounted once, by the shell, whatever is on screen.
 */
export function useSayWhyCastEnded() {
  const speaker = useMySpeaker()
  const { data: sessions } = useCastSessions()
  const [watched, setWatched] = useState<string | null>(null)
  if (speaker && speaker.id !== watched) setWatched(speaker.id)
  const { data: live } = useCastSession(watched, false)
  const listed = sessions?.find((s) => s.id === watched)
  const ended = [live, listed].find((s) => s?.state === 'ended')
  const toast = useToast()
  const { t } = useTranslation()
  const said = useRef<string | null>(null)
  useEffect(() => {
    if (!ended || speaker || said.current === ended.id) return
    said.current = ended.id
    if (endNeedsSaying(ended.endedReason)) toast(t(`cast.ended.${ended.endedReason}` as 'cast.ended.failed'))
  }, [ended, speaker, toast, t])
}

/**
 * Sends a video chosen here to the speaker this profile is casting to, with
 * what follows it, as the phone does, instead of playing it in this browser.
 * Decided once per video, when it is first seen, so casting the video playing
 * here (the cast button) is not sent again, nor the song the page followed.
 *
 * True while the video belongs to the speaker: the page does not start it.
 * `upcoming` undefined is not known yet, and the video waits for it.
 */
export function useOpenedOnSpeaker(
  video: { id: string; castable: boolean } | undefined,
  upcoming: CastSong[] | undefined,
  startPositionSeconds: number,
): boolean {
  const mine = useMySpeaker()
  const start = useStartCast()
  const toast = useToast()
  const { t } = useTranslation()
  const [opened, setOpened] = useState<{ id: string; speaker?: CastSession }>()
  if (video && opened?.id !== video.id) {
    setOpened({ id: video.id, speaker: video.castable ? mine : undefined })
  }
  const sent = useRef('')
  const speaker = opened?.id === video?.id ? opened?.speaker : undefined

  useEffect(() => {
    if (!video || !speaker || upcoming === undefined || sent.current === video.id) return
    sent.current = video.id
    if (currentItem(speaker)?.videoId === video.id) return
    start.mutate(
      {
        device: speaker.device,
        songs: [{ videoId: video.id }, ...upcoming.filter((song) => song.videoId !== video.id)],
        startPositionSeconds,
      },
      { onError: () => toast(t('cast.failedStart')) },
    )
  }, [video, speaker, upcoming, startPositionSeconds, start, toast, t])

  return speaker !== undefined
}
