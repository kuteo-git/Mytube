import { useTranslation } from 'react-i18next'
import type { ClipChoiceKind } from '../application/queries'

/** A genre or a country by the server's key, the key itself for one this app does not know. */
export function useChoiceName(kind: ClipChoiceKind): (key: string) => string {
  const { t, i18n } = useTranslation()
  return (key) => {
    const name = `clips.${kind}.${key}`
    return i18n.exists(name) ? t(name as 'clips.genres.music') : key
  }
}
