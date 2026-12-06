# PulsePoll — live polls

Create a poll, share the link (or QR code), and watch votes land on everyone's screen the instant they're cast. No refresh needed.

**Live demo:** https://pulsepoll-6t5y.onrender.com

> Hosted on Render's free tier: if nobody has used it for 15 minutes, the first load takes ~30–60s while it wakes up.

[![Deploy to Render](https://render.com/images/deploy-to-render-button.svg)](https://render.com/deploy?repo=https://github.com/Kev-seb/pulsepoll)

```
Create poll  →  Share link / QR  →  Audience votes  →  Results update live for everyone
```

| Layer    | Tech                         | What it actually does here |
|----------|------------------------------|----------------------------|
| Frontend | React 19 + Vite + TypeScript | SPA: auth, dashboard, poll creation, voting, live results, presenter view |
| Backend  | Go + Gin                     | REST API, validation, auth, SSE streaming, coordination between Mongo and Redis |
| Database | MongoDB                      | Durable source of truth: users, polls, **every individual vote** |
| Realtime | Redis                        | Atomic vote counting (Lua), pub/sub fan-out across instances, live viewer presence, rate limiting |

## Features

**Core flow**
- Sign up / log in (bcrypt + HttpOnly JWT cookie). Only logged-in users can create or manage polls.
- Create a poll with 2–10 options. Voters don't need an account.
- Results stream live over Server-Sent Events. Bars animate as votes arrive.

**Extras (each solves a real problem for a live poll)**
- **"N people watching"**: live presence count, kept in Redis, so the presenter knows the audience is connected.
- **Presenter view** (`/p/:id/present`): full-screen results with a big QR code, for projecting in a room.
- **QR code + copy link** on the share card.
- **Hidden results until you vote** (optional): stops early votes from swaying later ones (the bandwagon effect).
- **Auto-close deadline** (5 min to 1 week) with a live countdown, plus manual close / reopen.
- **One vote per person**: per browser for anonymous voters, per account for logged-in voters. Enforced atomically in Redis and again by a unique index in MongoDB.
- **Dashboard** with totals and current viewers for each of your polls.
- **Resilient connection**: auto-reconnect with backoff and a "Live / Reconnecting…" indicator. A reconnecting client is up to date as soon as its first message arrives.
- Dark mode, mobile layout, keyboard-accessible radio options, `prefers-reduced-motion` respected.

## Architecture

```
                 ┌──────────── Browser (React) ─────────────┐
                 │  fetch /api/...        EventSource /stream│
                 └──────┬─────────────────────────▲─────────┘
                        │ JSON                    │ SSE snapshots
              ┌─────────▼─────────────────────────┴─────────┐
              │            Go / Gin  (N instances)          │
              │  handlers → polls.Service → store / cache   │
              │                         realtime.Hub ───────┼──┐ local fan-out
              └───────┬──────────────────────┬──────────────┘  │ to SSE clients
                      │                      │ EVALSHA / PUBLISH / SUBSCRIBE
              ┌───────▼───────┐      ┌───────▼────────┐        │
              │   MongoDB     │      │     Redis      │────────┘
              │ users, polls, │      │ counts, voters,│  pub/sub "pulsepoll:events"
              │ votes (truth) │      │ viewers, seq,  │
              └───────────────┘      │ rate limits    │
                                     └────────────────┘
```

### What happens when someone votes

1. `POST /api/polls/:id/vote {optionId}`: rate-limited per IP (Redis), body and ids validated.
2. **One Redis Lua script runs atomically**. It checks that the poll is open and not past its deadline, that the option exists, and that this voter hasn't voted (`HSETNX` on the voters hash). Then it increments the count, bumps the poll's `seq` and returns a full snapshot. Two simultaneous requests from the same voter can't both pass, because Redis runs scripts one at a time.
3. The vote is inserted into MongoDB. A unique `(pollId, voterId)` index is the second line of defence. If the insert fails, a compensating Lua script rolls the Redis increment back, so Redis and Mongo never disagree.
4. The snapshot is `PUBLISH`ed on Redis. **Every** backend instance is subscribed, and each one pushes it to its own SSE clients watching that poll. A vote handled by instance A therefore reaches a viewer connected to instance B.

### Design decisions

- **SSE instead of WebSockets.** Updates only flow server → browser, and voting is a normal POST. SSE is plain HTTP: it works through every proxy and CDN, the browser reconnects automatically, and it needs no extra library on either side.
- **Every event is a full snapshot, not a delta.** A client that drops a message, or reconnects, is correct again at the next one. That also allows **coalescing**: during a vote storm each stream sends at most ~8 updates/second, always the latest, instead of one per vote. A test with 60 concurrent votes delivered fewer snapshots than votes, with exact final counts.
- **Monotonic `seq`.** Snapshots can arrive out of order when several instances publish at once. Every change increments `seq` inside the same Lua script, and the client ignores anything older than what it's showing, so numbers never go backwards.
- **Redis is fast; MongoDB is the truth.** Redis can be wiped and the app recovers: on a cache miss the poll is **rehydrated** from the vote records in MongoDB. A `SETNX` lock makes sure only one request does the rebuild, even after a restart. Redis runs with `noeviction` so tallies are never silently dropped.
- **Presence with heartbeats.** Each stream adds itself to a sorted set scored by its last heartbeat (every 15s). Entries older than 45s are pruned, so a crashed instance's viewers age out instead of being counted forever.
- **Redis Cluster ready.** All per-poll keys share a hash tag (`poll:{id}:…`) so the multi-key Lua scripts stay valid on a cluster.
- **One origin.** The Go binary serves the built React app as well as the API. There's no CORS to configure, and the cookies are `SameSite=Lax` and HttpOnly, which works in every browser including Safari's third-party cookie blocking. The source is still fully separate (`/frontend`, `/backend`); only the build output meets in the Docker image.

### Security

- **All input validated server-side** (`backend/internal/validate`): trimmed and whitespace-collapsed text, length limits, control characters rejected, case-insensitive duplicate options rejected, enums checked, poll and option ids matched against strict patterns *before* touching the database. Unknown JSON fields → 400, bodies capped at 32 KB.
- **Passwords**: bcrypt (cost 12). Login takes the same time and returns the same message whether or not the email exists, so it doesn't reveal which emails are registered.
- **Sessions**: HS256 JWT in an `HttpOnly`, `SameSite=Lax`, `Secure` (in production) cookie. Page scripts can't read it.
- **CSRF**: `SameSite=Lax`, and state-changing requests must be `application/json`, which cross-site forms can't send.
- **Authorization**: only the owner can close, reopen or delete a poll. Others get a 404, which doesn't even confirm the poll exists to someone probing the management endpoints.
- **Rate limiting** in Redis, shared across instances: auth 10/min, create 20/min, vote 30/min per IP.
- Security headers (CSP, `X-Frame-Options`, `nosniff`, Referrer-Policy). The image is distroless and runs as non-root.
- Client IPs come from `X-Forwarded-For` only when the request arrives through a trusted (private-network) proxy, so clients can't spoof their way around rate limits.

## Project structure

```
/frontend                React app (Vite + TS)
  src/api                typed API client
  src/auth               session context
  src/hooks              useLiveResults (SSE), usePollPayload, useNow
  src/components         OptionList (vote + results bars), ShareCard, LiveBadge…
  src/pages              Landing, Auth, Dashboard, CreatePoll, PollPage, PresentPage
/backend                 Go service
  cmd/server             entry point, graceful shutdown
  internal/config        env configuration
  internal/httpapi       Gin router, middleware, handlers, SSE stream
  internal/polls         business logic: coordinates Mongo + Redis + hub
  internal/store         MongoDB (users, polls, votes)
  internal/cache         Redis: Lua scripts, tallies, presence, rate limiter
  internal/realtime      Redis pub/sub → local SSE fan-out hub
  internal/validate      input validation (+ unit tests)
  internal/auth          bcrypt + JWT
/scripts/e2e.mjs         end-to-end test of the whole flow against any URL
Dockerfile               builds frontend + backend into one small image
docker-compose.yml       app + MongoDB + Redis locally
render.yaml              one-click Render deployment
```

## Running it

### Everything in Docker (easiest)

```bash
docker compose up --build
# open http://localhost:8080
```

### Development mode (hot reload)

Requires Go 1.26+, Node 20+, and MongoDB + Redis running (e.g. `docker compose up mongo redis`).

```bash
# terminal 1 — API on :8080
cd backend
go run ./cmd/server

# terminal 2 — React on :5173 (proxies /api to :8080)
cd frontend
npm install
npm run dev
```

### Tests

```bash
cd backend && go test ./...          # validation unit tests
node scripts/e2e.mjs                 # full end-to-end flow against localhost:8080
BASE=https://your-app.example node scripts/e2e.mjs   # …or against the deployed app
```

The end-to-end script signs up, creates polls, opens two live SSE viewers and fires 60 concurrent anonymous votes. It then checks:
- both streams reach exact counts without a refresh, and `seq` never goes backwards;
- 15 simultaneous votes from one voter produce exactly one accepted vote;
- viewer presence rises and falls as people join and leave;
- hidden results never leak per-option counts in the stream;
- close / reopen / delete propagate live;
- validation, ownership and auth guards hold.

## Deploying (Render + MongoDB Atlas, free tiers)

1. **MongoDB Atlas**: create a free M0 cluster. Add a database user, allow network access from `0.0.0.0/0` (Render's free tier has no fixed IPs), and copy the `mongodb+srv://…` connection string.
2. **Push this repo to GitHub.**
3. **Render** → *New* → *Blueprint* → pick the repo. `render.yaml` creates:
   - the **web service**, built from the `Dockerfile`, with health check `/api/health`;
   - a **Key Value** (Redis-compatible) instance, wired in through `REDIS_URL`;
   - a generated `JWT_SECRET`.
4. Paste the Atlas URI into `MONGO_URI` when prompted, then deploy.

Free Render services sleep after ~15 minutes idle, so the first request may take ~30–60s to wake. The free Key Value has no persistence. Neither loses data: on a cache miss, the app rebuilds each poll's state in Redis from MongoDB.

Environment variables are listed in [`backend/.env.example`](backend/.env.example).

## API

| Method | Path | Auth | Purpose |
|---|---|---|---|
| POST | `/api/auth/signup` | – | Create account, start session |
| POST | `/api/auth/login` | – | Start session |
| POST | `/api/auth/logout` | – | End session |
| GET | `/api/auth/me` | ✓ | Current user |
| GET | `/api/me/polls` | ✓ | My polls with live totals |
| POST | `/api/polls` | ✓ | Create poll |
| GET | `/api/polls/:id` | – | Poll + current results + what this viewer may see |
| GET | `/api/polls/:id/stream` | – | **SSE** live snapshots |
| POST | `/api/polls/:id/vote` | – | Vote once |
| PATCH | `/api/polls/:id` | owner | Close / reopen |
| DELETE | `/api/polls/:id` | owner | Delete poll and its votes |
| GET | `/api/health` | – | Mongo + Redis health |

## Known trade-offs

- An anonymous voter is identified by a browser cookie, so someone determined can vote again from a private window. Logged-in voters are tied to their account. Stronger options (login-to-vote, IP caps) trade away the zero-friction audience experience; IP caps in particular would block whole classrooms or offices behind one NAT.
- Each instance subscribes to one shared Redis channel and filters by poll locally. That's simple and robust at this scale. With very many instances and polls, per-poll channels would cut traffic.
- If Redis loses data, the presence count resets until clients heartbeat again (≤15s). Vote counts are rebuilt exactly from MongoDB.
