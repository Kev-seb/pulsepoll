// Package models holds the documents persisted in MongoDB.
package models

import (
	"time"

	"go.mongodb.org/mongo-driver/bson/primitive"
)

const (
	StatusOpen    = "open"
	StatusClosed  = "closed"
	StatusDeleted = "deleted" // only ever broadcast, never stored
)

const (
	VisibilityAlways    = "always"     // anyone can watch results live
	VisibilityAfterVote = "after_vote" // results hidden until you vote (avoids bandwagon voting)
)

type User struct {
	ID           primitive.ObjectID `bson:"_id,omitempty" json:"id"`
	Name         string             `bson:"name" json:"name"`
	Email        string             `bson:"email" json:"email"`
	PasswordHash string             `bson:"passwordHash" json:"-"`
	CreatedAt    time.Time          `bson:"createdAt" json:"createdAt"`
}

type Option struct {
	ID   string `bson:"id" json:"id"`
	Text string `bson:"text" json:"text"`
}

type Poll struct {
	ID                string             `bson:"_id" json:"id"`
	OwnerID           primitive.ObjectID `bson:"ownerId" json:"-"`
	OwnerName         string             `bson:"ownerName" json:"ownerName"`
	Question          string             `bson:"question" json:"question"`
	Options           []Option           `bson:"options" json:"options"`
	ResultsVisibility string             `bson:"resultsVisibility" json:"resultsVisibility"`
	Status            string             `bson:"status" json:"status"`
	ClosesAt          *time.Time         `bson:"closesAt,omitempty" json:"closesAt"`
	CreatedAt         time.Time          `bson:"createdAt" json:"createdAt"`
}

func (p *Poll) OptionIDs() []string {
	ids := make([]string, len(p.Options))
	for i, o := range p.Options {
		ids[i] = o.ID
	}
	return ids
}

// Vote is the durable record of a single ballot. A unique index on
// (pollId, voterId) makes MongoDB the final guard against double voting.
type Vote struct {
	ID        primitive.ObjectID `bson:"_id,omitempty"`
	PollID    string             `bson:"pollId"`
	OptionID  string             `bson:"optionId"`
	VoterID   string             `bson:"voterId"`
	CreatedAt time.Time          `bson:"createdAt"`
}
