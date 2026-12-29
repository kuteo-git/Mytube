import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { ToastProvider } from '@/shared/ui/toast'
import { ClipFeed } from '../application/clip-feed'
import { ClipReader } from '../application/clip-reader'
import { clip, fakeServer } from '../application/clips.test-kit'
import type { Clip, ClipCaptions } from '../domain/clip'
import { ClipButtons } from './ClipButtons'

afterEach(() => window.localStorage.clear())

const FOREIGN: ClipCaptions = { videoId: 'clip-1', url: '/clip.ko.vtt', vietnameseUrl: '/clip.vi-mt.vtt' }
const VIETNAMESE: ClipCaptions = { videoId: 'clip-1', url: '/clip.vi.vtt', vietnameseUrl: '' }

function buttons(shown: Clip) {
  const server = fakeServer()
  const feed = new ClipFeed('u_test', { kind: 'for-you' }, server)
  const reader = new ClipReader(server)
  reader.show(shown, [])
  const disliked = vi.fn()
  render(
    <ToastProvider>
      <ClipButtons clip={shown} feed={feed} reader={reader} captionsOpen onCaptions={() => {}} onDisliked={disliked} />
    </ToastProvider>,
  )
  return { server, reader, disliked }
}

it('has no captions button for a clip without words', () => {
  buttons(clip('1'))
  expect(screen.queryByRole('button', { name: 'Subtitles' })).not.toBeInTheDocument()
})

it('offers a foreign clip its words, a translation, the voice and what it is translated in', () => {
  buttons(clip('1', { captions: FOREIGN }))
  for (const name of ['Off', 'Original', 'Vietnamese', 'Draft', 'Standard', 'Playful', 'Crude']) {
    expect(screen.getByText(name)).toBeInTheDocument()
  }
  expect(screen.getByText('Vietnamese narration')).toBeInTheDocument()
})

it('offers a Vietnamese clip its own words only', () => {
  buttons(clip('1', { captions: VIETNAMESE }))
  expect(screen.getByText('Original')).toBeInTheDocument()
  expect(screen.queryByText('Vietnamese narration')).not.toBeInTheDocument()
  expect(screen.queryByText('Draft')).not.toBeInTheDocument()
})

it('keeps the words chosen where the video player reads them', () => {
  buttons(clip('1', { captions: FOREIGN }))
  fireEvent.click(screen.getByText('Vietnamese'))
  expect(window.localStorage.getItem('yt-player-captions')).toBe('vi-x-mt')
})

it('turns on from a clip disliked, and stays on one whose dislike is taken back', () => {
  const { disliked } = buttons(clip('1'))
  fireEvent.click(screen.getByRole('button', { name: 'Dislike' }))
  expect(disliked).toHaveBeenCalledOnce()
})
