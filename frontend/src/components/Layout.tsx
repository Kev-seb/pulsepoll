import { Link, NavLink, Outlet, useNavigate } from 'react-router'
import { useAuth } from '../auth/AuthContext'

export function Logo() {
  return (
    <Link to="/" className="logo" aria-label="PulsePoll home">
      <svg viewBox="0 0 32 32" width="28" height="28" aria-hidden="true">
        <rect width="32" height="32" rx="8" fill="var(--primary)" />
        <rect x="7" y="17" width="4" height="8" rx="2" fill="#fff" />
        <rect x="14" y="8" width="4" height="17" rx="2" fill="#fff" />
        <rect x="21" y="13" width="4" height="12" rx="2" fill="#fff" opacity=".7" />
      </svg>
      <span>PulsePoll</span>
    </Link>
  )
}

export function Layout() {
  const { user, logout } = useAuth()
  const navigate = useNavigate()

  return (
    <div className="app">
      <header className="topbar">
        <div className="container topbar-inner">
          <Logo />
          <nav className="nav">
            {user ? (
              <>
                <NavLink to="/dashboard">My polls</NavLink>
                <NavLink to="/new" className="btn btn-primary btn-sm">
                  New poll
                </NavLink>
                <span className="nav-user" title={user.email}>
                  {user.name}
                </span>
                <button
                  className="btn btn-ghost btn-sm"
                  onClick={async () => {
                    await logout()
                    navigate('/')
                  }}
                >
                  Log out
                </button>
              </>
            ) : (
              <>
                <NavLink to="/login">Log in</NavLink>
                <NavLink to="/signup" className="btn btn-primary btn-sm">
                  Sign up
                </NavLink>
              </>
            )}
          </nav>
        </div>
      </header>
      <main className="container main">
        <Outlet />
      </main>
      <footer className="footer container">
        Built with React, Go (Gin), MongoDB &amp; Redis.
      </footer>
    </div>
  )
}
