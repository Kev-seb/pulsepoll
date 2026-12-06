import { useEffect, useState, type FormEvent } from 'react'
import { Link, Navigate, useNavigate, useSearchParams } from 'react-router'
import { ApiError } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { Field } from '../components/Field'
import { safeNext } from '../lib/format'

function useAuthForm() {
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [formError, setFormError] = useState('')
  const [busy, setBusy] = useState(false)
  const navigate = useNavigate()
  const [params] = useSearchParams()
  const next = safeNext(params.get('next'))

  const run = async (fn: () => Promise<void>) => {
    setBusy(true)
    setErrors({})
    setFormError('')
    try {
      await fn()
      navigate(next, { replace: true })
    } catch (e) {
      const err = e as ApiError
      setErrors(err.fields ?? {})
      setFormError(Object.keys(err.fields ?? {}).length ? '' : err.message)
      setBusy(false)
    }
  }
  return { errors, formError, busy, run, next }
}

export function LoginPage() {
  const { user, login } = useAuth()
  const { errors, formError, busy, run, next } = useAuthForm()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')

  useEffect(() => {
    document.title = 'Log in · PulsePoll'
  }, [])
  if (user && !busy) return <Navigate to={next} replace />

  const submit = (e: FormEvent) => {
    e.preventDefault()
    void run(() => login(email, password))
  }

  return (
    <div className="auth">
      <form className="card form" onSubmit={submit} noValidate>
        <h1>Welcome back</h1>
        <p className="muted">Log in to create and manage your polls.</p>
        <Field label="Email" name="email" type="email" autoComplete="email" autoFocus
          value={email} onChange={(e) => setEmail(e.target.value)} error={errors.email} />
        <Field label="Password" name="password" type="password" autoComplete="current-password"
          value={password} onChange={(e) => setPassword(e.target.value)} error={errors.password} />
        {formError && <p className="form-error" role="alert">{formError}</p>}
        <button className="btn btn-primary btn-lg" disabled={busy}>
          {busy ? 'Logging in…' : 'Log in'}
        </button>
        <p className="muted small center">
          New here? <Link to={`/signup?next=${encodeURIComponent(next)}`}>Create an account</Link>
        </p>
      </form>
    </div>
  )
}

export function SignupPage() {
  const { user, signup } = useAuth()
  const { errors, formError, busy, run, next } = useAuthForm()
  const [name, setName] = useState('')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')

  useEffect(() => {
    document.title = 'Sign up · PulsePoll'
  }, [])
  if (user && !busy) return <Navigate to={next} replace />

  const submit = (e: FormEvent) => {
    e.preventDefault()
    void run(() => signup(name, email, password))
  }

  return (
    <div className="auth">
      <form className="card form" onSubmit={submit} noValidate>
        <h1>Create your account</h1>
        <p className="muted">Free, and takes ten seconds. Voters never need an account.</p>
        <Field label="Name" name="name" autoComplete="name" autoFocus maxLength={50}
          value={name} onChange={(e) => setName(e.target.value)} error={errors.name} />
        <Field label="Email" name="email" type="email" autoComplete="email"
          value={email} onChange={(e) => setEmail(e.target.value)} error={errors.email} />
        <Field label="Password" name="password" type="password" autoComplete="new-password"
          value={password} onChange={(e) => setPassword(e.target.value)} error={errors.password}
          hint="At least 8 characters, with a letter and a number." />
        {formError && <p className="form-error" role="alert">{formError}</p>}
        <button className="btn btn-primary btn-lg" disabled={busy}>
          {busy ? 'Creating account…' : 'Sign up'}
        </button>
        <p className="muted small center">
          Already have an account? <Link to={`/login?next=${encodeURIComponent(next)}`}>Log in</Link>
        </p>
      </form>
    </div>
  )
}
