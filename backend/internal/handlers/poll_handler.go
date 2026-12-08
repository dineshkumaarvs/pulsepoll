package handlers

import (
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/dineshkumaarvs/pulsepoll/backend/internal/auth"
	"github.com/dineshkumaarvs/pulsepoll/backend/internal/models"
	"github.com/dineshkumaarvs/pulsepoll/backend/internal/realtime"
	"github.com/dineshkumaarvs/pulsepoll/backend/internal/store"
	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type PollHandler struct {
	repo store.Repository
	hub  *realtime.RedisHub
}

func NewPollHandler(repo store.Repository, hub *realtime.RedisHub) *PollHandler {
	return &PollHandler{repo: repo, hub: hub}
}

func generateSlug() (string, error) {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

var validVoterKeyRe = regexp.MustCompile(`^[A-Za-z0-9_-]{8,128}$`)

func dedupStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; !ok {
			seen[trimmed] = struct{}{}
			out = append(out, trimmed)
		}
	}
	return out
}

func (h *PollHandler) CreatePoll(c *gin.Context) {
	var req models.CreatePollRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid poll payload"})
		return
	}

	question := strings.TrimSpace(req.Question)
	if len(question) < 5 || len(question) > 220 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "question must be 5–220 characters"})
		return
	}

	var opts []models.PollOption
	seenLower := make(map[string]struct{})
	for _, raw := range req.Options {
		txt := strings.TrimSpace(raw)
		if txt == "" {
			continue
		}
		if len(txt) > 120 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "each option must be under 120 characters"})
			return
		}
		low := strings.ToLower(txt)
		if _, dup := seenLower[low]; dup {
			c.JSON(http.StatusBadRequest, gin.H{"error": "options must be distinct"})
			return
		}
		seenLower[low] = struct{}{}
		opts = append(opts, models.PollOption{
			ID:    fmt.Sprintf("opt_%d", len(opts)),
			Text:  txt,
			Votes: 0,
		})
	}

	if len(opts) < 2 || len(opts) > 10 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "a poll requires between 2 and 10 unique non-empty options"})
		return
	}

	if req.ExpiresInMins < 0 || req.ExpiresInMins > 43200 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "expiresInMinutes must be between 0 and 43200 (30 days)"})
		return
	}

	uidHex, _ := c.Get(auth.ContextUserIDKey)
	uname, _ := c.Get(auth.ContextUserNameKey)
	ownerOID, err := bson.ObjectIDFromHex(uidHex.(string))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid user session"})
		return
	}

	slug, err := generateSlug()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to generate share slug"})
		return
	}

	var expiresAt *time.Time
	if req.ExpiresInMins > 0 {
		t := time.Now().UTC().Add(time.Duration(req.ExpiresInMins) * time.Minute)
		expiresAt = &t
	}

	isPublic := true
	if req.IsPublic != nil {
		isPublic = *req.IsPublic
	}

	poll := &models.Poll{
		Slug:          slug,
		Question:      question,
		Options:       opts,
		AllowMultiple: req.AllowMultiple,
		IsPublic:      isPublic,
		IsActive:      true,
		TotalVotes:    0,
		OwnerID:       ownerOID,
		OwnerName:     fmt.Sprintf("%v", uname),
		ExpiresAt:     expiresAt,
	}

	if err := h.repo.CreatePoll(c.Request.Context(), poll); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not persist poll"})
		return
	}
	if err := h.hub.SeedCounts(c.Request.Context(), poll); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not initialize real-time counters"})
		return
	}

	c.JSON(http.StatusCreated, poll)
}

func (h *PollHandler) GetPoll(c *gin.Context) {
	slug := strings.TrimSpace(c.Param("slug"))
	if slug == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "poll slug is required"})
		return
	}

	poll, err := h.repo.GetPollBySlug(c.Request.Context(), slug)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "poll not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch poll"})
		return
	}

	if poll.ExpiresAt != nil && time.Now().UTC().After(*poll.ExpiresAt) {
		poll.IsActive = false
	}

	if counts, total, err := h.hub.GetLiveCounts(c.Request.Context(), poll); err == nil {
		for i := range poll.Options {
			if cnt, ok := counts[poll.Options[i].ID]; ok {
				poll.Options[i].Votes = cnt
			}
		}
		poll.TotalVotes = total
	}

	isOwner := false
	if uidAny, exists := c.Get(auth.ContextUserIDKey); exists {
		if uidStr, ok := uidAny.(string); ok && uidStr == poll.OwnerID.Hex() {
			isOwner = true
		}
	}

	hasVoted := false
	var votedOpts []string
	voterKey := strings.TrimSpace(c.Query("voterKey"))
	if voterKey == "" {
		voterKey = strings.TrimSpace(c.GetHeader("X-Voter-Key"))
	}
	if voterKey != "" {
		if v, err := h.repo.GetVoteByVoter(c.Request.Context(), poll.ID, voterKey); err == nil {
			hasVoted = true
			votedOpts = v.OptionIDs
		}
	}

	c.JSON(http.StatusOK, models.PollView{
		Poll:        *poll,
		IsOwner:     isOwner,
		HasVoted:    hasVoted,
		VotedOption: votedOpts,
		ViewerCount: h.hub.ViewerCount(slug),
		RecentFeed:  h.hub.GetRecentFeed(c.Request.Context(), slug),
	})
}

func (h *PollHandler) ListPublicPolls(c *gin.Context) {
	polls, err := h.repo.ListPublicPolls(c.Request.Context(), 12)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not fetch public polls"})
		return
	}
	now := time.Now().UTC()
	for i := range polls {
		if polls[i].ExpiresAt != nil && now.After(*polls[i].ExpiresAt) {
			polls[i].IsActive = false
		}
		if counts, total, err := h.hub.GetLiveCounts(c.Request.Context(), &polls[i]); err == nil {
			for j := range polls[i].Options {
				if cnt, ok := counts[polls[i].Options[j].ID]; ok {
					polls[i].Options[j].Votes = cnt
				}
			}
			polls[i].TotalVotes = total
		}
	}
	c.JSON(http.StatusOK, gin.H{"polls": polls})
}

func (h *PollHandler) ListMyPolls(c *gin.Context) {
	uidHex, _ := c.Get(auth.ContextUserIDKey)
	ownerOID, err := bson.ObjectIDFromHex(uidHex.(string))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid session"})
		return
	}
	polls, err := h.repo.ListPollsByOwner(c.Request.Context(), ownerOID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not list polls"})
		return
	}
	for i := range polls {
		if counts, total, err := h.hub.GetLiveCounts(c.Request.Context(), &polls[i]); err == nil {
			for j := range polls[i].Options {
				if cnt, ok := counts[polls[i].Options[j].ID]; ok {
					polls[i].Options[j].Votes = cnt
				}
			}
			polls[i].TotalVotes = total
		}
	}
	c.JSON(http.StatusOK, gin.H{"polls": polls})
}

func (h *PollHandler) SubmitVote(c *gin.Context) {
	slug := strings.TrimSpace(c.Param("slug"))
	if slug == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "poll slug is required"})
		return
	}

	var req models.VoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid vote payload"})
		return
	}

	voterKey := strings.TrimSpace(req.VoterKey)
	if !validVoterKeyRe.MatchString(voterKey) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "valid voterKey (8–128 alphanumeric, '-', '_' chars) is required"})
		return
	}

	if allowed, _ := h.hub.AllowVoteAttempt(c.Request.Context(), slug, c.ClientIP()+":"+voterKey, 12, time.Minute); !allowed {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many vote attempts, please wait a moment"})
		return
	}

	optionIDs := dedupStrings(req.OptionIDs)
	if len(optionIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "select at least one option"})
		return
	}

	if cached, err := h.hub.HasVoterKeyCached(c.Request.Context(), slug, voterKey); err == nil && cached {
		c.JSON(http.StatusConflict, gin.H{"error": "you have already voted on this poll"})
		return
	}

	updatedPoll, err := h.repo.RecordVote(c.Request.Context(), &models.Vote{
		Slug:      slug,
		VoterKey:  voterKey,
		OptionIDs: optionIDs,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "poll not found"})
		case errors.Is(err, store.ErrPollClosed):
			c.JSON(http.StatusForbidden, gin.H{"error": "this poll is closed or has expired"})
		case errors.Is(err, store.ErrInvalidOption):
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid option selection for this poll"})
		case errors.Is(err, store.ErrAlreadyVoted):
			c.JSON(http.StatusConflict, gin.H{"error": "you have already voted on this poll"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to record vote"})
		}
		return
	}

	labelByID := make(map[string]string, len(updatedPoll.Options))
	for _, opt := range updatedPoll.Options {
		labelByID[opt.ID] = opt.Text
	}
	chosenTexts := make([]string, 0, len(optionIDs))
	for _, oid := range optionIDs {
		if txt, ok := labelByID[oid]; ok {
			chosenTexts = append(chosenTexts, txt)
		}
	}
	votedLabel := strings.Join(chosenTexts, ", ")

	counts, total, err := h.hub.IncrementAndPublish(c.Request.Context(), updatedPoll, optionIDs, voterKey, votedLabel)
	if err == nil {
		for i := range updatedPoll.Options {
			if cnt, ok := counts[updatedPoll.Options[i].ID]; ok {
				updatedPoll.Options[i].Votes = cnt
			}
		}
		updatedPoll.TotalVotes = total
	}

	c.JSON(http.StatusOK, gin.H{
		"message":     "vote recorded",
		"poll":        updatedPoll,
		"votedOption": optionIDs,
	})
}

func (h *PollHandler) ToggleStatus(c *gin.Context) {
	slug := strings.TrimSpace(c.Param("slug"))
	uidHex, _ := c.Get(auth.ContextUserIDKey)
	ownerOID, err := bson.ObjectIDFromHex(uidHex.(string))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid session"})
		return
	}

	var req models.ToggleStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	if req.IsActive {
		if existing, gerr := h.repo.GetPollBySlug(c.Request.Context(), slug); gerr == nil && existing.ExpiresAt != nil && time.Now().UTC().After(*existing.ExpiresAt) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "cannot reopen an expired poll"})
			return
		}
	}

	updated, err := h.repo.SetPollActive(c.Request.Context(), slug, ownerOID, req.IsActive)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "poll not found"})
		case errors.Is(err, store.ErrUnauthorized):
			c.JSON(http.StatusForbidden, gin.H{"error": "only the poll creator can change poll status"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update poll"})
		}
		return
	}

	_ = h.hub.PublishStatusChange(c.Request.Context(), updated)
	c.JSON(http.StatusOK, updated)
}

func (h *PollHandler) DeletePoll(c *gin.Context) {
	slug := strings.TrimSpace(c.Param("slug"))
	uidHex, _ := c.Get(auth.ContextUserIDKey)
	ownerOID, err := bson.ObjectIDFromHex(uidHex.(string))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid session"})
		return
	}

	if err := h.repo.DeletePoll(c.Request.Context(), slug, ownerOID); err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "poll not found"})
		case errors.Is(err, store.ErrUnauthorized):
			c.JSON(http.StatusForbidden, gin.H{"error": "only the poll creator can delete this poll"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to delete poll"})
		}
		return
	}

	h.hub.DeletePollCache(c.Request.Context(), slug)
	c.JSON(http.StatusOK, gin.H{"message": "poll deleted"})
}

func (h *PollHandler) ExportCSV(c *gin.Context) {
	slug := strings.TrimSpace(c.Param("slug"))
	poll, err := h.repo.GetPollBySlug(c.Request.Context(), slug)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "poll not found"})
		return
	}
	if counts, total, err := h.hub.GetLiveCounts(c.Request.Context(), poll); err == nil {
		for i := range poll.Options {
			if cnt, ok := counts[poll.Options[i].ID]; ok {
				poll.Options[i].Votes = cnt
			}
		}
		poll.TotalVotes = total
	}

	c.Header("Content-Type", "text/csv")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"pulsepoll-%s.csv\"", slug))
	w := csv.NewWriter(c.Writer)
	_ = w.Write([]string{"Option ID", "Option Text", "Votes", "Share (%)"})
	for _, opt := range poll.Options {
		pct := 0.0
		if poll.TotalVotes > 0 {
			pct = (float64(opt.Votes) / float64(poll.TotalVotes)) * 100
		}
		_ = w.Write([]string{opt.ID, opt.Text, fmt.Sprintf("%d", opt.Votes), fmt.Sprintf("%.1f%%", pct)})
	}
	w.Flush()
}
