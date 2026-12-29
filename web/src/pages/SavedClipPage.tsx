import { useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { ClipFeed } from '@/features/clips/application/clip-feed'
import { ClipsScreen } from '@/features/clips/ui/ClipsScreen'
import { useProfileScope } from '@/features/identity/application/use-profile-scope'
import { navigateBack } from '@/shared/ui/PageLink'

/** The saved shelf, turned through from the clip that was pressed. */
export function SavedClipPage() {
  const me = useProfileScope()
  const { clipId = '' } = useParams()
  return <Shelf key={`${me} ${clipId}`} profile={me} from={clipId} />
}

function Shelf({ profile, from }: { profile: string; from: string }) {
  const navigate = useNavigate()
  const [feed] = useState(() => {
    return new ClipFeed(profile, { kind: 'saved', from })
  })
  return <ClipsScreen feed={feed} onClose={() => navigateBack(navigate, '/tiktok/saved')} />
}
