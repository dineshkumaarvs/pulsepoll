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
	IsPublic      bool          `bson:"isPublic" json:"isPublic"`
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
// Counts, TotalVotes, and IsActive are omitted on metadata-only events such as viewer_count.
type PollEvent struct {
	Type        string           `json:"type"`
	Slug        string           `json:"slug"`
	Counts      map[string]int64 `json:"counts,omitempty"`
	TotalVotes  *int64           `json:"totalVotes,omitempty"`
	IsActive    *bool            `json:"isActive,omitempty"`
	ViewerCount int64            `json:"viewerCount"`
	RecentVote  *ActivityItem    `json:"recentVote,omitempty"`
	Feed        []ActivityItem   `json:"feed,omitempty"`
	Timestamp   string           `json:"timestamp"`
}

func Int64Ptr(v int64) *int64 { return &v }
func BoolPtr(v bool) *bool    { return &v }

// ActivityItem records an anonymized live vote entry stored in Redis List (poll:feed:<slug>).
type ActivityItem struct {
	OptionText string `json:"optionText"`
	Timestamp  string `json:"timestamp"`
}

// PollView is returned by read endpoints, enriched with live Redis counters, feed, and viewer choice.
type PollView struct {
	Poll
	IsOwner     bool           `json:"isOwner"`
	HasVoted    bool           `json:"hasVoted"`
	VotedOption []string       `json:"votedOptions,omitempty"`
	ViewerCount int64          `json:"viewerCount"`
	RecentFeed  []ActivityItem `json:"recentFeed,omitempty"`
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
	IsPublic      *bool    `json:"isPublic"`
	ExpiresInMins int      `json:"expiresInMinutes"`
}

type VoteRequest struct {
	OptionIDs []string `json:"optionIds"`
	VoterKey  string   `json:"voterKey"`
}

type ToggleStatusRequest struct {
	IsActive bool `json:"isActive"`
}
