import { useCallback, useEffect, useState } from 'react'
import { api, ApiError } from '../api/client'
import type { PollPayload } from '../api/types'

type State =
  | { kind: 'loading' }
  | { kind: 'error'; status: number; message: string }
  | { kind: 'ready'; data: PollPayload; version: number }

/** Loads a poll once; reload() fetches it again (e.g. after a conflict). */
export function usePollPayload(id: string) {
  const [state, setState] = useState<State>({ kind: 'loading' })

  const load = useCallback(async () => {
    try {
      const data = await api.getPoll(id)
      setState((prev) => ({ kind: 'ready', data, version: prev.kind === 'ready' ? prev.version + 1 : 0 }))
    } catch (e) {
      const err = e instanceof ApiError ? e : new ApiError(0, 'Could not load this poll')
      setState({ kind: 'error', status: err.status, message: err.message })
    }
  }, [id])

  useEffect(() => {
    setState({ kind: 'loading' })
    void load()
  }, [load])

  return { state, reload: load }
}
