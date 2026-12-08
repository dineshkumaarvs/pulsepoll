package store

import (
	"context"
	"errors"

	"github.com/dineshkumaarvs/pulsepoll/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

var (
	ErrNotFound      = errors.New("resource not found")
	ErrDuplicateKey  = errors.New("duplicate entry")
	ErrAlreadyVoted  = errors.New("voter already submitted a vote for this poll")
	ErrUnauthorized  = errors.New("forbidden: not poll owner")
	ErrPollClosed    = errors.New("poll is closed or expired")
	ErrInvalidOption = errors.New("invalid option selection")
)

// Repository defines database operations so business handlers stay decoupled from storage internals.
type Repository interface {
	CreateUser(ctx context.Context, user *models.User) error
	GetUserByEmail(ctx context.Context, email string) (*models.User, error)
	GetUserByID(ctx context.Context, id bson.ObjectID) (*models.User, error)

	CreatePoll(ctx context.Context, poll *models.Poll) error
	GetPollBySlug(ctx context.Context, slug string) (*models.Poll, error)
	ListPollsByOwner(ctx context.Context, ownerID bson.ObjectID) ([]models.Poll, error)
	ListPublicPolls(ctx context.Context, limit int64) ([]models.Poll, error)
	SetPollActive(ctx context.Context, slug string, ownerID bson.ObjectID, active bool) (*models.Poll, error)
	DeletePoll(ctx context.Context, slug string, ownerID bson.ObjectID) error

	RecordVote(ctx context.Context, vote *models.Vote) (*models.Poll, error)
	GetVoteByVoter(ctx context.Context, pollID bson.ObjectID, voterKey string) (*models.Vote, error)
	Ping(ctx context.Context) error
}
