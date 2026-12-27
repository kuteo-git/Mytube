import { useState } from 'react'

/**
 * What is typed over something the server keeps. A newer version of it, from
 * another device, is taken while nothing here was changed; what was typed is
 * never replaced by a refetch.
 */
export function useDraft<T>(kept: T): [T, (next: T | ((now: T) => T)) => void] {
  const [base, setBase] = useState(kept)
  const [draft, setDraft] = useState(kept)
  if (!same(kept, base)) {
    setBase(kept)
    if (same(draft, base)) setDraft(kept)
  }
  return [draft, setDraft]
}

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)
