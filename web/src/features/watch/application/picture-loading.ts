import { useEffect, useState } from "react";

type MediaState = Pick<
  HTMLMediaElement,
  "paused" | "ended" | "readyState" | "error" | "networkState"
>;

/**
 * Whether the viewer is waiting on the picture: asked to play, and the element
 * cannot go on yet.
 *
 * A video that starts on its own is played only once its metadata has loaded,
 * so until then it is paused and still loading (`starting`). Otherwise a paused
 * element is not loading: iOS fetches nothing for a paused video, and a spinner
 * there would stand where the play button should be, for ever. For the same
 * reason the opening wait lasts only while the element is fetching.
 */
export function isPictureLoading(el: MediaState, starting: boolean): boolean {
  if (el.error || el.ended) return false;
  if (el.paused) {
    return (
      starting &&
      el.networkState === HTMLMediaElement.NETWORK_LOADING &&
      el.readyState < HTMLMediaElement.HAVE_METADATA
    );
  }
  if (el.networkState === HTMLMediaElement.NETWORK_EMPTY) return false;
  return el.readyState < HTMLMediaElement.HAVE_FUTURE_DATA;
}

const EVENTS = [
  "loadstart",
  "progress",
  "suspend",
  "loadedmetadata",
  "loadeddata",
  "canplay",
  "canplaythrough",
  "waiting",
  "stalled",
  "playing",
  "play",
  "pause",
  "seeking",
  "seeked",
  "ended",
  "error",
  "emptied",
] as const;

/** A wait shorter than this is a seek inside the buffer, and a spinner for it is a flicker. */
export const LOADING_SHOW_DELAY_MS = 250;

/**
 * {@link isPictureLoading}, followed through the element's events. Shown only
 * once it has lasted {@link LOADING_SHOW_DELAY_MS}, hidden at once.
 */
export function usePictureLoading(
  element: () => HTMLMediaElement | null,
  source: unknown,
  starting: boolean,
): boolean {
  const [loading, setLoading] = useState(false);
  useEffect(() => {
    const el = element();
    if (!el) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const read = () => {
      if (!isPictureLoading(el, starting)) {
        clearTimeout(timer);
        timer = undefined;
        setLoading(false);
      } else if (timer === undefined) {
        timer = setTimeout(() => {
          timer = undefined;
          setLoading(isPictureLoading(el, starting));
        }, LOADING_SHOW_DELAY_MS);
      }
    };
    read();
    for (const name of EVENTS) el.addEventListener(name, read);
    return () => {
      clearTimeout(timer);
      for (const name of EVENTS) el.removeEventListener(name, read);
    };
  }, [element, source, starting]);
  return loading;
}
