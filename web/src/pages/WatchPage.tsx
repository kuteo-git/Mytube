import { resumeFrom } from '@/features/watch/application/last-watched'
import clsx from 'clsx'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { usePopular, useUpNext, useVideo } from '@/features/catalog/application/queries'
import {
  castSongs,
  useCastControls,
  useFilmEndsCast,
  useKeepSpeakersList,
  useFollowSpeaker,
  useOpenedOnSpeaker,
  useSpeakerPlaying,
} from '@/features/cast/application/queries'
import { QueueList } from '@/features/cast/ui/SpeakerControls'
import { recordAutoplayHop } from '@/features/watch/application/autoplay'
import { fromCatalogVideo, keepList, keptSearch, listQuery, useQueue, type KeptList } from '@/features/watch/application/queue'
import { useArrangedQueue, useArrangedUpNext } from '@/features/watch/application/up-next-edit'
import { arrivedByAdvancing, markAdvancedTo, useWatchTrail } from '@/features/watch/application/trail'
import { usePlayer } from '@/features/watch/application/player-context'
import { useSearchesByAgent } from '@/features/agent/application/search-mode'
import type { AgentVideo } from '@/features/agent/application/use-agent'
import { VideoAgentConversation, VideoAgentPanel, VideoChapters } from '@/features/agent/ui/VideoAgentPanel'
import { CommentSection } from '@/features/watch/ui/CommentSection'
import { DescriptionBox } from '@/features/watch/ui/DescriptionBox'
import { QueueRail } from '@/features/watch/ui/QueueRail'
import { AskOrRail, UpNextRail, type RailAsk } from '@/features/watch/ui/UpNextRail'
import { useSuggestionsHidden, useTwoColumns } from '@/features/watch/application/suggestions'
import { VideoActions } from '@/features/watch/ui/VideoActions'
import { filmIdOf } from '@/features/films/domain/film'
import { FilmEpisodePanel, FilmWatchInfo } from '@/features/films/ui/FilmWatchInfo'
import { hueFromId } from '@/shared/lib/hue'
import { mediaURL } from '@/shared/lib/media'
import { useTranslation } from 'react-i18next'
import { useFormat } from '@/shared/lib/useFormat'
import { describeVideo } from '@/features/catalog/ui/describe-video'

export function WatchPage() {
  const { t } = useTranslation()
  const fmt = useFormat()
  const { videoId } = useParams()
  const { data: video, isPending, isError } = useVideo(videoId)
  const { data: upNext } = useUpNext(videoId)
  // The last resort behind "next". Cheap and cached, and it is what keeps the
  // button alive once every suggestion has already been played this sitting.
  const { data: popular } = usePopular(50)
  const queue = useQueue(videoId)
  // The list played through, as arranged by hand once it is.
  const list = useArrangedQueue(queue, videoId)
  const trail = useWatchTrail(videoId)
  // Up next's chip, and the rows as arranged by hand under it.
  const [channelFilter, setChannelFilter] = useState<string>()
  const navigate = useNavigate()
  const { slotRef, activate, seekTo, playhead } = usePlayer()
  // The agent over this video, where the household asks with it.
  const [searchesByAgent] = useSearchesByAgent()
  // A passage the agent found in the captions opens where it is said (?t=83).
  const [params] = useSearchParams()
  const openAt = openingSecond(params.get('t'))
  const query = listQuery(params.toString())

  // "Next" must always have an answer.
  //
  // Each step is a weaker claim than the one above it, and the list only ever
  // runs out if the library itself holds nothing else. A dead Next button is
  // worse than a repeat: someone playing music does not want the room to go
  // quiet because the recommender ran out of ideas it had not already used.
  //
  //   1. the queue, when playing through an explicit list
  //   2. the best suggestion not already played this sitting
  //   3. anything popular not already played this sitting
  //   4. only now, something already seen
  //
  // Every "not already played" option comes before every "already played" one,
  // and that ordering is the point rather than a preference. An earlier version
  // put unfiltered suggestions ahead of unseen popular ones, so the moment the
  // suggestions ran dry it started handing back the video just watched — which
  // is a loop, reintroduced by the very fallback meant to stop the button dying.
  // Suggestions are better than popularity, but nothing is worse than going
  // round in a circle.
  const unseen = (video: { id: string }) => !trail.has(video.id) && video.id !== videoId
  // A film is followed by what the server puts after it (an episode by the
  // next one), never by the YouTube videos that fill in for anyone else.
  const filmId = video ? filmIdOf(video) : undefined
  const fallback = filmId ? undefined : popular
  // Suggestions follow the list, none of them a row of it: played, passed
  // over or taken away, it would send autoplay round the list again.
  const listed = new Set([...queue.items.map((it) => it.id), ...queue.removed])
  const fresh = (video: { id: string }) => unseen(video) && !listed.has(video.id)
  const rail = useArrangedUpNext(video, channelFilter, trail, listed)
  // Once arranged, what is shown is the list played through, suggestions too
  // when one of them was moved: the next video opens in it, and a speaker is
  // sent it.
  const edited: KeptList | undefined =
    rail.edited && list.items.length > 0
      ? {
          label: queue.label,
          items: [...list.items, ...rail.shown.map(fromCatalogVideo)],
          removed: [...(list.edited?.removed ?? queue.removed), ...rail.edited.list.removed],
        }
      : (rail.edited?.list ?? list.edited)
  const editedSearch = edited ? keptSearch(edited) : ''
  const listSearch = editedSearch || queue.search
  const railSearch = rail.edited ? editedSearch : ''
  const next =
    list.next ??
    rail.shown.find(fresh) ??
    upNext?.find(fresh) ??
    fallback?.find(fresh) ??
    upNext?.find((video) => video.id !== videoId) ??
    fallback?.find((video) => video.id !== videoId)
  const nextInQueue = Boolean(list.next)
  // An arrangement outlives the tab: kept in this browser, and named by the
  // address, which a reload or a browser restarted reads. The router is not
  // told, so nothing on the page starts over while a row is dragged.
  const lastKept = useRef({ videoId, search: '' })
  useEffect(() => {
    if (!edited) return
    const instead = lastKept.current.videoId === videoId ? lastKept.current.search : ''
    lastKept.current = { videoId, search: keepList(edited, instead) }
    window.history.replaceState(window.history.state, '', window.location.pathname + editedSearch)
  }, [editedSearch, videoId])

  // Whether this video was arrived at by advancing rather than by being chosen.
  //
  // Advancing means "play me the next thing", so it starts at the beginning
  // even for a video watched before — dropping someone into the middle of a
  // track they did not pick reads as a glitch. Worse, a video watched to the
  // end has its position saved near the end, so resuming would run out almost
  // immediately and advance again, skating through the list.
  //
  // Read from sessionStorage rather than held in state here. Two previous
  // attempts kept this in React state and both lost it somewhere between the
  // navigation, the query refetch and the player mounting, in a way that could
  // not be reproduced by reading the code. A timestamped marker cannot be lost
  // by any of that, and expires on its own.
  const startAtBeginning = arrivedByAdvancing(videoId)

  // While this profile casts, a video chosen here plays on that speaker, with
  // its list and the suggestions after it, as the page shows them and as on
  // the phone; never a film or a broadcast, which a speaker does not play.
  const resumeAt = startAtBeginning
    ? 0
    : resumeFrom(video?.userState?.watchPositionSeconds ?? 0, video?.durationSeconds ?? 0)
  const speakerUpcoming =
    queue.pending || rail.pending
      ? undefined
      : castSongs([
          ...(list.currentIndex >= 0 ? list.items.slice(list.currentIndex + 1) : []),
          ...rail.shown.map(fromCatalogVideo),
        ])
  // The cast button sends the same. A string, so the activation re-runs when the list changes and not on every
  // render that builds a new array with the same ids.
  const speakerUpcomingKey = (speakerUpcoming ?? []).map((song) => song.videoId).join(',')
  const onSpeaker = useOpenedOnSpeaker(
    video && { id: video.id, castable: !filmId && !video.isLiveNow },
    speakerUpcoming,
    openAt ?? resumeAt,
  )
  // While the speaker plays this video, the picture is its card (AppShell's
  // host draws it), up next is its queue, and the page follows its song.
  const stage = useSpeakerPlaying(videoId)
  // While the speaker plays this video there is no player here: the agent's
  // times seek the speaker and resume it, and a question is asked at the
  // speaker's second, as on the phone.
  const castControls = useCastControls(stage?.id ?? '')
  const onStage = useRef({ stage, castControls })
  useEffect(() => {
    onStage.current = { stage, castControls }
  })
  const agentVideo = useMemo<AgentVideo | undefined>(
    () =>
      videoId
        ? {
            videoId,
            playhead: () => onStage.current.stage?.positionSeconds ?? playhead(),
            onSeek: (seconds: number) => {
              const { stage: speaker, castControls: controls } = onStage.current
              if (!speaker) return seekTo(seconds)
              controls.seek.mutate(seconds)
              if (speaker.state === 'paused') controls.resume.mutate()
            },
          }
        : undefined,
    [videoId, playhead, seekTo],
  )
  useFollowSpeaker(videoId ?? '')
  useKeepSpeakersList(stage, speakerUpcoming, queue.label || t('upNext.title'))
  useFilmEndsCast(filmId)

  const [suggestionsHidden] = useSuggestionsHidden()
  // The agent beside the picture when there is a column there, so the video
  // is watched while it is asked; under the picture otherwise.
  const twoColumns = useTwoColumns()
  const [askingBeside, setAskingBeside] = useState(false)
  // The video the beside panel was opened over: its field takes focus there
  // only, never on the videos autoplay moves on to.
  const [askedOver, setAskedOver] = useState<string>()

  const onPlayNext = next
    ? () => {
        recordAutoplayHop()
        markAdvancedTo(next.id)
        // Staying inside the queue means carrying it along; a
        // recommendation is a fresh start with no list, unless up next was
        // arranged, which makes it the list.
        navigate(`/watch/${next.id}${nextInQueue ? listSearch : railSearch}`)
      }
    : undefined

  // Register the video with the player context so AppShell can render it.
  // The Player instance lives in AppShell and is portal'd here.
  useEffect(() => {
    if (!video || isPending || isError) return
    activate({
      videoId: video.id,
      title: video.title,
      channelTitle: video.channel.name,
      hue: hueFromId(video.id),
      durationSeconds: video.durationSeconds,
      initialPositionSeconds: openAt ?? resumeAt,
      autoplay: !onSpeaker,
      mediaState: video.mediaState,
      subtitles: video.subtitles,
      thumbnailURL: mediaURL(video.thumbnailPath) || undefined,
      nextVideoTitle: next?.title,
      onPlayNext,
      castUpcoming: speakerUpcoming ?? [],
      listQuery: editedSearch || query,
    })
  }, [video, isPending, isError, resumeAt, onSpeaker, openAt, next?.title, activate, speakerUpcomingKey, query, editedSearch, listSearch])

  // Leaving the watch page needs no teardown. The player host lives in AppShell
  // and works out its own shape from the route, so unmounting this page simply
  // takes the slot away and the host moves to the corner. An earlier version
  // tore the player down here and rebuilt it elsewhere, which is precisely what
  // stopped the video.

  if (isPending) {
    return (
      <div className="mx-auto max-w-[1754px] px-4 py-6 min-[700px]:px-6">
        <div className="aspect-video w-full max-w-[1280px] animate-pulse rounded-xl bg-surface" />
      </div>
    )
  }

  if (isError || !video) {
    return <p className="p-16 text-center text-text-2">{t('pages.watch.notFound')}</p>
  }

  const asksHere = searchesByAgent && agentVideo !== undefined && video.mediaState !== 'UNAVAILABLE'
  const asksBeside = asksHere && twoColumns && !suggestionsHidden
  const askBeside = () => {
    setAskingBeside(true)
    setAskedOver(agentVideo?.videoId)
  }
  const leaveAsking = () => setAskingBeside(false)
  const besidePanel = agentVideo && (
    <VideoAgentConversation
      key={agentVideo.videoId}
      video={agentVideo}
      fill
      onClose={leaveAsking}
      focusField={askedOver === agentVideo.videoId}
    />
  )
  const railAsk: RailAsk | undefined =
    asksBeside && besidePanel
      ? { active: askingBeside, onAsk: askBeside, onLeave: leaveAsking, panel: besidePanel }
      : undefined

  return (
    <div
      // `min-[1000px]` is TWO_COLUMN_WIDTH in features/watch/application/
      // suggestions.ts, which decides whether the player draws the switch that
      // hides the rail. Tailwind compiles this class, so it cannot read that
      // constant — the two have to be changed together.
      className="mx-auto flex max-w-[1754px] flex-col gap-6 px-4 py-0 min-[700px]:px-6 min-[700px]:py-6
                 min-[1000px]:flex-row
                 pt-[calc(56.25vw+var(--safe-top))] min-[700px]:pt-6"
    >
      {/* The reserve is the player's height and nothing else.

          It used to add the top bar's height as well, which was counted twice:
          the content already begins below the bar. That was true when the bar
          was `sticky` — a sticky element still takes its place in the flow —
          and it is true now for a plainer reason, since the bar sits above the
          scrolling region rather than inside it. The result was a gap of
          exactly one top bar between the picture and the title.

          56.25vw is 9/16 of the width — the same 16:9 the player host computes
          for itself on a phone. Two expressions of one number, which is a thing
          to be careful of: changing the shape means changing both.

          `--safe-top` joins it because the picture is pinned below the status
          bar rather than at the very top: the watch screen on a phone has no
          header, so the notch is the only thing above the player and the
          reserve has to account for it or the title hides behind the film. */}
      {/* The 1280px cap belongs to the two-column layout: it stops the picture
          from crowding the rail beside it on a wide screen. With the rail
          hidden there is nothing to leave room for, so the cap goes and the
          column grows to the page's own width.

          Measured before this: at a 1920 viewport, hiding the suggestions
          changed the player by not one pixel and left 541px of empty screen to
          the right of it. The first loop missed it entirely because it ran at
          1440, where the column had not yet reached the cap and so did grow —
          a viewport narrow enough to hide the bug being looked for. */}
      <div className={clsx('min-w-0 flex-1', !suggestionsHidden && 'max-w-[1280px]')}>
        {/* The player's slot. AppShell measures this div and positions the player
            host over it — the player is never a child of this page, which is what
            lets it outlive the page. On mobile the host is pinned below the top
            bar instead, so the slot only reserves the space it would occupy. */}
        <div
          ref={slotRef}
          data-testid="player-slot"
          className={clsx('hidden aspect-video w-full rounded-xl bg-black min-[700px]:block')}
        />

        {asksHere && !asksBeside && agentVideo && (
          <div className="mt-3">
            <VideoAgentPanel key={agentVideo.videoId} video={agentVideo} />
          </div>
        )}

        {filmId ? (
          <FilmWatchInfo id={filmId} />
        ) : (
          <>
            <h1 className="mt-3 text-xl leading-7 font-bold">{video.title}</h1>
            <p className="mt-1 text-sm text-text-2 empty:hidden">{describeVideo(video, fmt)}</p>

            {/* Under the title, before the actions: where a viewer looks for what is in the video. */}
            {searchesByAgent && (
              // Hidden when empty: a video with no chapters keeps the old spacing.
              <div className="mt-3 empty:hidden">
                <VideoChapters
                  videoId={video.id}
                  thumbnailPath={video.thumbnailPath}
                  playhead={agentVideo?.playhead ?? playhead}
                  onSeek={agentVideo?.onSeek ?? seekTo}
                />
              </div>
            )}

            <div className="mt-3">
              <VideoActions video={video} likeCount={video.likeCount} />
            </div>

            <div className="mt-3">
              <DescriptionBox video={video} />
            </div>
          </>
        )}

        {/* Not for a video YouTube will not hand over: opened, the section
            asks YouTube for comments when it has none, a request to an
            endpoint that can only answer "no" — which is how this was found:
            a 500 on /comments/fetch. */}
        {video.mediaState !== 'UNAVAILABLE' && !filmId && (
          <CommentSection key={video.id} videoId={video.id} />
        )}
      </div>

      {/* Hidden from the player's own control row. The column simply goes, and
          the main one grows into the space up to its own maximum — the player
          host measures that slot every frame, so the picture follows without
          anything here telling it to. */}
      <div className={clsx('w-full shrink-0 min-[1000px]:w-[402px]', suggestionsHidden && 'hidden')}>
        {/* The queue replaces the recommendation rail rather than sitting
            beside it: while playing through a list, what comes next is already
            decided, and offering a competing list would just be noise. */}
        {stage ? (
          <section className="rounded-xl bg-surface p-3">
            <QueueList session={stage} />
          </section>
        ) : queue.items.length > 0 ? (
          <RailBesideAsk ask={railAsk}>
            <div className="flex flex-col gap-4">
              <QueueRail
                items={list.items}
                currentIndex={list.currentIndex}
                search={listSearch}
                label={queue.label}
                onMove={list.move}
                onRemove={list.remove}
              />
              {!filmId && (
                <UpNextRail
                  current={video}
                  videos={rail.shown}
                  channelFilter={channelFilter}
                  onChannelFilter={setChannelFilter}
                  onMove={rail.move}
                  onRemove={rail.remove}
                  rowSearch={railSearch}
                  heading={t('upNext.afterList')}
                />
              )}
            </div>
          </RailBesideAsk>
        ) : filmId && video.kind === 'episode' ? (
          <RailBesideAsk ask={railAsk}>
            <FilmEpisodePanel id={filmId} />
          </RailBesideAsk>
        ) : (
          <UpNextRail
            current={video}
            videos={rail.shown}
            channelFilter={channelFilter}
            onChannelFilter={setChannelFilter}
            onMove={rail.move}
            onRemove={rail.remove}
            rowSearch={railSearch}
            ask={railAsk}
          />
        )}
      </div>
    </div>
  )
}

/** A rail without tabs of its own, with the agent's tab beside it where it is offered. */
function RailBesideAsk({ ask, children }: { ask: RailAsk | undefined; children: React.ReactNode }) {
  return ask ? <AskOrRail ask={ask}>{children}</AskOrRail> : <>{children}</>
}

/** The second a link names (`?t=`), or none when it names none or nonsense. */
export function openingSecond(raw: string | null): number | undefined {
  if (raw === null || raw.trim() === '') return undefined
  const n = Number(raw)
  return Number.isFinite(n) && n >= 0 ? Math.floor(n) : undefined
}
