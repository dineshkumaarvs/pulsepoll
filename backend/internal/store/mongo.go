package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/dineshkumaarvs/pulsepoll/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// MongoStore persists users, polls, and deduplicated votes in MongoDB.
type MongoStore struct {
	client *mongo.Client
	db     *mongo.Database
	users  *mongo.Collection
	polls  *mongo.Collection
	votes  *mongo.Collection
}

func NewMongoStore(ctx context.Context, uri, dbName string) (*MongoStore, error) {
	client, err := mongo.Connect(options.Client().ApplyURI(uri).SetServerSelectionTimeout(10 * time.Second))
	if err != nil {
		return nil, fmt.Errorf("mongo connect failed: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx, nil); err != nil {
		return nil, fmt.Errorf("mongo ping failed: %w", err)
	}

	db := client.Database(dbName)
	ms := &MongoStore{
		client: client,
		db:     db,
		users:  db.Collection("users"),
		polls:  db.Collection("polls"),
		votes:  db.Collection("votes"),
	}
	if err := ms.ensureIndexes(pingCtx); err != nil {
		return nil, err
	}
	return ms, nil
}

func (m *MongoStore) ensureIndexes(ctx context.Context) error {
	if _, err := m.users.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "email", Value: 1}},
		Options: options.Index().SetUnique(true),
	}); err != nil {
		return fmt.Errorf("users index failed: %w", err)
	}

	if _, err := m.polls.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "slug", Value: 1}}, Options: options.Index().SetUnique(true)},
		{Keys: bson.D{{Key: "ownerId", Value: 1}, {Key: "createdAt", Value: -1}}},
		{Keys: bson.D{{Key: "isPublic", Value: 1}, {Key: "createdAt", Value: -1}}},
	}); err != nil {
		return fmt.Errorf("polls index failed: %w", err)
	}

	if _, err := m.votes.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "pollId", Value: 1}, {Key: "voterKey", Value: 1}},
		Options: options.Index().SetUnique(true),
	}); err != nil {
		return fmt.Errorf("votes unique index failed: %w", err)
	}
	return nil
}

func (m *MongoStore) Close(ctx context.Context) error {
	return m.client.Disconnect(ctx)
}

func (m *MongoStore) Ping(ctx context.Context) error {
	return m.client.Ping(ctx, nil)
}

func (m *MongoStore) CreateUser(ctx context.Context, user *models.User) error {
	if user.ID.IsZero() {
		user.ID = bson.NewObjectID()
	}
	if user.CreatedAt.IsZero() {
		user.CreatedAt = time.Now().UTC()
	}
	_, err := m.users.InsertOne(ctx, user)
	if mongo.IsDuplicateKeyError(err) {
		return ErrDuplicateKey
	}
	return err
}

func (m *MongoStore) GetUserByEmail(ctx context.Context, email string) (*models.User, error) {
	var u models.User
	err := m.users.FindOne(ctx, bson.D{{Key: "email", Value: email}}).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (m *MongoStore) GetUserByID(ctx context.Context, id bson.ObjectID) (*models.User, error) {
	var u models.User
	err := m.users.FindOne(ctx, bson.D{{Key: "_id", Value: id}}).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (m *MongoStore) CreatePoll(ctx context.Context, poll *models.Poll) error {
	if poll.ID.IsZero() {
		poll.ID = bson.NewObjectID()
	}
	if poll.CreatedAt.IsZero() {
		poll.CreatedAt = time.Now().UTC()
	}
	_, err := m.polls.InsertOne(ctx, poll)
	if mongo.IsDuplicateKeyError(err) {
		return ErrDuplicateKey
	}
	return err
}

func (m *MongoStore) GetPollBySlug(ctx context.Context, slug string) (*models.Poll, error) {
	var p models.Poll
	err := m.polls.FindOne(ctx, bson.D{{Key: "slug", Value: slug}}).Decode(&p)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (m *MongoStore) ListPollsByOwner(ctx context.Context, ownerID bson.ObjectID) ([]models.Poll, error) {
	opts := options.Find().SetSort(bson.D{{Key: "createdAt", Value: -1}}).SetLimit(100)
	cur, err := m.polls.Find(ctx, bson.D{{Key: "ownerId", Value: ownerID}}, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	var polls []models.Poll
	if err := cur.All(ctx, &polls); err != nil {
		return nil, err
	}
	if polls == nil {
		polls = []models.Poll{}
	}
	return polls, nil
}

func (m *MongoStore) ListPublicPolls(ctx context.Context, limit int64) ([]models.Poll, error) {
	if limit <= 0 || limit > 24 {
		limit = 12
	}
	opts := options.Find().SetSort(bson.D{{Key: "createdAt", Value: -1}}).SetLimit(limit)
	cur, err := m.polls.Find(ctx, bson.D{{Key: "isPublic", Value: true}}, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	var polls []models.Poll
	if err := cur.All(ctx, &polls); err != nil {
		return nil, err
	}
	if polls == nil {
		polls = []models.Poll{}
	}
	return polls, nil
}

func (m *MongoStore) SetPollActive(ctx context.Context, slug string, ownerID bson.ObjectID, active bool) (*models.Poll, error) {
	existing, err := m.GetPollBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	if existing.OwnerID != ownerID {
		return nil, ErrUnauthorized
	}

	var updated models.Poll
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	err = m.polls.FindOneAndUpdate(
		ctx,
		bson.D{{Key: "_id", Value: existing.ID}, {Key: "ownerId", Value: ownerID}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "isActive", Value: active}}}},
		opts,
	).Decode(&updated)
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

func (m *MongoStore) DeletePoll(ctx context.Context, slug string, ownerID bson.ObjectID) error {
	existing, err := m.GetPollBySlug(ctx, slug)
	if err != nil {
		return err
	}
	if existing.OwnerID != ownerID {
		return ErrUnauthorized
	}
	if _, err := m.polls.DeleteOne(ctx, bson.D{{Key: "_id", Value: existing.ID}}); err != nil {
		return err
	}
	_, _ = m.votes.DeleteMany(ctx, bson.D{{Key: "pollId", Value: existing.ID}})
	return nil
}

func (m *MongoStore) RecordVote(ctx context.Context, vote *models.Vote) (*models.Poll, error) {
	poll, err := m.GetPollBySlug(ctx, vote.Slug)
	if err != nil {
		return nil, err
	}
	if !poll.IsActive || (poll.ExpiresAt != nil && time.Now().UTC().After(*poll.ExpiresAt)) {
		return nil, ErrPollClosed
	}

	validOpts := make(map[string]struct{}, len(poll.Options))
	for _, opt := range poll.Options {
		validOpts[opt.ID] = struct{}{}
	}
	if len(vote.OptionIDs) == 0 || (!poll.AllowMultiple && len(vote.OptionIDs) > 1) {
		return nil, ErrInvalidOption
	}
	for _, oid := range vote.OptionIDs {
		if _, ok := validOpts[oid]; !ok {
			return nil, ErrInvalidOption
		}
	}

	if vote.ID.IsZero() {
		vote.ID = bson.NewObjectID()
	}
	vote.PollID = poll.ID
	if vote.CreatedAt.IsZero() {
		vote.CreatedAt = time.Now().UTC()
	}

	// Unique compound index (pollId, voterKey) enforces one submission per voter atomically.
	if _, err := m.votes.InsertOne(ctx, vote); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return nil, ErrAlreadyVoted
		}
		return nil, err
	}

	var updated models.Poll
	opts := options.FindOneAndUpdate().
		SetReturnDocument(options.After).
		SetArrayFilters([]any{bson.M{"elem.id": bson.M{"$in": vote.OptionIDs}}})

	err = m.polls.FindOneAndUpdate(
		ctx,
		bson.D{{Key: "_id", Value: poll.ID}},
		bson.D{{Key: "$inc", Value: bson.D{
			{Key: "totalVotes", Value: 1},
			{Key: "options.$[elem].votes", Value: 1},
		}}},
		opts,
	).Decode(&updated)
	if err != nil {
		_, _ = m.votes.DeleteOne(ctx, bson.D{{Key: "_id", Value: vote.ID}})
		return nil, err
	}
	return &updated, nil
}

func (m *MongoStore) GetVoteByVoter(ctx context.Context, pollID bson.ObjectID, voterKey string) (*models.Vote, error) {
	var v models.Vote
	err := m.votes.FindOne(ctx, bson.D{{Key: "pollId", Value: pollID}, {Key: "voterKey", Value: voterKey}}).Decode(&v)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}
