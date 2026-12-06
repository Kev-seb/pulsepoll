import { useCallback, useEffect, useRef, useState } from 'react'
import { streamUrl } from '../api/client'
import type { Results } from '../api/types'

export type Connection = 'connecting' | 'live' | 'reconnecting' | 'ended'

/**
 * Keeps a poll's results live over Server-Sent Events.
 *
 * - Every event is a full snapshot carrying a `seq` number. Snapshots older
 *   than the one already shown are dropped, so out-of-order delivery can
 *   never make the numbers go backwards.
 * - The first snapshot on each (re)connection is always accepted: it's the
 *   server's current truth.
 * - EventSource retries on its own after network blips. If the browser gives
 *   up (e.g. the server was briefly down), we reconnect with backoff.
 * - Changing `streamKey` reopens the stream, e.g. after voting unlocks
 *   hidden results.
 */
export function useLiveResults(pollId: string, initial: Results, streamKey: string) {
  const [results, setResults] = useState<Results>(initial)
  const [connection, setConnection] = useState<Connection>('connecting')
  const seqRef = useRef(initial.seq)

  const accept = useCallback((r: Results, force = false) => {
    if (force || r.seq >= seqRef.current) {
      seqRef.current = r.seq
      setResults(r)
    }
  }, [])

  useEffect(() => {
    let es: EventSource | null = null
    let retryTimer: number | undefined
    let attempts = 0
    let disposed = false

    const connect = () => {
      if (disposed) return
      let fresh = true
      es = new EventSource(streamUrl(pollId))

      es.onopen = () => {
        attempts = 0
        setConnection('live')
      }

      es.addEventListener('snapshot', (e) => {
        let r: Results
        try {
          r = JSON.parse((e as MessageEvent<string>).data)
        } catch {
          return
        }
        accept(r, fresh)
        fresh = false
        setConnection('live')
        if (r.status === 'deleted') {
          es?.close()
          setConnection('ended')
        }
      })

      es.onerror = () => {
        if (disposed) return
        setConnection('reconnecting')
        if (es?.readyState === EventSource.CLOSED) {
          // The browser stopped retrying; take over with capped backoff.
          const delay = Math.min(30_000, 1000 * 2 ** attempts++)
          retryTimer = window.setTimeout(connect, delay)
        }
      }
    }

    setConnection('connecting')
    connect()
    return () => {
      disposed = true
      window.clearTimeout(retryTimer)
      es?.close()
    }
  }, [pollId, streamKey, accept])

  return { results, connection, accept }
}
