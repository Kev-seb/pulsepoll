import { useEffect, useState } from 'react'
import { Link } from 'react-router'
import { api, ApiError } from '../api/client'
import type { PollSummary } from '../api/types'
import { Spinner } from '../components/Spinner'
import { useAuth } from '../auth/AuthContext'
import { plural, timeAgo } from '../lib/format'

export function Dashboard() {
  const { user } = useAuth()
  const [polls, setPolls] = useState<PollSummary[] | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    document.title = 'My polls · PulsePoll'
    api
      .myPolls()
      .then((r) => setPolls(r.polls))
      .catch((e: ApiError) => setError(e.message))
  }, [])

  if (error) return <p className="form-error">{error}</p>
  if (!polls) return <Spinner label="Loading your polls…" />

  const totalVotes = polls.reduce((s, p) => s + p.total, 0)
  const openCount = polls.filter((p) => p.status === 'open').length

  return (
    <div>
      <div className="page-head">
        <div>
          <h1>Hi, {user?.name.split(' ')[0]}</h1>
          <p className="muted">
            {plural(polls.length, 'poll')} · {openCount} open · {plural(totalVotes, 'vote')} collected
          </p>
        </div>
        <Link to="/new" className="btn btn-primary">
          + New poll
        </Link>
      </div>

      {polls.length === 0 ? (
        <div className="card empty">
          <h2>No polls yet</h2>
          <p className="muted">Create your first poll and share the link — votes show up live.</p>
          <Link to="/new" className="btn btn-primary">
            Create a poll
          </Link>
        </div>
      ) : (
        <ul className="poll-grid">
          {polls.map(({ poll, status, total, viewers }) => (
            <li key={poll.id}>
              <Link to={`/p/${poll.id}`} className="card poll-tile">
                <div className="poll-tile-top">
                  <span className={`pill ${status === 'open' ? 'pill-open' : 'pill-closed'}`}>
                    {status === 'open' ? 'Open' : 'Closed'}
                  </span>
                  {viewers > 0 && <span className="muted small">● {viewers} watching</span>}
                </div>
                <h3>{poll.question}</h3>
                <div className="poll-tile-bottom muted small">
                  <span>{plural(total, 'vote')}</span>
                  <span>{plural(poll.options.length, 'option')}</span>
                  <span>{timeAgo(poll.createdAt)}</span>
                </div>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
