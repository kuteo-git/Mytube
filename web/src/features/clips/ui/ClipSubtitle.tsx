import clsx from 'clsx'
import type { ClipDeck } from '../application/clip-deck'
import { useClipPosition } from '../application/use-clip-position'
import { cueAt, type Cue } from '../domain/cues'

/** The line being said. In the page, not a track of the element's: three of those take turns at one clip. */
export function ClipSubtitle({ cues, deck, lifted }: { cues: Cue[]; deck: ClipDeck; lifted: boolean }) {
  const text = cueAt(cues, useClipPosition(deck))
  if (!text) return null
  return (
    <p
      className={clsx(
        'pointer-events-none absolute inset-x-6 text-center text-[17px] leading-[23px] font-medium whitespace-pre-line transition-[bottom] duration-200',
        lifted ? 'bottom-[84px] max-[700px]:right-[76px] max-[700px]:bottom-[148px]' : 'bottom-7 max-[700px]:bottom-20',
      )}
    >
      <span className="rounded-[5px] bg-black/72 box-decoration-clone px-2 py-[3px]">{text}</span>
    </p>
  )
}
