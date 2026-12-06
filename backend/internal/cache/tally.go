package cache

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

var (
	ErrNotCached      = errors.New("poll not cached")
	ErrPollClosed     = errors.New("poll is closed")
	ErrBadOption      = errors.New("unknown option")
	ErrAlreadyVoted   = errors.New("already voted")
	ErrHydrateTimeout = errors.New("timed out waiting for cache hydration")
)

const (
	// ViewerTTL is how long a stream may go without a heartbeat before it
	// stops counting as a viewer. Streams heartbeat every ViewerTTL/3.
	ViewerTTL = 45 * time.Second
	lockTTL   = 5 * time.Second
)

// Snapshot is the complete live state of one poll. Every realtime event is a
// full snapshot rather than a delta, so a client that misses messages (or
// reconnects) is correct again as soon as the next one arrives.
type Snapshot struct {
	PollID  string           `json:"pollId"`
	Status  string           `json:"status"`
	Seq     int64            `json:"seq"`
	Viewers int64            `json:"viewers"`
	Total   int64            `json:"total"`
	Counts  map[string]int64 `json:"counts"`
}

type keys struct{ meta, counts, voters, viewers, seq, lock string }

func keysFor(pollID string) keys {
	p := "poll:{" + pollID + "}:"
	return keys{p + "meta", p + "counts", p + "voters", p + "viewers", p + "seq", p + "hydrate-lock"}
}

type Tally struct{ rdb *redis.Client }

func NewTally(rdb *redis.Client) *Tally { return &Tally{rdb: rdb} }

// PollState is what Redis needs to know about a poll to accept votes.
type PollState struct {
	ID        string
	OptionIDs []string
	Status    string
	ClosesAt  *time.Time
}

// Hydrate loads a poll into Redis. load is only called if this caller wins
// the hydration lock, so a burst of requests after a Redis restart causes a
// single MongoDB read instead of one per request.
func (t *Tally) Hydrate(ctx context.Context, st PollState, load func(context.Context) (map[string]int64, map[string]string, error)) error {
	k := keysFor(st.ID)
	got, err := t.rdb.SetNX(ctx, k.lock, "1", lockTTL).Result()
	if err != nil {
		return err
	}
	if !got {
		return t.waitForHydration(ctx, k)
	}
	defer t.rdb.Del(context.WithoutCancel(ctx), k.lock)

	if n, err := t.rdb.Exists(ctx, k.meta).Result(); err != nil || n == 1 {
		return err // someone finished just before we took the lock
	}

	counts, voters, err := map[string]int64{}, map[string]string{}, error(nil)
	if load != nil {
		if counts, voters, err = load(ctx); err != nil {
			return fmt.Errorf("load votes: %w", err)
		}
	}

	var closesAt int64
	if st.ClosesAt != nil {
		closesAt = st.ClosesAt.UnixMilli()
	}

	_, err = t.rdb.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.Del(ctx, k.counts, k.voters)
		fields := make([]any, 0, len(st.OptionIDs)*2)
		for _, id := range st.OptionIDs {
			fields = append(fields, id, counts[id])
		}
		p.HSet(ctx, k.counts, fields...)
		if len(voters) > 0 {
			vf := make([]any, 0, len(voters)*2)
			for voter, opt := range voters {
				vf = append(vf, voter, opt)
			}
			p.HSet(ctx, k.voters, vf...)
		}
		// Seed seq from the clock so it keeps increasing even if Redis lost
		// the old value; clients compare seq to discard stale snapshots.
		p.SetNX(ctx, k.seq, time.Now().UnixMilli(), 0)
		// meta goes last: its existence is the "fully hydrated" flag.
		p.HSet(ctx, k.meta, "status", st.Status, "closesAt", closesAt)
		return nil
	})
	return err
}

func (t *Tally) waitForHydration(ctx context.Context, k keys) error {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.After(lockTTL)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline:
			return ErrHydrateTimeout
		case <-ticker.C:
			if n, err := t.rdb.Exists(ctx, k.meta).Result(); err != nil || n == 1 {
				return err
			}
		}
	}
}

// Vote atomically checks the poll is open, the option exists and the voter
// hasn't voted, then increments the count — all inside one Lua script, so two
// simultaneous votes from the same voter can never both succeed.
func (t *Tally) Vote(ctx context.Context, pollID, voterID, optionID string) (Snapshot, error) {
	k := keysFor(pollID)
	res, err := voteScript.Run(ctx, t.rdb,
		[]string{k.meta, k.counts, k.voters, k.viewers, k.seq},
		voterID, optionID, time.Now().UnixMilli(), ViewerTTL.Milliseconds(),
	).Slice()
	if err != nil {
		return Snapshot{}, err
	}
	switch code, _ := res[0].(string); code {
	case "OK":
		return parseSnapshot(pollID, res[1:])
	case "NOCACHE":
		return Snapshot{}, ErrNotCached
	case "CLOSED":
		return Snapshot{}, ErrPollClosed
	case "BADOPTION":
		return Snapshot{}, ErrBadOption
	case "DUPLICATE":
		return Snapshot{}, ErrAlreadyVoted
	default:
		return Snapshot{}, fmt.Errorf("unexpected vote script result %v", res)
	}
}

func (t *Tally) UndoVote(ctx context.Context, pollID, voterID, optionID string) error {
	k := keysFor(pollID)
	return undoVoteScript.Run(ctx, t.rdb, []string{k.counts, k.voters, k.seq}, voterID, optionID).Err()
}

func (t *Tally) Snapshot(ctx context.Context, pollID string) (Snapshot, error) {
	k := keysFor(pollID)
	res, err := snapshotScript.Run(ctx, t.rdb,
		[]string{k.meta, k.counts, k.viewers, k.seq},
		time.Now().UnixMilli(), ViewerTTL.Milliseconds(),
	).Slice()
	if err != nil {
		return Snapshot{}, err
	}
	if code, _ := res[0].(string); code != "OK" {
		return Snapshot{}, ErrNotCached
	}
	return parseSnapshot(pollID, res[1:])
}

type PresenceOp string

const (
	Join  PresenceOp = "join"
	Beat  PresenceOp = "beat"
	Leave PresenceOp = "leave"
)

// Presence records a viewer joining, heartbeating or leaving. changed reports
// whether the viewer count moved (and so is worth broadcasting).
func (t *Tally) Presence(ctx context.Context, pollID string, op PresenceOp, connID string) (changed bool, snap Snapshot, err error) {
	k := keysFor(pollID)
	res, err := presenceScript.Run(ctx, t.rdb,
		[]string{k.meta, k.counts, k.viewers, k.seq},
		string(op), connID, time.Now().UnixMilli(), ViewerTTL.Milliseconds(),
	).Slice()
	if err != nil {
		return false, Snapshot{}, err
	}
	changed = toInt(res[0]) == 1
	if code, _ := res[1].(string); code != "OK" {
		return changed, Snapshot{}, ErrNotCached
	}
	snap, err = parseSnapshot(pollID, res[2:])
	return changed, snap, err
}

// SetStatus updates open/closed in Redis. closesAt < 0 leaves the deadline as
// is; 0 clears it.
func (t *Tally) SetStatus(ctx context.Context, pollID, status string, closesAt int64) error {
	k := keysFor(pollID)
	return setStatusScript.Run(ctx, t.rdb, []string{k.meta, k.seq}, status, closesAt).Err()
}

// VoterChoice returns the option this voter picked, or "" if they haven't voted.
func (t *Tally) VoterChoice(ctx context.Context, pollID, voterID string) (string, error) {
	v, err := t.rdb.HGet(ctx, keysFor(pollID).voters, voterID).Result()
	if errors.Is(err, redis.Nil) {
		return "", nil
	}
	return v, err
}

// Delete drops a poll's live state and returns the seq to stamp on the final
// "deleted" broadcast. seq lingers briefly so that broadcast outranks any
// older snapshot still in flight.
func (t *Tally) Delete(ctx context.Context, pollID string) (int64, error) {
	k := keysFor(pollID)
	pipe := t.rdb.TxPipeline()
	pipe.Del(ctx, k.meta, k.counts, k.voters, k.viewers)
	seq := pipe.Incr(ctx, k.seq)
	pipe.Expire(ctx, k.seq, time.Hour)
	_, err := pipe.Exec(ctx)
	return seq.Val(), err
}

func parseSnapshot(pollID string, vals []any) (Snapshot, error) {
	if len(vals) < 4 {
		return Snapshot{}, fmt.Errorf("malformed snapshot: %v", vals)
	}
	s := Snapshot{PollID: pollID, Counts: map[string]int64{}}
	s.Status, _ = vals[0].(string)
	s.Seq = toInt(vals[1])
	s.Viewers = toInt(vals[2])
	flat, _ := vals[3].([]any)
	for i := 0; i+1 < len(flat); i += 2 {
		opt, _ := flat[i].(string)
		n := toInt(flat[i+1])
		s.Counts[opt] = n
		s.Total += n
	}
	return s, nil
}

func toInt(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	}
	return 0
}
