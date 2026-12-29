import { feedFor } from '@/features/clips/application/clip-feed'
import { ClipsScreen } from '@/features/clips/ui/ClipsScreen'
import { useProfileScope } from '@/features/identity/application/use-profile-scope'

/** TikTok's short clips, chosen for whoever is watching. */
export function ClipsPage() {
  const me = useProfileScope()
  return <ClipsScreen key={me} feed={feedFor(me)} />
}
