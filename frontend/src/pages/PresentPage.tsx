import { useEffect } from 'react'
import { Link, useParams } from 'react-router'
import { QRCodeSVG } from 'qrcode.react'
import type { PollPayload } from '../api/types'
import { LiveBadge } from '../components/LiveBadge'
import { OptionList } from '../components/OptionList'
import { Spinner } from '../components/Spinner'
import { usePollPayload } from '../hooks/usePollPayload'
import { useLiveResults } from '../hooks/useLiveResults'
import { useNow } from '../hooks/useNow'
import { plural } from '../lib/format'
import { StatusPill } from './PollPage'

/** Full-screen view for projecting on a screen while the room votes. */
export function PresentPage() {
  const { id = '' } = useParams()
  const { state } = usePollPayload(id)

  if (state.kind === 'loading') return <div className="present"><Spinner /></div>
  if (state.kind === 'error') {
    return (
      <div className="present present-center">
        <h1>{state.status === 404 ? 'Poll not found' : state.message}</h1>
        <Link to="/">Go home</Link>
      </div>
    )
  }
  return <Presenter data={state.data} />
}

function Presenter({ data }: { data: PollPayload }) {
  const { poll } = data
  const deadline = poll.closesAt ? Date.parse(poll.closesAt) : null
  const now = useNow(deadline !== null)
  const expired = deadline !== null && now >= deadline
  const { results, connection } = useLiveResults(poll.id, data.results, String(expired))
  const status = results.status === 'open' && expired ? 'closed' : results.status
  const url = `${window.location.origin}/p/${poll.id}`

  useEffect(() => {
    document.title = `Presenting: ${poll.question}`
  }, [poll.question])

  const fullscreen = () => {
    if (document.fullscreenElement) void document.exitFullscreen()
    else void document.documentElement.requestFullscreen?.()
  }

  return (
    <div className="present">
      <div className="present-main">
        <div className="poll-meta">
          <LiveBadge connection={connection} viewers={results.viewers} />
          {status !== 'deleted' && <StatusPill status={status} deadline={deadline} now={now} />}
        </div>
        <h1 className="present-question">{poll.question}</h1>
        {status === 'deleted' ? (
          <p className="notice">This poll was deleted.</p>
        ) : (
          <OptionList
            large
            options={poll.options}
            counts={results.counts}
            total={results.total}
            selected=""
            votedOptionId=""
            canVote={false}
            onSelect={() => undefined}
          />
        )}
        {results.counts === null && <p className="notice">Results are hidden until voting closes.</p>}
        <p className="present-total">{plural(results.total, 'vote')}</p>
      </div>
      <aside className="present-side">
        <p className="present-join">Scan to vote</p>
        <div className="qr qr-large">
          <QRCodeSVG value={url} size={260} marginSize={2} />
        </div>
        <p className="present-url">{url.replace(/^https?:\/\//, '')}</p>
        <div className="present-actions">
          <button className="btn btn-ghost btn-sm" onClick={fullscreen}>
            Fullscreen
          </button>
          <Link className="btn btn-ghost btn-sm" to={`/p/${poll.id}`}>
            Exit
          </Link>
        </div>
      </aside>
    </div>
  )
}
