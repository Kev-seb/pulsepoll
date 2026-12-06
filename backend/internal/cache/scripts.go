package cache

import "github.com/redis/go-redis/v9"

// All per-poll keys share a {hash tag} so they land in the same slot, which
// keeps these multi-key Lua scripts valid on Redis Cluster too.
//
//   poll:{id}:meta     HASH  status, closesAt (unix ms, 0 = none)
//   poll:{id}:counts   HASH  optionId -> votes
//   poll:{id}:voters   HASH  voterId  -> optionId   (dedupe + "what did I pick")
//   poll:{id}:viewers  ZSET  connId   -> last heartbeat (unix ms)
//   poll:{id}:seq      INT   bumped on every change; lets clients drop stale snapshots

// snapshotLua is shared by the scripts below. It reads the whole live state
// of a poll in one atomic step so a broadcast never mixes old and new data.
const snapshotLua = `
local function effective_status(meta, now)
  local status = redis.call('HGET', meta, 'status') or 'open'
  local closesAt = tonumber(redis.call('HGET', meta, 'closesAt') or '0') or 0
  if status == 'open' and closesAt > 0 and now >= closesAt then
    return 'closed'
  end
  return status
end

local function snapshot(meta, counts, viewers, seq, now, ttl)
  local status = effective_status(meta, now)
  local v = redis.call('ZCOUNT', viewers, now - ttl, '+inf')
  local s = tonumber(redis.call('GET', seq) or '0') or 0
  return {status, s, v, redis.call('HGETALL', counts)}
end
`

// KEYS: meta counts voters viewers seq
// ARGV: voterId optionId nowMs viewerTTLms
var voteScript = redis.NewScript(snapshotLua + `
local meta, counts, voters, viewers, seq = KEYS[1], KEYS[2], KEYS[3], KEYS[4], KEYS[5]
local voter, option = ARGV[1], ARGV[2]
local now, ttl = tonumber(ARGV[3]), tonumber(ARGV[4])

if redis.call('EXISTS', meta) == 0 then return {'NOCACHE'} end
if effective_status(meta, now) ~= 'open' then return {'CLOSED'} end
if redis.call('HEXISTS', counts, option) == 0 then return {'BADOPTION'} end
if redis.call('HSETNX', voters, voter, option) == 0 then return {'DUPLICATE'} end

redis.call('HINCRBY', counts, option, 1)
redis.call('INCR', seq)
local snap = snapshot(meta, counts, viewers, seq, now, ttl)
return {'OK', snap[1], snap[2], snap[3], snap[4]}
`)

// Compensates a vote whose durable write to MongoDB failed.
// KEYS: counts voters seq   ARGV: voterId optionId
var undoVoteScript = redis.NewScript(`
if redis.call('HGET', KEYS[2], ARGV[1]) == ARGV[2] then
  redis.call('HDEL', KEYS[2], ARGV[1])
  redis.call('HINCRBY', KEYS[1], ARGV[2], -1)
  redis.call('INCR', KEYS[3])
  return 1
end
return 0
`)

// KEYS: meta counts viewers seq   ARGV: nowMs viewerTTLms
var snapshotScript = redis.NewScript(snapshotLua + `
if redis.call('EXISTS', KEYS[1]) == 0 then return {'NOCACHE'} end
local snap = snapshot(KEYS[1], KEYS[2], KEYS[3], KEYS[4], tonumber(ARGV[1]), tonumber(ARGV[2]))
return {'OK', snap[1], snap[2], snap[3], snap[4]}
`)

// Tracks live viewers. Every open stream heartbeats its connection id; ids
// that stop heartbeating (crashed instance, dropped network) age out.
// KEYS: meta counts viewers seq   ARGV: op(join|beat|leave) connId nowMs viewerTTLms
var presenceScript = redis.NewScript(snapshotLua + `
local meta, counts, viewers, seq = KEYS[1], KEYS[2], KEYS[3], KEYS[4]
local op, conn, now, ttl = ARGV[1], ARGV[2], tonumber(ARGV[3]), tonumber(ARGV[4])

local changed = 0
if op == 'leave' then
  changed = redis.call('ZREM', viewers, conn)
else
  changed = redis.call('ZADD', viewers, now, conn)
end
if redis.call('ZREMRANGEBYSCORE', viewers, '-inf', now - ttl) > 0 then changed = 1 end
redis.call('PEXPIRE', viewers, ttl * 4)
if changed == 1 then redis.call('INCR', seq) end

if redis.call('EXISTS', meta) == 0 then return {changed, 'NOCACHE'} end
local snap = snapshot(meta, counts, viewers, seq, now, ttl)
return {changed, 'OK', snap[1], snap[2], snap[3], snap[4]}
`)

// KEYS: meta seq   ARGV: status closesAtMs(-1 = leave unchanged)
var setStatusScript = redis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 0 then return 0 end
redis.call('HSET', KEYS[1], 'status', ARGV[1])
if ARGV[2] ~= '-1' then redis.call('HSET', KEYS[1], 'closesAt', ARGV[2]) end
redis.call('INCR', KEYS[2])
return 1
`)
