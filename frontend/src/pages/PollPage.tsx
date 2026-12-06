import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { api, ApiError } from '../api/client'
import type { PollPayload } from '../api/types'
import { LiveBadge } from '../components/LiveBadge'
import { OptionList } from '../components/OptionList'
import { ShareCard } from '../components/ShareCard'
import { Spinner } from '../components/Spinner'
import { usePollPayload } from '../hooks/usePollPayload'
import { useLiveResults } from '../hooks/useLiveResults'
import { useNow } from '../hooks/useNow'
import { formatRemaining, plural } from '../lib/format'
import { useAuth } from '../auth/AuthContext'

export function PollPage() {
  const { id = '' } = useParams()
  const { state, reload } = usePollPayload(id)

  if (state.kind === 'loading') return <Spinner label="Loading poll…" />
  if (state.kind === 'error') {
    return (
      <div className="card empty">
        <h2>{state.status === 404 ? 'Poll not found' : 'Something went wrong'}</h2>
        <p className="muted">
          {state.status === 404 ? 'It may have been deleted, or the link is mistyped.' : state.message}
        </p>
        <Link to="/" className="btn btn-secondary">
          Go home
        </Link>
      </div>
    )
  }
  // Remount on reload so live state starts again from the fresh payload.
  return <PollView key={state.version} data={state.data} reload={reload} />
}

function PollView({ data, reload }: { data: PollPayload; reload: () => Promise<void> }) {
  const navigate = useNavigate()
  const { user } = useAuth()
  const [poll, setPoll] = useState(data.poll)
  const [viewer, setViewer] = useState(data.viewer)
  const [selected, setSelected] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const deadline = poll.closesAt ? Date.parse(poll.closesAt) : null
  const now = useNow(deadline !== null)
  const expired = deadline !== null && now >= deadline

  // Reconnect when visibility or the deadline changes, so the server sends a
  // snapshot with the counts this viewer is now allowed to see.
  const { results, connection, accept } = useLiveResults(poll.id, data.results, `${viewer.canSeeResults}|${expired}`)

  const status = results.status === 'open' && expired ? 'closed' : results.status
  const canVote = status === 'open' && !viewer.votedOptionId

  useEffect(() => {
    document.title = `${poll.question} · PulsePoll`
  }, [poll.question])

  if (status === 'deleted') {
    return (
      <div className="card empty">
        <h2>This poll was deleted</h2>
        <p className="muted">The creator removed it.</p>
        <Link to="/" className="btn btn-secondary">
          Go home
        </Link>
      </div>
    )
  }

  const submitVote = async () => {
    if (!selected) return
    setBusy(true)
    setError('')
    try {
      const res = await api.vote(poll.id, selected)
      accept(res.results)
      setViewer(res.viewer)
    } catch (e) {
      const err = e as ApiError
      if (err.status === 409) {
        setError(err.message)
        await reload()
      } else {
        setError(err.fields?.optionId ?? err.message)
      }
    } finally {
      setBusy(false)
    }
  }

  const toggleStatus = async () => {
    setBusy(true)
    setError('')
    try {
      const res = await api.setStatus(poll.id, status === 'open' ? 'closed' : 'open')
      setPoll(res.poll)
      accept(res.results)
    } catch (e) {
      setError((e as ApiError).message)
    } finally {
      setBusy(false)
    }
  }

  const remove = async () => {
    if (!window.confirm('Delete this poll and all its votes? This cannot be undone.')) return
    setBusy(true)
    try {
      await api.deletePoll(poll.id)
      navigate('/dashboard')
    } catch (e) {
      setError((e as ApiError).message)
      setBusy(false)
    }
  }

  return (
    <div className={viewer.isOwner ? 'poll-layout' : 'poll-layout single'}>
      <section className="card poll-card">
        <div className="poll-meta">
          <LiveBadge connection={connection} viewers={results.viewers} />
          <StatusPill status={status} deadline={deadline} now={now} />
        </div>

        <h1 className="poll-question">{poll.question}</h1>
        <p className="muted small">Asked by {poll.ownerName}</p>

        <OptionList
          options={poll.options}
          counts={results.counts}
          total={results.total}
          selected={selected}
          votedOptionId={viewer.votedOptionId}
          canVote={canVote}
          onSelect={setSelected}
        />

        {results.counts === null && (
          <p className="notice">🔒 Results are hidden until you vote, so earlier votes don't sway yours.</p>
        )}

        <div className="poll-footer">
          <span className="total">{plural(results.total, 'vote')}</span>
          {canVote && (
            <button className="btn btn-primary" disabled={!selected || busy} onClick={submitVote}>
              {busy ? 'Submitting…' : 'Submit vote'}
            </button>
          )}
          {!canVote && viewer.votedOptionId && <span className="muted small">✓ Thanks for voting — results update live.</span>}
          {!canVote && !viewer.votedOptionId && status === 'closed' && (
            <span className="muted small">Voting has ended.</span>
          )}
        </div>
        {error && (
          <p className="form-error" role="alert">
            {error}
          </p>
        )}
      </section>

      {viewer.isOwner ? (
        <aside className="side">
          <ShareCard pollId={poll.id} />
          <section className="card">
            <h3>Manage</h3>
            <div className="stack">
              <button className="btn btn-secondary btn-block" disabled={busy} onClick={toggleStatus}>
                {status === 'open' ? 'Close voting' : 'Reopen voting'}
              </button>
              <button className="btn btn-danger btn-block" disabled={busy} onClick={remove}>
                Delete poll
              </button>
            </div>
          </section>
        </aside>
      ) : (
        !user && (
          <p className="center muted small">
            Want to run your own? <Link to="/signup">Create a free poll →</Link>
          </p>
        )
      )}
    </div>
  )
}

export function StatusPill({ status, deadline, now }: { status: string; deadline: number | null; now: number }) {
  if (status !== 'open') return <span className="pill pill-closed">Closed</span>
  if (deadline) return <span className="pill pill-open">Closes in {formatRemaining(deadline - now)}</span>
  return <span className="pill pill-open">Open</span>
}
