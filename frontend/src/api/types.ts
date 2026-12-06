// Shapes returned by the Go API (see backend/internal/httpapi).

export interface User {
  id: string
  name: string
  email: string
}

export interface Option {
  id: string
  text: string
}

export type PollStatus = 'open' | 'closed'
export type Visibility = 'always' | 'after_vote'

export interface Poll {
  id: string
  ownerName: string
  question: string
  options: Option[]
  resultsVisibility: Visibility
  status: PollStatus
  closesAt: string | null
  createdAt: string
}

/** A full snapshot of a poll's live state. counts is null while hidden. */
export interface Results {
  pollId: string
  status: PollStatus | 'deleted'
  seq: number
  viewers: number
  total: number
  counts: Record<string, number> | null
}

export interface Viewer {
  isOwner: boolean
  votedOptionId: string
  canSeeResults: boolean
}

export interface PollPayload {
  poll: Poll
  results: Results
  viewer: Viewer
}

export interface PollSummary {
  poll: Poll
  status: PollStatus
  total: number
  viewers: number
}

export interface NewPoll {
  question: string
  options: string[]
  resultsVisibility: Visibility
  durationMinutes: number
}
