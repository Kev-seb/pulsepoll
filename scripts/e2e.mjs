#!/usr/bin/env node
// End-to-end test against a running server (local or deployed).
//   node scripts/e2e.mjs                       -> http://localhost:8080
//   BASE=https://your-app.onrender.com node scripts/e2e.mjs
//
// Exercises the full flow over real HTTP + SSE: signup, create, concurrent
// anonymous voters, duplicate-vote races, live stream updates, viewer
// presence, hidden results, closing, and the auth/validation guards.

const BASE = process.env.BASE ?? 'http://localhost:8080'
const VOTERS = Number(process.env.VOTERS ?? 60)

let failures = 0
const ok = (cond, msg) => {
  console.log(`${cond ? '  ✓' : '  ✗'} ${msg}`)
  if (!cond) failures++
}

let ipCounter = 0
class Client {
  cookies = new Map()
  // Each simulated person gets its own documentation-range IP. The server only
  // honours X-Forwarded-For from trusted proxies (locally: the Docker network);
  // against a deployed app it is ignored and the real IP is rate-limited.
  ip = `198.51.${Math.floor(ipCounter / 250)}.${(ipCounter++ % 250) + 1}`
  async req(method, path, body, headers = {}) {
    const res = await fetch(BASE + path, {
      method,
      headers: {
        ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}),
        Cookie: [...this.cookies].map(([k, v]) => `${k}=${v}`).join('; '),
        'X-Forwarded-For': this.ip,
        ...headers,
      },
      body: body === undefined ? undefined : typeof body === 'string' ? body : JSON.stringify(body),
    })
    for (const c of res.headers.getSetCookie()) {
      const [kv] = c.split(';')
      const i = kv.indexOf('=')
      this.cookies.set(kv.slice(0, i), kv.slice(i + 1))
    }
    const text = await res.text()
    let data = null
    try { data = JSON.parse(text) } catch {}
    return { status: res.status, data }
  }

  // Opens an SSE stream and records every snapshot it receives.
  stream(pollId) {
    const snaps = []
    const ctrl = new AbortController()
    const ready = (async () => {
      const res = await fetch(`${BASE}/api/polls/${pollId}/stream`, {
        headers: { Cookie: [...this.cookies].map(([k, v]) => `${k}=${v}`).join('; '), 'X-Forwarded-For': this.ip },
        signal: ctrl.signal,
      })
      if (res.status !== 200) throw new Error(`stream status ${res.status}`)
      return res
    })()
    const done = ready.then(async (res) => {
      const decoder = new TextDecoder()
      let buf = ''
      try {
        for await (const chunk of res.body) {
          buf += decoder.decode(chunk, { stream: true })
          let idx
          while ((idx = buf.indexOf('\n\n')) >= 0) {
            const block = buf.slice(0, idx)
            buf = buf.slice(idx + 2)
            const data = block.split('\n').find((l) => l.startsWith('data: '))
            if (data) snaps.push(JSON.parse(data.slice(6)))
          }
        }
      } catch (e) {
        if (e.name !== 'AbortError') throw e
      }
    })
    return { snaps, ready, done, close: () => ctrl.abort(), latest: () => snaps.at(-1) }
  }
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
async function waitFor(fn, ms = 5000) {
  const end = Date.now() + ms
  while (Date.now() < end) {
    if (fn()) return true
    await sleep(50)
  }
  return false
}

async function main() {
  console.log(`E2E against ${BASE}\n`)

  console.log('Health')
  const anon = new Client()
  const h = await anon.req('GET', '/api/health')
  ok(h.status === 200 && h.data.mongo === 'ok' && h.data.redis === 'ok', `mongo+redis healthy ${JSON.stringify(h.data)}`)

  console.log('Auth guards & validation')
  ok((await anon.req('POST', '/api/polls', { question: 'x?', options: ['a', 'b'] })).status === 401, 'creating a poll without login → 401')
  ok((await anon.req('GET', '/api/me/polls')).status === 401, 'listing polls without login → 401')
  ok((await anon.req('POST', '/api/auth/login', 'email=a', { 'Content-Type': 'text/plain' })).status === 415, 'non-JSON body → 415')
  const badSignup = await anon.req('POST', '/api/auth/signup', { name: '', email: 'nope', password: 'short' })
  ok(badSignup.status === 422 && badSignup.data.fields.email && badSignup.data.fields.password && badSignup.data.fields.name, 'bad signup → 422 with field errors')
  ok((await anon.req('POST', '/api/auth/signup', { name: 'x', email: 'a@b.co', password: 'abc12345', admin: true })).status === 400, 'unknown JSON fields rejected')
  ok((await anon.req('GET', '/api/polls/..%2F..%2Fetc')).status === 404, 'malformed poll id → 404')

  const owner = new Client()
  const email = `owner_${Date.now()}@example.com`
  const su = await owner.req('POST', '/api/auth/signup', { name: 'Test Owner', email, password: 'hunter2222' })
  ok(su.status === 201, 'signup → 201')
  ok((await owner.req('POST', '/api/auth/signup', { name: 'Again', email, password: 'hunter2222' })).status === 422, 'duplicate email rejected')
  ok((await new Client().req('POST', '/api/auth/login', { email, password: 'wrong-pass1' })).status === 401, 'wrong password → 401')
  ok((await owner.req('GET', '/api/auth/me')).data?.user?.email === email, '/me returns the logged-in user')

  const badPoll = await owner.req('POST', '/api/polls', { question: 'Hi', options: ['Same', 'same'], resultsVisibility: 'x', durationMinutes: -1 })
  ok(badPoll.status === 422 && Object.keys(badPoll.data.fields).length === 4, `invalid poll → 422 ${JSON.stringify(badPoll.data?.fields)}`)

  console.log('Create → share → vote → live results')
  const created = await owner.req('POST', '/api/polls', {
    question: '  Which   backend language?  ', options: ['Go', 'Rust', 'TypeScript', 'Python'], resultsVisibility: 'always',
  })
  ok(created.status === 201, 'create poll → 201')
  const poll = created.data.poll
  ok(poll.question === 'Which backend language?', 'question normalised server-side')

  // Two independent viewers watching the stream.
  const watcherA = new Client()
  const watcherB = new Client()
  await watcherA.req('GET', `/api/polls/${poll.id}`)
  await watcherB.req('GET', `/api/polls/${poll.id}`)
  const sA = watcherA.stream(poll.id)
  const sB = watcherB.stream(poll.id)
  await Promise.all([sA.ready, sB.ready])
  ok(await waitFor(() => sA.latest()?.viewers >= 2 && sB.latest()?.viewers >= 2), `presence: both streams see ≥2 viewers (A=${sA.latest()?.viewers})`)

  // Many anonymous voters at once, each its own browser/cookie.
  const expected = Object.fromEntries(poll.options.map((o) => [o.id, 0]))
  const voters = await Promise.all(
    Array.from({ length: VOTERS }, async () => {
      const c = new Client()
      await c.req('GET', `/api/polls/${poll.id}`) // receives voter cookie
      return c
    }),
  )
  const t0 = Date.now()
  const results = await Promise.all(
    voters.map((c, i) => {
      const opt = poll.options[i % poll.options.length].id
      expected[opt]++
      return c.req('POST', `/api/polls/${poll.id}/vote`, { optionId: opt })
    }),
  )
  const okVotes = results.filter((r) => r.status === 200).length
  const limited = results.filter((r) => r.status === 429).length
  ok(okVotes + limited === VOTERS, `${okVotes}/${VOTERS} concurrent votes accepted in ${Date.now() - t0}ms (${limited} rate-limited)`)
  if (limited) for (const [i, r] of results.entries()) if (r.status === 429) expected[poll.options[i % poll.options.length].id]--

  const total = okVotes
  ok(await waitFor(() => sA.latest()?.total === total && sB.latest()?.total === total), `both live streams reached total=${total} without refresh (A=${sA.latest()?.total}, B=${sB.latest()?.total})`)
  ok(JSON.stringify(sA.latest().counts) === JSON.stringify(Object.fromEntries(Object.keys(sA.latest().counts).map((k) => [k, expected[k]]))), 'per-option counts exact')
  const seqs = sA.snaps.map((s) => s.seq)
  ok(seqs.every((s, i) => i === 0 || s >= seqs[i - 1]), `stream seq never goes backwards (${sA.snaps.length} snapshots for ${total} votes — bursts coalesced)`)

  console.log('Double-vote protection')
  const racer = new Client()
  await racer.req('GET', `/api/polls/${poll.id}`)
  const race = await Promise.all(Array.from({ length: 15 }, () => racer.req('POST', `/api/polls/${poll.id}/vote`, { optionId: poll.options[0].id })))
  ok(race.filter((r) => r.status === 200).length === 1 && race.filter((r) => r.status === 409).length === 14, '15 simultaneous votes from one voter → exactly 1 accepted')
  const again = await voters[0].req('POST', `/api/polls/${poll.id}/vote`, { optionId: poll.options[1].id })
  ok(again.status === 409, 'voting again later → 409')
  const g = await voters[0].req('GET', `/api/polls/${poll.id}`)
  ok(g.data.viewer.votedOptionId === poll.options[0].id, 'server remembers which option this voter chose')
  ok((await racer.req('POST', `/api/polls/${poll.id}/vote`, { optionId: 'zzzzzz' })).status !== 200, 'unknown option rejected')

  console.log('Ownership')
  const stranger = new Client()
  await stranger.req('POST', '/api/auth/signup', { name: 'Stranger', email: `s_${Date.now()}@example.com`, password: 'hunter2222' })
  ok((await stranger.req('PATCH', `/api/polls/${poll.id}`, { status: 'closed' })).status === 404, "someone else can't close my poll")
  ok((await stranger.req('DELETE', `/api/polls/${poll.id}`)).status === 404, "someone else can't delete my poll")
  ok((await owner.req('GET', `/api/polls/${poll.id}`)).data.viewer.isOwner === true, 'owner is recognised')

  console.log('Close / reopen (live)')
  const closed = await owner.req('PATCH', `/api/polls/${poll.id}`, { status: 'closed' })
  ok(closed.status === 200 && closed.data.results.status === 'closed', 'owner closes poll')
  ok(await waitFor(() => sA.latest()?.status === 'closed'), 'viewers see "closed" live')
  const late = new Client()
  await late.req('GET', `/api/polls/${poll.id}`)
  ok((await late.req('POST', `/api/polls/${poll.id}/vote`, { optionId: poll.options[0].id })).status === 409, 'vote on closed poll → 409')
  await owner.req('PATCH', `/api/polls/${poll.id}`, { status: 'open' })
  ok(await waitFor(() => sA.latest()?.status === 'open'), 'reopen propagates live')

  sB.close()
  ok(await waitFor(() => sA.latest()?.viewers === 1), `viewer count drops when someone leaves (now ${sA.latest()?.viewers})`)

  console.log('Hidden results ("after vote")')
  const hidden = (await owner.req('POST', '/api/polls', { question: 'Secret ballot?', options: ['Yes', 'No'], resultsVisibility: 'after_vote' })).data.poll
  const peeker = new Client()
  const pre = await peeker.req('GET', `/api/polls/${hidden.id}`)
  ok(pre.data.results.counts === null && pre.data.viewer.canSeeResults === false, 'non-voter gets no counts')
  const peekStream = peeker.stream(hidden.id)
  await peekStream.ready
  const other = new Client()
  await other.req('GET', `/api/polls/${hidden.id}`)
  await other.req('POST', `/api/polls/${hidden.id}/vote`, { optionId: hidden.options[0].id })
  ok(await waitFor(() => peekStream.latest()?.total === 1), 'non-voter stream still sees the total move')
  ok(peekStream.snaps.every((s) => s.counts === null), 'non-voter stream never leaks per-option counts')
  peekStream.close()
  const voted = await peeker.req('POST', `/api/polls/${hidden.id}/vote`, { optionId: hidden.options[1].id })
  ok(voted.status === 200 && voted.data.results.counts !== null, 'after voting, counts are revealed')
  ok((await owner.req('GET', `/api/polls/${hidden.id}`)).data.results.counts !== null, 'owner always sees counts')

  console.log('Dashboard & delete')
  const mine = await owner.req('GET', '/api/me/polls')
  ok(mine.status === 200 && mine.data.polls.length === 2 && mine.data.polls.some((p) => p.total === total + 1), 'dashboard lists polls with live totals')
  ok((await owner.req('DELETE', `/api/polls/${poll.id}`)).status === 204, 'owner deletes poll')
  ok(await waitFor(() => sA.latest()?.status === 'deleted'), 'open streams are told the poll was deleted')
  ok((await anon.req('GET', `/api/polls/${poll.id}`)).status === 404, 'deleted poll → 404')
  sA.close()

  console.log('Logout')
  await owner.req('POST', '/api/auth/logout', {})
  ok((await owner.req('GET', '/api/me/polls')).status === 401, 'logged out → 401')

  console.log(failures ? `\n${failures} check(s) FAILED` : '\nAll checks passed')
  process.exit(failures ? 1 : 0)
}

main().catch((e) => {
  console.error(e)
  process.exit(1)
})
