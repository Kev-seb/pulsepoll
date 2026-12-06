package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/pulsepoll/backend/internal/cache"
	"github.com/pulsepoll/backend/internal/ids"
	"github.com/pulsepoll/backend/internal/models"
)

const (
	// flushEvery coalesces bursts: during a vote storm each client gets at
	// most ~8 updates a second, always the newest, instead of one per vote.
	flushEvery     = 120 * time.Millisecond
	heartbeatEvery = cache.ViewerTTL / 3
)

// stream serves Server-Sent Events. SSE fits this job: updates only flow
// server → browser, it's plain HTTP (works through any proxy), and the
// browser's EventSource reconnects on its own.
func (a *API) stream(c *gin.Context) {
	p, ok := a.loadPoll(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()

	snap, err := a.polls.Snapshot(ctx, p)
	if err != nil {
		internal(c, err)
		return
	}
	choice, err := a.polls.VoterChoice(ctx, p, voterID(c))
	if err != nil {
		internal(c, err)
		return
	}
	owner := isOwner(c, p)
	voted := choice != ""

	// Subscribe before sending the first snapshot so nothing falls in the gap.
	sub := a.hub.Subscribe(p.ID)
	defer a.hub.Unsubscribe(sub)

	connID := ids.Hex(8)
	a.polls.Presence(ctx, p, cache.Join, connID)
	defer func() {
		lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		a.polls.Presence(lctx, p, cache.Leave, connID)
	}()

	h := c.Writer.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no") // stop nginx-style proxies from buffering
	c.Status(http.StatusOK)

	w := c.Writer
	send := func(s cache.Snapshot) bool {
		see := canSeeResults(p, s.Status, owner, voted)
		b, err := json.Marshal(resultsFor(s, see))
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "event: snapshot\ndata: %s\n\n", b); err != nil {
			return false
		}
		w.Flush()
		return true
	}

	fmt.Fprint(w, "retry: 3000\n\n")
	if !send(snap) {
		return
	}

	flush := time.NewTicker(flushEvery)
	defer flush.Stop()
	beat := time.NewTicker(heartbeatEvery)
	defer beat.Stop()

	lastSent := snap.Seq
	dirty := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-sub.Notify:
			dirty = true
		case <-flush.C:
			if !dirty {
				continue
			}
			dirty = false
			s := sub.Latest()
			if s == nil || s.Seq <= lastSent {
				continue // nothing newer than what this client already has
			}
			lastSent = s.Seq
			if !send(*s) || s.Status == models.StatusDeleted {
				return
			}
		case <-beat.C:
			a.polls.Presence(ctx, p, cache.Beat, connID)
			// A comment line keeps idle connections from being cut by proxies.
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			w.Flush()
		}
	}
}
