package store

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/pulsepoll/backend/internal/models"
)

const maxPollsPerList = 100

func (s *Store) CreatePoll(ctx context.Context, p *models.Poll) error {
	_, err := s.polls.InsertOne(ctx, p)
	if mongo.IsDuplicateKeyError(err) {
		return ErrDuplicateID
	}
	return err
}

func (s *Store) PollByID(ctx context.Context, id string) (*models.Poll, error) {
	var p models.Poll
	err := s.polls.FindOne(ctx, bson.M{"_id": id}).Decode(&p)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	return &p, err
}

func (s *Store) PollsByOwner(ctx context.Context, owner primitive.ObjectID) ([]models.Poll, error) {
	cur, err := s.polls.Find(ctx,
		bson.M{"ownerId": owner},
		options.Find().SetSort(bson.D{{Key: "createdAt", Value: -1}}).SetLimit(maxPollsPerList),
	)
	if err != nil {
		return nil, err
	}
	polls := []models.Poll{}
	if err := cur.All(ctx, &polls); err != nil {
		return nil, err
	}
	return polls, nil
}

// SetPollStatus changes open/closed. Reopening also clears any deadline,
// otherwise an expired poll would immediately count as closed again.
func (s *Store) SetPollStatus(ctx context.Context, id string, owner primitive.ObjectID, status string) error {
	update := bson.M{"$set": bson.M{"status": status}}
	if status == models.StatusOpen {
		update["$unset"] = bson.M{"closesAt": ""}
	}
	res, err := s.polls.UpdateOne(ctx, bson.M{"_id": id, "ownerId": owner}, update)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeletePoll(ctx context.Context, id string, owner primitive.ObjectID) error {
	res, err := s.polls.DeleteOne(ctx, bson.M{"_id": id, "ownerId": owner})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrNotFound
	}
	_, err = s.votes.DeleteMany(ctx, bson.M{"pollId": id})
	return err
}
