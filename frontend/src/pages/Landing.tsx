import { useEffect, useState } from 'react'
import { Link } from 'react-router'
import { useAuth } from '../auth/AuthContext'
import { OptionList } from '../components/OptionList'

const demoOptions = [
  { id: 'a', text: 'Tacos' },
  { id: 'b', text: 'Sushi' },
  { id: 'c', text: 'Pizza' },
]

/** A small self-playing demo so visitors see what "live" means immediately. */
function DemoPoll() {
  const [counts, setCounts] = useState<Record<string, number>>({ a: 12, b: 9, c: 7 })
  useEffect(() => {
    const id = window.setInterval(() => {
      const pick = ['a', 'b', 'c', 'a', 'b'][Math.floor(Math.random() * 5)]
      setCounts((c) => ({ ...c, [pick]: c[pick] + 1 }))
    }, 900)
    return () => window.clearInterval(id)
  }, [])
  const total = Object.values(counts).reduce((a, b) => a + b, 0)
  return (
    <div className="card demo" aria-hidden="true">
      <span className="live-badge live-live">
        <span className="dot" />
        Live
      </span>
      <h3>Team lunch on Friday?</h3>
      <OptionList options={demoOptions} counts={counts} total={total} selected="" votedOptionId=""
        canVote={false} onSelect={() => undefined} />
      <p className="muted small">{total} votes</p>
    </div>
  )
}

export function Landing() {
  const { user } = useAuth()
  useEffect(() => {
    document.title = 'PulsePoll — live polls'
  }, [])

  return (
    <div className="landing">
      <section className="hero">
        <div>
          <h1>
            Ask the room.
            <br />
            <span className="gradient">Watch it answer.</span>
          </h1>
          <p className="lead">
            Create a poll in seconds, share a link or QR code, and see every vote land on everyone's screen the
            moment it's cast — no refreshing.
          </p>
          <div className="hero-cta">
            <Link to={user ? '/new' : '/signup'} className="btn btn-primary btn-lg">
              Create a poll
            </Link>
            {!user && (
              <Link to="/login" className="btn btn-secondary btn-lg">
                Log in
              </Link>
            )}
          </div>
        </div>
        <DemoPoll />
      </section>

      <section className="features">
        <div className="card feature">
          <h3>⚡ Truly live</h3>
          <p className="muted">Results stream to every viewer the instant a vote lands, with a live count of who's watching.</p>
        </div>
        <div className="card feature">
          <h3>🔗 Share anywhere</h3>
          <p className="muted">One link, a QR code and a presenter view for the big screen. Voters don't need an account.</p>
        </div>
        <div className="card feature">
          <h3>🛡️ Fair voting</h3>
          <p className="muted">One vote per person, optional hidden results to avoid bandwagons, and auto-closing deadlines.</p>
        </div>
      </section>
    </div>
  )
}

export function NotFound() {
  return (
    <div className="card empty">
      <h2>Page not found</h2>
      <Link to="/" className="btn btn-secondary">
        Go home
      </Link>
    </div>
  )
}
