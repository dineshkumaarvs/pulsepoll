package store

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/dineshkumaarvs/pulsepoll/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// MemoryStore implements Repository with strict uniqueness & concurrency locks for automated tests.
type MemoryStore struct {
	mu           sync.RWMutex
	usersByEmail map[string]*models.User
	usersByID    map[bson.ObjectID]*models.User
	pollsBySlug  map[string]*models.Poll
	votes        map[string]*models.Vote
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		usersByEmail: make(map[string]*models.User),
		usersByID:    make(map[bson.ObjectID]*models.User),
		pollsBySlug:  make(map[string]*models.Poll),
		votes:        make(map[string]*models.Vote),
	}
}

func (s *MemoryStore) Ping(context.Context) error { return nil }

func (s *MemoryStore) CreateUser(_ context.Context, user *models.User) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.usersByEmail[user.Email]; exists {
		return ErrDuplicateKey
	}
	if user.ID.IsZero() {
		user.ID = bson.NewObjectID()
	}
	if user.CreatedAt.IsZero() {
		user.CreatedAt = time.Now().UTC()
	}
	cp := *user
	s.usersByEmail[user.Email] = &cp
	s.usersByID[user.ID] = &cp
	return nil
}

func (s *MemoryStore) GetUserByEmail(_ context.Context, email string) (*models.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.usersByEmail[email]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *u
	return &cp, nil
}

func (s *MemoryStore) GetUserByID(_ context.Context, id bson.ObjectID) (*models.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.usersByID[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *u
	return &cp, nil
}

func clonePoll(p *models.Poll) *models.Poll {
	cp := *p
	cp.Options = make([]models.PollOption, len(p.Options))
	copy(cp.Options, p.Options)
	return &cp
}

func (s *MemoryStore) CreatePoll(_ context.Context, poll *models.Poll) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.pollsBySlug[poll.Slug]; exists {
		return ErrDuplicateKey
	}
	if poll.ID.IsZero() {
		poll.ID = bson.NewObjectID()
	}
	if poll.CreatedAt.IsZero() {
		poll.CreatedAt = time.Now().UTC()
	}
	s.pollsBySlug[poll.Slug] = clonePoll(poll)
	return nil
}

func (s *MemoryStore) GetPollBySlug(_ context.Context, slug string) (*models.Poll, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.pollsBySlug[slug]
	if !ok {
		return nil, ErrNotFound
	}
	return clonePoll(p), nil
}

func (s *MemoryStore) ListPollsByOwner(_ context.Context, ownerID bson.ObjectID) ([]models.Poll, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var list []models.Poll
	for _, p := range s.pollsBySlug {
		if p.OwnerID == ownerID {
			list = append(list, *clonePoll(p))
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt.After(list[j].CreatedAt) })
	if list == nil {
		list = []models.Poll{}
	}
	return list, nil
}

func (s *MemoryStore) ListPublicPolls(_ context.Context, limit int64) ([]models.Poll, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var list []models.Poll
	for _, p := range s.pollsBySlug {
		if p.IsPublic {
			list = append(list, *clonePoll(p))
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt.After(list[j].CreatedAt) })
	if limit > 0 && int64(len(list)) > limit {
		list = list[:limit]
	}
	if list == nil {
		list = []models.Poll{}
	}
	return list, nil
}

func (s *MemoryStore) SetPollActive(_ context.Context, slug string, ownerID bson.ObjectID, active bool) (*models.Poll, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pollsBySlug[slug]
	if !ok {
		return nil, ErrNotFound
	}
	if p.OwnerID != ownerID {
		return nil, ErrUnauthorized
	}
	p.IsActive = active
	return clonePoll(p), nil
}

func (s *MemoryStore) DeletePoll(_ context.Context, slug string, ownerID bson.ObjectID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pollsBySlug[slug]
	if !ok {
		return ErrNotFound
	}
	if p.OwnerID != ownerID {
		return ErrUnauthorized
	}
	delete(s.pollsBySlug, slug)
	return nil
}

func (s *MemoryStore) RecordVote(_ context.Context, vote *models.Vote) (*models.Poll, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pollsBySlug[vote.Slug]
	if !ok {
		return nil, ErrNotFound
	}
	if !p.IsActive || (p.ExpiresAt != nil && time.Now().UTC().After(*p.ExpiresAt)) {
		return nil, ErrPollClosed
	}

	valid := make(map[string]int, len(p.Options))
	for i, o := range p.Options {
		valid[o.ID] = i
	}
	if len(vote.OptionIDs) == 0 || (!p.AllowMultiple && len(vote.OptionIDs) > 1) {
		return nil, ErrInvalidOption
	}
	for _, oid := range vote.OptionIDs {
		if _, ok := valid[oid]; !ok {
			return nil, ErrInvalidOption
		}
	}

	key := p.ID.Hex() + ":" + vote.VoterKey
	if _, dup := s.votes[key]; dup {
		return nil, ErrAlreadyVoted
	}
	if vote.ID.IsZero() {
		vote.ID = bson.NewObjectID()
	}
	vote.PollID = p.ID
	if vote.CreatedAt.IsZero() {
		vote.CreatedAt = time.Now().UTC()
	}
	cpVote := *vote
	s.votes[key] = &cpVote

	p.TotalVotes++
	for _, oid := range vote.OptionIDs {
		idx := valid[oid]
		p.Options[idx].Votes++
	}
	return clonePoll(p), nil
}

func (s *MemoryStore) GetVoteByVoter(_ context.Context, pollID bson.ObjectID, voterKey string) (*models.Vote, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.votes[pollID.Hex()+":"+voterKey]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *v
	return &cp, nil
}
