package store

import (
	"context"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/pulsepoll/backend/internal/models"
)

func (s *Store) InsertVote(ctx context.Context, v *models.Vote) error {
	_, err := s.votes.InsertOne(ctx, v)
	if mongo.IsDuplicateKeyError(err) {
		return ErrDuplicateVote
	}
	return err
}

// VoteState rebuilds a poll's tally from the vote records. It's used to
// re-hydrate Redis after a cache restart, so Redis can always be rebuilt.
func (s *Store) VoteState(ctx context.Context, pollID string) (counts map[string]int64, voters map[string]string, err error) {
	cur, err := s.votes.Find(ctx, bson.M{"pollId": pollID},
		options.Find().SetProjection(bson.M{"voterId": 1, "optionId": 1, "_id": 0}))
	if err != nil {
		return nil, nil, err
	}
	defer cur.Close(ctx)

	counts = map[string]int64{}
	voters = map[string]string{}
	for cur.Next(ctx) {
		var v struct {
			VoterID  string `bson:"voterId"`
			OptionID string `bson:"optionId"`
		}
		if err := cur.Decode(&v); err != nil {
			return nil, nil, err
		}
		counts[v.OptionID]++
		voters[v.VoterID] = v.OptionID
	}
	return counts, voters, cur.Err()
}
