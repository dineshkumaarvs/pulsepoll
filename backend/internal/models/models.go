package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// User represents an authenticated poll creator.
type User struct {
	ID           bson.ObjectID `bson:"_id,omitempty" json:"id"`
	Name         string        `bson:"name" json:"name"`
	Email        string        `bson:"email" json:"email"`
	PasswordHash string        `bson:"passwordHash" json:"-"`
	CreatedAt    time.Time     `bson:"createdAt" json:"createdAt"`
}

// PollOption represents a single selectable option on a poll.
type PollOption struct {
	ID    string `bson:"id" json:"id"`
	Text  string `bson:"text" json:"text"`
	Votes int64  `bson:"votes" json:"votes"`
}

// Poll stores the canonical poll metadata and persisted vote tallies in MongoDB.
type Poll struct {
	ID            bson.ObjectID `bson:"_id,omitempty" json:"id"`
	Slug          string        `bson:"slug" json:"slug"`
	Question      string        `bson:"question" json:"question"`
	Options       []PollOption  `bson:"options" json:"options"`
	AllowMultiple bool          `bson:"allowMultiple" json:"allowMultiple"`
	IsActive      bool          `bson:"isActive" json:"isActive"`
	TotalVotes    int64         `bson:"totalVotes" json:"totalVotes"`
	OwnerID       bson.ObjectID `bson:"ownerId" json:"ownerId"`
	OwnerName     string        `bson:"ownerName" json:"ownerName"`
	ExpiresAt     *time.Time    `bson:"expiresAt,omitempty" json:"expiresAt,omitempty"`
	CreatedAt     time.Time     `bson:"createdAt" json:"createdAt"`
}

// Vote records each individual voter submission for auditability and deduplication.
type Vote struct {
	ID        bson.ObjectID `bson:"_id,omitempty" json:"id"`
	PollID    bson.ObjectID `bson:"pollId" json:"pollId"`
	Slug      string        `bson:"slug" json:"slug"`
	VoterKey  string        `bson:"voterKey" json:"voterKey"`
	OptionIDs []string      `bson:"optionIds" json:"optionIds"`
	CreatedAt time.Time     `bson:"createdAt" json:"createdAt"`
}

// PollEvent is published via Redis Pub/Sub and streamed to WebSocket clients.
type PollEvent struct {
	Type        string           `json:"type"`
	Slug        string           `json:"slug"`
	Counts      map[string]int64 `json:"counts"`
	TotalVotes  int64            `json:"totalVotes"`
	IsActive    bool             `json:"isActive"`
	ViewerCount int64            `json:"viewerCount"`
	Timestamp   string           `json:"timestamp"`
}

// PollView is returned by read endpoints, enriched with live Redis counters and viewer choice.
type PollView struct {
	Poll
	IsOwner     bool     `json:"isOwner"`
	HasVoted    bool     `json:"hasVoted"`
	VotedOption []string `json:"votedOptions,omitempty"`
	ViewerCount int64    `json:"viewerCount"`
}

type SignupRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type AuthResponse struct {
	Token string `json:"token"`
	User  User   `json:"user"`
}

type CreatePollRequest struct {
	Question      string   `json:"question"`
	Options       []string `json:"options"`
	AllowMultiple bool     `json:"allowMultiple"`
	ExpiresInMins int      `json:"expiresInMinutes"`
}

type VoteRequest struct {
	OptionIDs []string `json:"optionIds"`
	VoterKey  string   `json:"voterKey"`
}

type ToggleStatusRequest struct {
	IsActive bool `json:"isActive"`
}
