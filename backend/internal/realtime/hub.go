// Package realtime fans live poll snapshots out to connected browsers.
//
// Every backend instance publishes snapshots to one Redis pub/sub channel and
// subscribes to it. Each instance then delivers a message only to its own
// local SSE subscribers for that poll. That way a vote handled by instance A
// reaches a viewer connected to instance B, and the app scales horizontally.
package realtime

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"

	"github.com/redis/go-redis/v9"

	"github.com/pulsepoll/backend/internal/cache"
)

const channel = "pulsepoll:events"

// Subscriber holds the newest snapshot for one poll plus a wake-up signal.
// Snapshots published by different requests can reach us out of order, so
// instead of a queue we keep a single slot holding the highest seq seen.
// A slow client never builds a backlog, and it can never be left holding an
// older state than one that already arrived.
type Subscriber struct {
	pollID string
	Notify chan struct{} // receives a value whenever Latest may have changed

	mu     sync.Mutex
	latest *cache.Snapshot
}

// Latest returns the newest snapshot received so far (nil if none).
func (s *Subscriber) Latest() *cache.Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.latest
}

func (s *Subscriber) offer(snap cache.Snapshot) {
	s.mu.Lock()
	if s.latest != nil && snap.Seq < s.latest.Seq {
		s.mu.Unlock()
		return
	}
	s.latest = &snap
	s.mu.Unlock()
	select {
	case s.Notify <- struct{}{}:
	default: // already signalled; the reader will pick up the newest value
	}
}

type Hub struct {
	rdb *redis.Client
	log *slog.Logger

	mu   sync.RWMutex
	subs map[string]map[*Subscriber]struct{}
}

func NewHub(rdb *redis.Client, log *slog.Logger) *Hub {
	return &Hub{rdb: rdb, log: log, subs: map[string]map[*Subscriber]struct{}{}}
}

// Publish sends a snapshot to every instance (including this one).
func (h *Hub) Publish(ctx context.Context, s cache.Snapshot) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return h.rdb.Publish(ctx, channel, b).Err()
}

func (h *Hub) Subscribe(pollID string) *Subscriber {
	s := &Subscriber{pollID: pollID, Notify: make(chan struct{}, 1)}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs[pollID] == nil {
		h.subs[pollID] = map[*Subscriber]struct{}{}
	}
	h.subs[pollID][s] = struct{}{}
	return s
}

func (h *Hub) Unsubscribe(s *Subscriber) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.subs[s.pollID], s)
	if len(h.subs[s.pollID]) == 0 {
		delete(h.subs, s.pollID)
	}
}

// Run listens on Redis until ctx is cancelled. go-redis reconnects and
// resubscribes on its own if the connection drops.
func (h *Hub) Run(ctx context.Context) error {
	ps := h.rdb.Subscribe(ctx, channel)
	defer ps.Close()
	if _, err := ps.Receive(ctx); err != nil {
		return err
	}
	h.log.Info("realtime hub subscribed", "channel", channel)

	msgs := ps.Channel()
	for {
		select {
		case <-ctx.Done():
			return nil
		case m, ok := <-msgs:
			if !ok {
				return nil
			}
			var s cache.Snapshot
			if err := json.Unmarshal([]byte(m.Payload), &s); err != nil {
				h.log.Warn("bad realtime payload", "err", err)
				continue
			}
			h.dispatch(s)
		}
	}
}

func (h *Hub) dispatch(s cache.Snapshot) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for sub := range h.subs[s.PollID] {
		sub.offer(s)
	}
}

// LocalSubscribers reports how many streams this instance is serving.
func (h *Hub) LocalSubscribers() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	n := 0
	for _, m := range h.subs {
		n += len(m)
	}
	return n
}
