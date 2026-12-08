package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/dineshkumaarvs/pulsepoll/backend/internal/models"
	"github.com/dineshkumaarvs/pulsepoll/backend/internal/realtime"
	"github.com/dineshkumaarvs/pulsepoll/backend/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

type WSHandler struct {
	repo     store.Repository
	hub      *realtime.RedisHub
	upgrader websocket.Upgrader
}

func NewWSHandler(repo store.Repository, hub *realtime.RedisHub, allowedOrigins []string) *WSHandler {
	return &WSHandler{
		repo: repo,
		hub:  hub,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 1024,
			CheckOrigin: func(r *http.Request) bool {
				origin := strings.TrimSpace(r.Header.Get("Origin"))
				if origin == "" || len(allowedOrigins) == 0 {
					return true
				}
				for _, allowed := range allowedOrigins {
					if allowed == "*" || strings.EqualFold(allowed, origin) {
						return true
					}
				}
				return false
			},
		},
	}
}

// StreamPoll upgrades to WebSocket, sends current live counts immediately from Redis,
// and streams subsequent Redis Pub/Sub vote_update / poll_status events.
func (h *WSHandler) StreamPoll(c *gin.Context) {
	slug := strings.TrimSpace(c.Param("slug"))
	poll, err := h.repo.GetPollBySlug(c.Request.Context(), slug)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "poll not found"})
		return
	}

	conn, err := h.upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}

	counts, total, err := h.hub.GetLiveCounts(c.Request.Context(), poll)
	if err != nil {
		counts = make(map[string]int64, len(poll.Options))
		for _, o := range poll.Options {
			counts[o.ID] = o.Votes
		}
		total = poll.TotalVotes
	}

	active := poll.IsActive && (poll.ExpiresAt == nil || time.Now().UTC().Before(*poll.ExpiresAt))
	snapshot := models.PollEvent{
		Type:        "snapshot",
		Slug:        slug,
		Counts:      counts,
		TotalVotes:  models.Int64Ptr(total),
		IsActive:    models.BoolPtr(active),
		ViewerCount: h.hub.ViewerCount(slug) + 1,
		Feed:        h.hub.GetRecentFeed(c.Request.Context(), slug),
		Timestamp:   time.Now().UTC().Format(time.RFC3339Nano),
	}
	if payload, err := json.Marshal(snapshot); err == nil {
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_ = conn.WriteMessage(websocket.TextMessage, payload)
	}

	h.hub.Register(slug, conn)
}
