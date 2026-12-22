import { ChevronDown, Pin, ThumbsDown, ThumbsUp, RefreshCw } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import type { Comment } from '@/features/catalog/domain/video'
import { useComments, useFetchComments } from '@/features/catalog/application/queries'
import { Avatar } from '@/shared/ui/primitives'
import { InfiniteList } from '@/shared/ui/InfiniteList'

import { hueFromId } from '@/shared/lib/hue'
import { useFormat } from '@/shared/lib/useFormat'
import { useTranslation } from 'react-i18next'

/**
 * Folded until its heading is pressed, as on the phone: nothing is asked for
 * before then. Opening a video used to ask YouTube for its comments at once,
 * and on 2026-12-21 that request was the one YouTube refused, four times in
 * twenty minutes, each refusal holding back every yt-dlp call for two.
 *
 * Keyed by video at the call site, so a new video starts folded.
 */
export function CommentSection({ videoId }: { videoId: string }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const { data, isPending, isError, refetch, fetchNextPage, hasNextPage, isFetchingNextPage } = useComments(
    videoId,
    open,
  )
  const fetchComments = useFetchComments(videoId)
  const [autoFetched, setAutoFetched] = useState(false)

  const handleLoadMore = useCallback(() => {
    void fetchNextPage()
  }, [fetchNextPage])

  // YouTube's comments, asked for once per video, when the catalogue has none.
  useEffect(() => {
    if (!open || isPending || autoFetched || fetchComments.isPending) return
    if (data && data.totalCount === 0) {
      setAutoFetched(true)
      fetchComments.mutate()
    }
  }, [open, data?.totalCount, isPending, autoFetched])

  return (
    <section className="mt-6" aria-label={t('ui.comments')}>
      {/* No "Sort by". It was a button with no handler — §5's one prohibition,
          and it had been sitting here long enough to look like a feature. */}
      <h2>
        <button
          type="button"
          aria-expanded={open}
          onClick={() => setOpen((o) => !o)}
          className="flex w-full items-center justify-between rounded-xl px-3 py-2 text-left text-xl font-bold transition-colors hover:bg-surface-hover"
        >
          {/* A count only once YouTube has none left: while they are read a page
              at a time, what is held is not how many the video has. */}
          {open && data?.complete && data.totalCount ? t('comments.count', { count: data.totalCount }) : t('ui.comments')}
          <ChevronDown
            size={20}
            className="transition-transform duration-150 ease-out"
            style={{ transform: open ? 'rotate(180deg)' : undefined }}
          />
        </button>
      </h2>

      {open && (
        <CommentBody
          data={data}
          listFailed={isError}
          onRetryList={() => void refetch()}
          fetchComments={fetchComments}
          hasMore={Boolean(hasNextPage)}
          loadingMore={isFetchingNextPage}
          onLoadMore={handleLoadMore}
        />
      )}
    </section>
  )
}

function CommentBody({
  data,
  listFailed,
  onRetryList,
  fetchComments,
  hasMore,
  loadingMore,
  onLoadMore,
}: {
  data: { comments: Comment[]; moreRefused?: boolean } | undefined
  /** The catalogue's list itself could not be read: no data is coming. */
  listFailed: boolean
  onRetryList: () => void
  fetchComments: ReturnType<typeof useFetchComments>
  hasMore: boolean
  loadingMore: boolean
  onLoadMore: () => void
}) {
  const { t } = useTranslation()
  return (
    <>

      {/* No box to write in, and that is a decision rather than an omission.
          The gateway accepts a comment and writes it into this household's own
          catalogue — it never reaches YouTube. Under two thousand real YouTube
          comments that reads as a reply to them, and it would be a reply nobody
          outside this house will ever see. */}

      {(fetchComments.isPending || (!data && !listFailed)) && (
        <div className="mt-6 flex flex-col gap-5">
          {Array.from({ length: 3 }).map((_, i) => (
            <div key={i} className="flex gap-3">
              <div className="h-10 w-10 shrink-0 animate-pulse rounded-full bg-surface" />
              <div className="flex-1 space-y-2">
                <div className="h-3 w-24 animate-pulse rounded bg-surface" />
                <div className="h-3 w-full animate-pulse rounded bg-surface" />
                <div className="h-3 w-2/3 animate-pulse rounded bg-surface" />
              </div>
            </div>
          ))}
        </div>
      )}

      {/*
        Nothing came back, and the two reasons read the same to a viewer.

        `isError` is the request itself going wrong; `unavailable` is YouTube
        declining to answer, which arrives under a 200 because nothing here is
        broken — it used to be a 500, and a page where the video played
        perfectly well reported an internal server error. Both offer the same
        Retry, because both are usually over by the next press.
      */}
      {(listFailed || fetchComments.isError || fetchComments.data?.unavailable) && (
        <div className="mt-6 flex flex-col items-start gap-3 rounded-lg bg-surface p-4">
          <p className="text-sm text-text-2">
            {fetchComments.data?.unavailable && !listFailed
              ? t('comments.noneReturned')
              : t('comments.couldNotLoad')}
          </p>
          <button
            type="button"
            onClick={() => (listFailed ? onRetryList() : fetchComments.mutate())}
            className="flex items-center gap-2 rounded-lg bg-surface-hover px-4 py-2 text-sm font-medium transition-colors hover:bg-white/15"
          >
            <RefreshCw size={14} />
            {t('common.retry')}
          </button>
        </div>
      )}

      {!fetchComments.isPending && data && (
        <ul className="mt-6 flex flex-col gap-5">
          {data.comments.map((comment) => (
            <li key={comment.id}>
              <CommentThread comment={comment} />
            </li>
          ))}
        </ul>
      )}

      <InfiniteList hasMore={hasMore} isLoading={loadingMore} onLoadMore={onLoadMore} />

      {/* YouTube refused the next page for now: the list stops here without
          being over, and asking again reads on. */}
      {data?.moreRefused && (
        <div className="mt-5 flex items-center gap-3">
          <p className="text-sm text-text-2">{t('comments.couldNotLoad')}</p>
          <button
            type="button"
            onClick={onRetryList}
            className="flex items-center gap-2 rounded-lg bg-surface-hover px-4 py-2 text-sm font-medium transition-colors hover:bg-white/15"
          >
            <RefreshCw size={14} />
            {t('common.retry')}
          </button>
        </div>
      )}
    </>
  )
}

function CommentThread({ comment }: { comment: Comment }) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const [showReplies, setShowReplies] = useState(false)
  const replies = comment.replies ?? []

  return (
    <article className="flex gap-3">
      <Avatar
        hue={hueFromId(comment.authorHandle)}
        name={comment.authorHandle.replace('@', '')}
        size={40}
      />

      <div className="min-w-0 flex-1">
        {comment.pinnedBy && (
          <p className="mb-1 flex items-center gap-1.5 text-xs text-text-2">
            <Pin size={14} /> {t('more.pinnedByName', { name: comment.pinnedBy })}
          </p>
        )}
        <p className="flex items-center gap-2 text-[13px] font-medium">
          {comment.authorHandle}
          <span className="text-xs font-normal text-text-2">
            {fmt.relative(comment.publishedAt)}
          </span>
        </p>
        <p className="mt-1 text-sm whitespace-pre-line">{comment.text}</p>

        <div className="mt-1.5 flex items-center gap-2 text-text-2">
          <button
            type="button"
            aria-label={t('comments.like')}
            className="grid h-8 w-8 place-items-center rounded-full hover:bg-surface-hover"
          >
            <ThumbsUp size={16} />
          </button>
          <span className="text-xs">{fmt.count(comment.likeCount)}</span>
          <button
            type="button"
            aria-label={t('comments.dislike')}
            className="grid h-8 w-8 place-items-center rounded-full hover:bg-surface-hover"
          >
            <ThumbsDown size={16} />
          </button>
          <button
            type="button"
            className="ml-2 rounded-full px-3 py-1.5 text-xs font-medium hover:bg-surface-hover"
          >
            {t('more.reply')}
          </button>
        </div>

        {replies.length > 0 && (
          <>
            <button
              type="button"
              aria-expanded={showReplies}
              onClick={() => setShowReplies((s) => !s)}
              className="mt-1 flex items-center gap-2 rounded-full px-3 py-1.5 text-sm font-medium text-link hover:bg-link/10"
            >
              <ChevronDown
                size={18}
                className="transition-transform duration-150 ease-out"
                style={{ transform: showReplies ? 'rotate(180deg)' : undefined }}
              />
              {replies.length} {replies.length === 1 ? 'reply' : 'replies'}
            </button>

            {showReplies && (
              <ul className="mt-3 flex flex-col gap-4">
                {replies.map((reply) => (
                  <li key={reply.id}>
                    <CommentThread comment={reply} />
                  </li>
                ))}
              </ul>
            )}
          </>
        )}
      </div>
    </article>
  )
}
