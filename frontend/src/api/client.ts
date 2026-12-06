import type { NewPoll, Poll, PollPayload, PollStatus, PollSummary, Results, User, Viewer } from './types'

export class ApiError extends Error {
  status: number
  fields: Record<string, string>

  constructor(status: number, message: string, fields: Record<string, string> = {}) {
    super(message)
    this.status = status
    this.fields = fields
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch(`/api${path}`, {
      method,
      credentials: 'same-origin',
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, 'Network error. Check your connection and try again.')
  }

  if (res.status === 204) return undefined as T

  let data: { error?: string; fields?: Record<string, string> } | null = null
  try {
    data = await res.json()
  } catch {
    // non-JSON body (e.g. proxy error page)
  }
  if (!res.ok) {
    throw new ApiError(res.status, data?.error ?? `Request failed (${res.status})`, data?.fields ?? {})
  }
  return data as T
}

export const api = {
  me: () => request<{ user: User }>('GET', '/auth/me'),
  signup: (name: string, email: string, password: string) =>
    request<{ user: User }>('POST', '/auth/signup', { name, email, password }),
  login: (email: string, password: string) =>
    request<{ user: User }>('POST', '/auth/login', { email, password }),
  logout: () => request<void>('POST', '/auth/logout', {}),

  myPolls: () => request<{ polls: PollSummary[] }>('GET', '/me/polls'),
  createPoll: (p: NewPoll) => request<{ poll: Poll }>('POST', '/polls', p),
  getPoll: (id: string) => request<PollPayload>('GET', `/polls/${encodeURIComponent(id)}`),
  vote: (id: string, optionId: string) =>
    request<{ results: Results; viewer: Viewer }>('POST', `/polls/${encodeURIComponent(id)}/vote`, { optionId }),
  setStatus: (id: string, status: PollStatus) =>
    request<{ poll: Poll; results: Results }>('PATCH', `/polls/${encodeURIComponent(id)}`, { status }),
  deletePoll: (id: string) => request<void>('DELETE', `/polls/${encodeURIComponent(id)}`),
}

export const streamUrl = (id: string) => `/api/polls/${encodeURIComponent(id)}/stream`
