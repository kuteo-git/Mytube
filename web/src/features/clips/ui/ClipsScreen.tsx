import type { ClipFeed } from '../application/clip-feed'
import { ClipStage } from './ClipStage'

/** The stage where the page goes: beside the rail on a wide window, the whole of a phone. */
export function ClipsScreen({ feed, onClose }: { feed: ClipFeed; onClose?: () => void }) {
  return (
    <div className="h-full max-[700px]:fixed max-[700px]:inset-0">
      <ClipStage feed={feed} onClose={onClose} />
    </div>
  )
}
