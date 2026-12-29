import { useEffect, useLayoutEffect, useState, type RefObject } from 'react'
import { loadNarrationAudioPrefs } from '@/features/settings/application/settings-prefs'
import { clipFileURL } from '../infrastructure/clipsRepository'
import { ClipDeck } from './clip-deck'
import type { ClipFeed } from './clip-feed'
import { ClipNarrator, TICK_MS } from './clip-narrator'
import { ClipReader } from './clip-reader'
import { WebSpeech } from './clip-speech'
import { useStore } from './store'

/** The video player's own level. Turned all the way down there, a clip would never be heard. */
function masterLevel(): number {
  return Number(window.localStorage.getItem('yt-player-volume')) || 1
}

/** Plays what `feed` holds, page by page, and reads it aloud. */
class ClipPlayback {
  readonly deck: ClipDeck
  readonly reader = new ClipReader()
  readonly narrator: ClipNarrator
  /** Paused by hand, which being covered and uncovered does not undo. */
  private paused = false

  constructor(
    readonly feed: ClipFeed,
    onGivenUp: (page: number) => void,
  ) {
    const master = masterLevel()
    const { voiceLevel, duckLevel } = loadNarrationAudioPrefs()
    this.deck = new ClipDeck(master, (id) => feed.leftAt(id), onGivenUp)
    this.narrator = new ClipNarrator(this.deck, new WebSpeech(), { voice: master * voiceLevel, duck: duckLevel })
  }

  turnTo(page: number) {
    // Before the deck turns: it gives back the level of the clip it spoke over.
    this.narrator.setLines([])
    const watched = this.deck.watchedSeconds
    this.paused = false
    this.deck.turnTo(page)
    this.deck.setPlaying(true)
    this.feed.turnTo(page, watched)
  }

  toggle() {
    const play = !this.deck.store.get().playing
    this.paused = !play
    this.deck.setPlaying(play)
  }

  uncover() {
    this.deck.setPlaying(!this.paused)
    this.feed.setShowing(true)
  }

  cover() {
    this.leave()
    this.deck.setPlaying(false)
    this.feed.setShowing(false)
  }

  leave() {
    this.feed.leave(this.deck.watchedSeconds, this.deck.positionSeconds)
  }
}

/** `covered`: something else has the screen, or the sound. */
export function useClipPlayback(
  feed: ClipFeed,
  frames: RefObject<(HTMLElement | null)[]>,
  covered: boolean,
  onGivenUp: (page: number) => void,
) {
  const [playback] = useState(() => new ClipPlayback(feed, onGivenUp))
  const { deck, reader, narrator } = playback
  const { clips, page } = useStore(feed.store)
  const { lines } = useStore(reader.store)

  useLayoutEffect(() => {
    deck.mount(frames.current.map((frame) => frame!))
    return () => {
      narrator.setLines([])
      reader.show(null, [])
      playback.leave()
      feed.setShowing(false)
      deck.close()
    }
  }, [playback, deck, reader, narrator, feed, frames])

  useEffect(() => {
    if (covered) playback.cover()
    else playback.uncover()
  }, [playback, covered])

  useEffect(() => {
    deck.deal(clips.map(({ id }) => ({ id, url: clipFileURL(id) })))
    deck.turnTo(page)
    reader.show(clips[page] ?? null, clips.slice(page + 1))
  }, [deck, reader, clips, page])

  useEffect(() => {
    narrator.setLines(lines)
    if (lines.length === 0) return
    const timer = window.setInterval(() => narrator.tick(), TICK_MS)
    return () => window.clearInterval(timer)
  }, [narrator, lines])

  return playback
}
