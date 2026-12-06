package httpapi

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson/primitive"

	"github.com/pulsepoll/backend/internal/cache"
	"github.com/pulsepoll/backend/internal/models"
	"github.com/pulsepoll/backend/internal/polls"
	"github.com/pulsepoll/backend/internal/validate"
)

// viewerDTO tells the client what this particular visitor may see and do.
type viewerDTO struct {
	IsOwner       bool   `json:"isOwner"`
	VotedOptionID string `json:"votedOptionId"`
	CanSeeResults bool   `json:"canSeeResults"`
}

// resultsFor hides per-option counts from someone who isn't allowed to see
// them yet. The total is always shown, so people can see activity.
func resultsFor(s cache.Snapshot, canSee bool) cache.Snapshot {
	if !canSee {
		s.Counts = nil
	}
	return s
}

func canSeeResults(p *models.Poll, status string, isOwner, voted bool) bool {
	return isOwner || voted || p.ResultsVisibility == models.VisibilityAlways || status != models.StatusOpen
}

func isOwner(c *gin.Context, p *models.Poll) bool {
	cl := claimsFrom(c)
	return cl != nil && cl.Subject == p.OwnerID.Hex()
}

func ownerID(c *gin.Context) (primitive.ObjectID, bool) {
	id, err := primitive.ObjectIDFromHex(claimsFrom(c).Subject)
	if err != nil {
		fail(c, http.StatusUnauthorized, "Please log in to continue")
		return id, false
	}
	return id, true
}

// loadPoll validates the :id path parameter before it goes anywhere near the
// database, then fetches the poll.
func (a *API) loadPoll(c *gin.Context) (*models.Poll, bool) {
	id := c.Param("id")
	if !validate.PollID(id) {
		fail(c, http.StatusNotFound, "Poll not found")
		return nil, false
	}
	p, err := a.polls.Get(c.Request.Context(), id)
	if errors.Is(err, polls.ErrNotFound) {
		fail(c, http.StatusNotFound, "Poll not found")
		return nil, false
	}
	if err != nil {
		internal(c, err)
		return nil, false
	}
	return p, true
}

func (a *API) createPoll(c *gin.Context) {
	var req struct {
		Question          string   `json:"question"`
		Options           []string `json:"options"`
		ResultsVisibility string   `json:"resultsVisibility"`
		DurationMinutes   int      `json:"durationMinutes"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		badJSON(c)
		return
	}
	in := validate.Poll{
		Question: req.Question, Options: req.Options,
		ResultsVisibility: req.ResultsVisibility, DurationMinutes: req.DurationMinutes,
	}
	if errs := in.Validate(); len(errs) > 0 {
		failFields(c, errs)
		return
	}
	owner, ok := ownerID(c)
	if !ok {
		return
	}
	p, err := a.polls.Create(c.Request.Context(), owner, claimsFrom(c).Name, in)
	if err != nil {
		internal(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"poll": p})
}

func (a *API) getPoll(c *gin.Context) {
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
	see := canSeeResults(p, snap.Status, owner, choice != "")
	p.Status = snap.Status // effective status, accounting for deadlines
	c.JSON(http.StatusOK, gin.H{
		"poll":    p,
		"results": resultsFor(snap, see),
		"viewer":  viewerDTO{IsOwner: owner, VotedOptionID: choice, CanSeeResults: see},
	})
}

func (a *API) vote(c *gin.Context) {
	var req struct {
		OptionID string `json:"optionId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		badJSON(c)
		return
	}
	if !validate.OptionID(req.OptionID) {
		failFields(c, validate.Errors{"optionId": "Choose one of the options"})
		return
	}
	p, ok := a.loadPoll(c)
	if !ok {
		return
	}

	snap, err := a.polls.Vote(c.Request.Context(), p, voterID(c), req.OptionID)
	switch {
	case errors.Is(err, polls.ErrAlreadyVoted):
		fail(c, http.StatusConflict, err.Error())
		return
	case errors.Is(err, polls.ErrClosed):
		fail(c, http.StatusConflict, err.Error())
		return
	case errors.Is(err, polls.ErrBadOption):
		failFields(c, validate.Errors{"optionId": err.Error()})
		return
	case err != nil:
		internal(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"results": snap,
		"viewer":  viewerDTO{IsOwner: isOwner(c, p), VotedOptionID: req.OptionID, CanSeeResults: true},
	})
}

func (a *API) setStatus(c *gin.Context) {
	var req struct {
		Status string `json:"status"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		badJSON(c)
		return
	}
	if !validate.Status(req.Status) {
		failFields(c, validate.Errors{"status": "Must be 'open' or 'closed'"})
		return
	}
	p, ok := a.loadPoll(c)
	if !ok {
		return
	}
	owner, ok := a.requireOwner(c, p)
	if !ok {
		return
	}
	snap, err := a.polls.SetStatus(c.Request.Context(), p, owner, req.Status)
	if err != nil {
		internal(c, err)
		return
	}
	p.Status = snap.Status
	c.JSON(http.StatusOK, gin.H{"poll": p, "results": snap})
}

func (a *API) deletePoll(c *gin.Context) {
	p, ok := a.loadPoll(c)
	if !ok {
		return
	}
	owner, ok := a.requireOwner(c, p)
	if !ok {
		return
	}
	if err := a.polls.Delete(c.Request.Context(), p, owner); err != nil {
		internal(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (a *API) myPolls(c *gin.Context) {
	owner, ok := ownerID(c)
	if !ok {
		return
	}
	list, err := a.polls.ListMine(c.Request.Context(), owner)
	if err != nil {
		internal(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"polls": list})
}

// requireOwner returns 404 rather than 403 to non-owners, so poll management
// endpoints don't confirm anything to someone probing them.
func (a *API) requireOwner(c *gin.Context, p *models.Poll) (primitive.ObjectID, bool) {
	owner, ok := ownerID(c)
	if !ok {
		return owner, false
	}
	if owner != p.OwnerID {
		fail(c, http.StatusNotFound, "Poll not found")
		return owner, false
	}
	return owner, true
}
