import { useRef, useState, type FormEvent, type KeyboardEvent } from 'react'
import { useNavigate } from 'react-router'
import { api, ApiError } from '../api/client'
import type { Visibility } from '../api/types'

const MAX_OPTIONS = 10
const durations = [
  { label: 'No time limit', value: 0 },
  { label: '5 minutes', value: 5 },
  { label: '15 minutes', value: 15 },
  { label: '1 hour', value: 60 },
  { label: '1 day', value: 1440 },
  { label: '1 week', value: 10080 },
]

export function CreatePoll() {
  const navigate = useNavigate()
  const [question, setQuestion] = useState('')
  const [options, setOptions] = useState(['', ''])
  const [visibility, setVisibility] = useState<Visibility>('always')
  const [duration, setDuration] = useState(0)
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [formError, setFormError] = useState('')
  const [busy, setBusy] = useState(false)
  const optionRefs = useRef<(HTMLInputElement | null)[]>([])

  const setOption = (i: number, v: string) => setOptions((o) => o.map((x, j) => (j === i ? v : x)))

  const addOption = (focus = true) => {
    if (options.length >= MAX_OPTIONS) return
    setOptions((o) => [...o, ''])
    if (focus) window.setTimeout(() => optionRefs.current[options.length]?.focus())
  }

  const removeOption = (i: number) => {
    setOptions((o) => o.filter((_, j) => j !== i))
    setErrors({})
  }

  // Enter in the last option adds a new one: quick to type a list.
  const onOptionKey = (i: number, e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter') {
      e.preventDefault()
      if (i === options.length - 1) addOption()
      else optionRefs.current[i + 1]?.focus()
    }
  }

  // Quick client-side checks for instant feedback. The server re-validates
  // everything and its answer is the one that counts.
  const localErrors = () => {
    const e: Record<string, string> = {}
    if (question.trim().length < 3) e.question = 'Question must be at least 3 characters'
    const seen = new Map<string, number>()
    options.forEach((o, i) => {
      const t = o.trim().toLowerCase()
      if (!t) e[`options.${i}`] = 'Option cannot be empty'
      else if (seen.has(t)) e[`options.${i}`] = `Duplicate of option ${seen.get(t)! + 1}`
      else seen.set(t, i)
    })
    return e
  }

  const submit = async (ev: FormEvent) => {
    ev.preventDefault()
    setFormError('')
    const local = localErrors()
    setErrors(local)
    if (Object.keys(local).length) return

    setBusy(true)
    try {
      const { poll } = await api.createPoll({
        question,
        options,
        resultsVisibility: visibility,
        durationMinutes: duration,
      })
      navigate(`/p/${poll.id}`)
    } catch (e) {
      const err = e as ApiError
      setErrors(err.fields ?? {})
      setFormError(err.message)
      setBusy(false)
    }
  }

  return (
    <div className="narrow">
      <h1>Create a poll</h1>
      <p className="muted">Ask a question, share the link, watch the answers come in.</p>

      <form className="card form" onSubmit={submit} noValidate>
        <label className="field">
          <span className="field-label">Question</span>
          <input
            autoFocus
            value={question}
            maxLength={200}
            placeholder="What should we have for the team lunch?"
            onChange={(e) => setQuestion(e.target.value)}
            aria-invalid={!!errors.question}
          />
          {errors.question ? (
            <span className="field-error">{errors.question}</span>
          ) : (
            <span className="field-hint">{question.length}/200</span>
          )}
        </label>

        <fieldset className="field">
          <legend className="field-label">Options</legend>
          {errors.options && <span className="field-error">{errors.options}</span>}
          <div className="option-inputs">
            {options.map((o, i) => (
              <div key={i} className="option-input">
                <span className="option-index">{i + 1}</span>
                <input
                  ref={(el) => {
                    optionRefs.current[i] = el
                  }}
                  value={o}
                  maxLength={100}
                  placeholder={`Option ${i + 1}`}
                  onChange={(e) => setOption(i, e.target.value)}
                  onKeyDown={(e) => onOptionKey(i, e)}
                  aria-label={`Option ${i + 1}`}
                  aria-invalid={!!errors[`options.${i}`]}
                />
                <button
                  type="button"
                  className="icon-btn"
                  onClick={() => removeOption(i)}
                  disabled={options.length <= 2}
                  aria-label={`Remove option ${i + 1}`}
                  title="Remove"
                >
                  ×
                </button>
                {errors[`options.${i}`] && <span className="field-error full">{errors[`options.${i}`]}</span>}
              </div>
            ))}
          </div>
          {options.length < MAX_OPTIONS && (
            <button type="button" className="btn btn-ghost btn-sm add-option" onClick={() => addOption()}>
              + Add option
            </button>
          )}
        </fieldset>

        <div className="settings">
          <fieldset className="field">
            <legend className="field-label">Results</legend>
            <div className="segmented">
              <button
                type="button"
                className={visibility === 'always' ? 'active' : ''}
                onClick={() => setVisibility('always')}
              >
                Always visible
              </button>
              <button
                type="button"
                className={visibility === 'after_vote' ? 'active' : ''}
                onClick={() => setVisibility('after_vote')}
              >
                After voting
              </button>
            </div>
            <span className="field-hint">
              {visibility === 'always'
                ? 'Everyone sees results live, even before voting.'
                : 'Hide results until someone votes, to avoid bandwagon effects.'}
            </span>
          </fieldset>

          <label className="field">
            <span className="field-label">Close automatically</span>
            <select value={duration} onChange={(e) => setDuration(Number(e.target.value))}>
              {durations.map((d) => (
                <option key={d.value} value={d.value}>
                  {d.label}
                </option>
              ))}
            </select>
            <span className="field-hint">You can always close or reopen it manually.</span>
          </label>
        </div>

        {formError && (
          <p className="form-error" role="alert">
            {formError}
          </p>
        )}
        <button className="btn btn-primary btn-lg" disabled={busy}>
          {busy ? 'Creating…' : 'Create poll'}
        </button>
      </form>
    </div>
  )
}
