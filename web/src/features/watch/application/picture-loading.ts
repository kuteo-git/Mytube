import { useEffect, useState } from 'react'

type MediaState = Pick<HTMLMediaElement, 'paused' | 'ended' | 'readyState' | 'error' | 'networkState'>

/**
 * Whether the viewer is waiting on the picture: asked to play, and the element
 * cannot go on yet. A paused element is never loading. iOS loads no data for a
 * paused video, and a spinner there would stand where the play button should
 * be, for ever.
 */
export function isPictureLoading(el: MediaState): boolean {
  if (el.error || el.ended || el.paused) return false
  if (el.networkState === HTMLMediaElement.NETWORK_EMPTY) return false
  return el.readyState < HTMLMediaElement.HAVE_FUTURE_DATA
}

const EVENTS = [
  'loadstart',
  'loadedmetadata',
  'loadeddata',
  'canplay',
  'canplaythrough',
  'waiting',
  'stalled',
  'playing',
  'play',
  'pause',
  'seeking',
  'seeked',
  'ended',
  'error',
  'emptied',
] as const

/** A wait shorter than this is a seek inside the buffer, and a spinner for it is a flicker. */
export const LOADING_SHOW_DELAY_MS = 250

/**
 * {@link isPictureLoading}, followed through the element's events. Shown only
 * once it has lasted {@link LOADING_SHOW_DELAY_MS}, hidden at once.
 */
export function usePictureLoading(element: () => HTMLMediaElement | null, source: unknown): boolean {
  const [loading, setLoading] = useState(false)
  useEffect(() => {
    const el = element()
    if (!el) return
    let timer: ReturnType<typeof setTimeout> | undefined
    const read = () => {
      if (!isPictureLoading(el)) {
        clearTimeout(timer)
        timer = undefined
        setLoading(false)
      } else if (timer === undefined) {
        timer = setTimeout(() => {
          timer = undefined
          setLoading(isPictureLoading(el))
        }, LOADING_SHOW_DELAY_MS)
      }
    }
    read()
    for (const name of EVENTS) el.addEventListener(name, read)
    return () => {
      clearTimeout(timer)
      for (const name of EVENTS) el.removeEventListener(name, read)
    }
  }, [element, source])
  return loading
}
