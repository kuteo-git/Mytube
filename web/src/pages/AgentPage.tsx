import { useEffect } from 'react'
import { Navigate, useSearchParams } from 'react-router-dom'

import { openAgent } from '@/features/agent/application/agent-overlay'

/**
 * `/ask`, the old way in: the conversation is an overlay now, over whatever
 * is on screen, so this opens it over Home, asking `?q=` when there is one.
 */
export function AgentPage() {
  const [params] = useSearchParams()
  const question = params.get('q') ?? ''
  useEffect(() => openAgent(question), [question])
  return <Navigate to="/" replace />
}
