import type { Connection } from '../hooks/useLiveResults'
import { plural } from '../lib/format'

const labels: Record<Connection, string> = {
  connecting: 'Connecting…',
  live: 'Live',
  reconnecting: 'Reconnecting…',
  ended: 'Offline',
}

export function LiveBadge({ connection, viewers }: { connection: Connection; viewers: number }) {
  return (
    <div className="live-row">
      <span className={`live-badge live-${connection}`}>
        <span className="dot" aria-hidden="true" />
        {labels[connection]}
      </span>
      {connection === 'live' && <span className="muted small">{plural(viewers, 'person', 'people')} watching</span>}
    </div>
  )
}
