import type { Option } from '../api/types'
import { percent } from '../lib/format'

interface Props {
  options: Option[]
  counts: Record<string, number> | null // null = results hidden
  total: number
  selected: string
  votedOptionId: string
  canVote: boolean
  onSelect: (id: string) => void
  large?: boolean
}

/**
 * One component for both voting and results: each option is a card whose
 * background bar fills to its live share of the vote.
 */
export function OptionList({ options, counts, total, selected, votedOptionId, canVote, onSelect, large }: Props) {
  const showBars = counts !== null
  const leader = showBars && total > 0 ? Math.max(...options.map((o) => counts[o.id] ?? 0)) : -1

  return (
    <ul className={`options ${large ? 'options-large' : ''}`} role={canVote ? 'radiogroup' : 'list'}>
      {options.map((o) => {
        const n = counts?.[o.id] ?? 0
        const pct = showBars ? percent(n, total) : 0
        const isLeader = showBars && n === leader && n > 0
        const isMine = votedOptionId === o.id
        const isSelected = selected === o.id
        const classes = ['option', isLeader && 'leader', isMine && 'mine', isSelected && 'selected', canVote && 'votable']
          .filter(Boolean)
          .join(' ')

        const body = (
          <>
            {showBars && <span className="bar" style={{ width: `${pct}%` }} aria-hidden="true" />}
            <span className="option-text">
              {canVote && <span className="radio" aria-hidden="true" />}
              {o.text}
              {isMine && <span className="tag">Your vote</span>}
            </span>
            {showBars && (
              <span className="option-stats">
                <strong>{pct}%</strong>
                <span className="muted">{n.toLocaleString()}</span>
              </span>
            )}
          </>
        )

        return (
          <li key={o.id}>
            {canVote ? (
              <button
                type="button"
                role="radio"
                aria-checked={isSelected}
                className={classes}
                onClick={() => onSelect(o.id)}
              >
                {body}
              </button>
            ) : (
              <div className={classes}>{body}</div>
            )}
          </li>
        )
      })}
    </ul>
  )
}
