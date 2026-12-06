// Package polls holds the poll business logic. It coordinates MongoDB (the
// durable record), Redis (live tallies) and the realtime hub (broadcasts), so
// HTTP handlers stay thin.
package polls

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"go.mongodb.org/mongo-driver/bson/primitive"

	"github.com/pulsepoll/backend/internal/cache"
	"github.com/pulsepoll/backend/internal/ids"
	"github.com/pulsepoll/backend/internal/models"
	"github.com/pulsepoll/backend/internal/realtime"
	"github.com/pulsepoll/backend/internal/store"
	"github.com/pulsepoll/backend/internal/validate"
)

var (
	ErrNotFound     = errors.New("poll not found")
	ErrClosed       = errors.New("this poll is closed")
	ErrBadOption    = errors.New("that option is not part of this poll")
	ErrAlreadyVoted = errors.New("you have already voted on this poll")
)

type Service struct {
	store *store.Store
	tally *cache.Tally
	hub   *realtime.Hub
	log   *slog.Logger
}

func NewService(st *store.Store, t *cache.Tally, h *realtime.Hub, log *slog.Logger) *Service {
	return &Service{store: st, tally: t, hub: h, log: log}
}

func (s *Service) Create(ctx context.Context, owner primitive.ObjectID, ownerName string, in validate.Poll) (*models.Poll, error) {
	opts := make([]models.Option, len(in.Options))
	for i, text := range in.Options {
		opts[i] = models.Option{ID: ids.Base62(6), Text: text}
	}
	p := &models.Poll{
		OwnerID:           owner,
		OwnerName:         ownerName,
		Question:          in.Question,
		Options:           opts,
		ResultsVisibility: in.ResultsVisibility,
		Status:            models.StatusOpen,
		CreatedAt:         time.Now().UTC(),
	}
	if in.DurationMinutes > 0 {
		t := p.CreatedAt.Add(time.Duration(in.DurationMinutes) * time.Minute)
		p.ClosesAt = &t
	}

	// 62^8 ids make a collision essentially impossible, but retry anyway.
	var err error
	for range 3 {
		p.ID = ids.Base62(8)
		if err = s.store.CreatePoll(ctx, p); !errors.Is(err, store.ErrDuplicateID) {
			break
		}
	}
	if err != nil {
		return nil, err
	}
	// Warm the cache now; if Redis hiccups, the first read hydrates lazily.
	if err := s.hydrate(ctx, p); err != nil {
		s.log.Warn("warm cache after create", "poll", p.ID, "err", err)
	}
	return p, nil
}

func (s *Service) Get(ctx context.Context, id string) (*models.Poll, error) {
	p, err := s.store.PollByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrNotFound
	}
	return p, err
}

func (s *Service) hydrate(ctx context.Context, p *models.Poll) error {
	return s.tally.Hydrate(ctx, cache.PollState{
		ID: p.ID, OptionIDs: p.OptionIDs(), Status: p.Status, ClosesAt: p.ClosesAt,
	}, func(ctx context.Context) (map[string]int64, map[string]string, error) {
		return s.store.VoteState(ctx, p.ID)
	})
}

// withCache runs fn and, if Redis doesn't have the poll (e.g. after a Redis
// restart), rebuilds it from MongoDB and tries once more.
func withCache[T any](ctx context.Context, s *Service, p *models.Poll, fn func() (T, error)) (T, error) {
	v, err := fn()
	if !errors.Is(err, cache.ErrNotCached) {
		return v, err
	}
	if err := s.hydrate(ctx, p); err != nil {
		var zero T
		return zero, fmt.Errorf("hydrate: %w", err)
	}
	return fn()
}

func (s *Service) Snapshot(ctx context.Context, p *models.Poll) (cache.Snapshot, error) {
	return withCache(ctx, s, p, func() (cache.Snapshot, error) { return s.tally.Snapshot(ctx, p.ID) })
}

// VoterChoice returns the option voterID picked ("" if none). Call after
// Snapshot so the cache is known to be warm.
func (s *Service) VoterChoice(ctx context.Context, p *models.Poll, voterID string) (string, error) {
	return s.tally.VoterChoice(ctx, p.ID, voterID)
}

// Vote: Redis decides (atomic dedupe + count), MongoDB records, hub broadcasts.
// If the durable write fails, the Redis increment is rolled back so the two
// never disagree.
func (s *Service) Vote(ctx context.Context, p *models.Poll, voterID, optionID string) (cache.Snapshot, error) {
	snap, err := withCache(ctx, s, p, func() (cache.Snapshot, error) {
		return s.tally.Vote(ctx, p.ID, voterID, optionID)
	})
	switch {
	case errors.Is(err, cache.ErrPollClosed):
		return snap, ErrClosed
	case errors.Is(err, cache.ErrBadOption):
		return snap, ErrBadOption
	case errors.Is(err, cache.ErrAlreadyVoted):
		return snap, ErrAlreadyVoted
	case err != nil:
		return snap, err
	}

	err = s.store.InsertVote(ctx, &models.Vote{
		PollID: p.ID, OptionID: optionID, VoterID: voterID, CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		undoCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if uerr := s.tally.UndoVote(undoCtx, p.ID, voterID, optionID); uerr != nil {
			s.log.Error("undo vote failed; tally may be off until rehydration", "poll", p.ID, "err", uerr)
		}
		if errors.Is(err, store.ErrDuplicateVote) {
			return cache.Snapshot{}, ErrAlreadyVoted
		}
		return cache.Snapshot{}, fmt.Errorf("record vote: %w", err)
	}

	s.publish(ctx, snap)
	return snap, nil
}

func (s *Service) SetStatus(ctx context.Context, p *models.Poll, owner primitive.ObjectID, status string) (cache.Snapshot, error) {
	if err := s.store.SetPollStatus(ctx, p.ID, owner, status); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return cache.Snapshot{}, ErrNotFound
		}
		return cache.Snapshot{}, err
	}
	closesAt := int64(-1)
	if status == models.StatusOpen {
		closesAt = 0
		p.ClosesAt = nil
	}
	p.Status = status
	if err := s.tally.SetStatus(ctx, p.ID, status, closesAt); err != nil {
		return cache.Snapshot{}, err
	}
	snap, err := s.Snapshot(ctx, p)
	if err != nil {
		return snap, err
	}
	s.publish(ctx, snap)
	return snap, nil
}

func (s *Service) Delete(ctx context.Context, p *models.Poll, owner primitive.ObjectID) error {
	if err := s.store.DeletePoll(ctx, p.ID, owner); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	seq, err := s.tally.Delete(ctx, p.ID)
	if err != nil {
		s.log.Warn("clear cache after delete", "poll", p.ID, "err", err)
	}
	s.publish(ctx, cache.Snapshot{PollID: p.ID, Status: models.StatusDeleted, Seq: seq})
	return nil
}

// Summary is one row of the owner's dashboard.
type Summary struct {
	Poll    models.Poll `json:"poll"`
	Status  string      `json:"status"`
	Total   int64       `json:"total"`
	Viewers int64       `json:"viewers"`
}

func (s *Service) ListMine(ctx context.Context, owner primitive.ObjectID) ([]Summary, error) {
	ps, err := s.store.PollsByOwner(ctx, owner)
	if err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(ps))
	for i := range ps {
		snap, err := s.Snapshot(ctx, &ps[i])
		if err != nil {
			return nil, err
		}
		out = append(out, Summary{Poll: ps[i], Status: snap.Status, Total: snap.Total, Viewers: snap.Viewers})
	}
	return out, nil
}

// Presence records a stream joining, heartbeating or leaving, and broadcasts
// the new viewer count when it changed.
func (s *Service) Presence(ctx context.Context, p *models.Poll, op cache.PresenceOp, connID string) {
	changed, snap, err := s.tally.Presence(ctx, p.ID, op, connID)
	if err != nil {
		if !errors.Is(err, cache.ErrNotCached) {
			s.log.Warn("presence", "poll", p.ID, "op", op, "err", err)
		}
		return
	}
	if changed {
		s.publish(ctx, snap)
	}
}

func (s *Service) publish(ctx context.Context, snap cache.Snapshot) {
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := s.hub.Publish(pctx, snap); err != nil {
		s.log.Error("publish snapshot", "poll", snap.PollID, "err", err)
	}
}
