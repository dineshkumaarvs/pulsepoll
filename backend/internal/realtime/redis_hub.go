package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/dineshkumaarvs/pulsepoll/backend/internal/models"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
)

const (
	redisCountsPrefix   = "poll:counts:"
	redisVotedPrefix    = "poll:voted:"
	redisEventPrefix    = "poll:events:"
	redisFeedPrefix     = "poll:feed:"
	redisRatePrefix     = "poll:rate:"
	redisSeedLockPrefix = "poll:seedlock:"
	cacheTTL            = 24 * time.Hour
)

type roomSub struct {
	cancel context.CancelFunc
	ready  chan struct{}
}

// RedisHub drives real-time poll tallies (Redis Hash HINCRBY/HGETALL),
// fast duplicate-vote checks (Redis Set), and cross-instance WebSocket broadcasts (Redis Pub/Sub).
type RedisHub struct {
	rdb *redis.Client

	mu       sync.RWMutex
	rooms    map[string]map[*Client]struct{}
	roomSubs map[string]*roomSub
}

// Client wraps a single WebSocket connection subscribed to one poll slug.
type Client struct {
	slug string
	conn *websocket.Conn
	send chan []byte
	hub  *RedisHub
}

func NewRedisHub(redisURL string) (*RedisHub, error) {
	opt, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, fmt.Errorf("invalid REDIS_URL: %w", err)
	}
	client := redis.NewClient(opt)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("redis ping failed: %w", err)
	}
	return &RedisHub{
		rdb:      client,
		rooms:    make(map[string]map[*Client]struct{}),
		roomSubs: make(map[string]*roomSub),
	}, nil
}

// NewRedisHubWithClient supports injecting a pre-configured client (including miniredis in tests).
func NewRedisHubWithClient(client *redis.Client) *RedisHub {
	return &RedisHub{
		rdb:      client,
		rooms:    make(map[string]map[*Client]struct{}),
		roomSubs: make(map[string]*roomSub),
	}
}

func (h *RedisHub) Close() error {
	h.mu.Lock()
	for slug, sub := range h.roomSubs {
		sub.cancel()
		delete(h.roomSubs, slug)
	}
	h.mu.Unlock()
	return h.rdb.Close()
}

func (h *RedisHub) Ping(ctx context.Context) error {
	return h.rdb.Ping(ctx).Err()
}

// SeedCounts hydrates the Redis Hash from canonical MongoDB poll tallies on creation or cache miss.
func (h *RedisHub) SeedCounts(ctx context.Context, poll *models.Poll) error {
	key := redisCountsPrefix + poll.Slug
	fields := make(map[string]any, len(poll.Options)+1)
	for _, opt := range poll.Options {
		fields[opt.ID] = opt.Votes
	}
	fields["__total__"] = poll.TotalVotes

	pipe := h.rdb.Pipeline()
	pipe.HSet(ctx, key, fields)
	pipe.Expire(ctx, key, cacheTTL)
	_, err := pipe.Exec(ctx)
	return err
}

// GetLiveCounts retrieves current option counts and total votes from Redis, falling back to DB seed on miss.
func (h *RedisHub) GetLiveCounts(ctx context.Context, poll *models.Poll) (map[string]int64, int64, error) {
	key := redisCountsPrefix + poll.Slug
	raw, err := h.rdb.HGetAll(ctx, key).Result()
	if err != nil {
		return nil, 0, err
	}
	if len(raw) == 0 {
		if err := h.SeedCounts(ctx, poll); err != nil {
			return nil, 0, err
		}
		counts := make(map[string]int64, len(poll.Options))
		for _, opt := range poll.Options {
			counts[opt.ID] = opt.Votes
		}
		return counts, poll.TotalVotes, nil
	}

	counts := make(map[string]int64, len(poll.Options))
	for _, opt := range poll.Options {
		var val int64
		if s, ok := raw[opt.ID]; ok {
			_, _ = fmt.Sscan(s, &val)
		} else {
			val = opt.Votes
		}
		counts[opt.ID] = val
	}
	var total int64
	if s, ok := raw["__total__"]; ok {
		_, _ = fmt.Sscan(s, &total)
	} else {
		total = poll.TotalVotes
	}
	return counts, total, nil
}

// HasVoterKeyCached checks Redis Set before hitting MongoDB to short-circuit obvious duplicate votes.
func (h *RedisHub) HasVoterKeyCached(ctx context.Context, slug, voterKey string) (bool, error) {
	return h.rdb.SIsMember(ctx, redisVotedPrefix+slug, voterKey).Result()
}

// AllowVoteAttempt enforces Redis-backed fixed-window rate limiting per slug and client key.
func (h *RedisHub) AllowVoteAttempt(ctx context.Context, slug, clientKey string, limit int64, window time.Duration) (bool, error) {
	key := redisRatePrefix + slug + ":" + clientKey
	cnt, err := h.rdb.Incr(ctx, key).Result()
	if err != nil {
		return true, err
	}
	if cnt == 1 {
		_ = h.rdb.Expire(ctx, key, window).Err()
	}
	return cnt <= limit, nil
}

// RecordFeedItem pushes a live activity entry to Redis List (poll:feed:<slug>) capped at 8 items.
func (h *RedisHub) RecordFeedItem(ctx context.Context, slug, optionText string) *models.ActivityItem {
	item := models.ActivityItem{
		OptionText: optionText,
		Timestamp:  time.Now().UTC().Format(time.RFC3339),
	}
	if b, err := json.Marshal(item); err == nil {
		feedKey := redisFeedPrefix + slug
		pipe := h.rdb.Pipeline()
		pipe.LPush(ctx, feedKey, string(b))
		pipe.LTrim(ctx, feedKey, 0, 7)
		pipe.Expire(ctx, feedKey, cacheTTL)
		_, _ = pipe.Exec(ctx)
	}
	return &item
}

// GetRecentFeed reads the latest anonymized live vote feed entries from Redis List.
func (h *RedisHub) GetRecentFeed(ctx context.Context, slug string) []models.ActivityItem {
	raw, err := h.rdb.LRange(ctx, redisFeedPrefix+slug, 0, 7).Result()
	if err != nil || len(raw) == 0 {
		return nil
	}
	items := make([]models.ActivityItem, 0, len(raw))
	for _, s := range raw {
		var it models.ActivityItem
		if json.Unmarshal([]byte(s), &it) == nil {
			items = append(items, it)
		}
	}
	return items
}

// IncrementAndPublish atomically increments option counts in Redis Hash, marks voterKey,
// logs an activity item to Redis List, and publishes a PollEvent over Redis Pub/Sub.
func (h *RedisHub) IncrementAndPublish(ctx context.Context, poll *models.Poll, optionIDs []string, voterKey, votedLabel string) (map[string]int64, int64, error) {
	countKey := redisCountsPrefix + poll.Slug
	votedKey := redisVotedPrefix + poll.Slug
	lockKey := redisSeedLockPrefix + poll.Slug

	// Ensure hash exists before HINCRBY using a short NX lock so concurrent cache misses cannot clobber tallies.
	exists, err := h.rdb.Exists(ctx, countKey).Result()
	if err == nil && exists == 0 {
		locked, lockErr := h.rdb.SetNX(ctx, lockKey, "1", 5*time.Second).Result()
		if lockErr == nil && locked {
			defer func() { _ = h.rdb.Del(ctx, lockKey).Err() }()
			if seedErr := h.SeedCounts(ctx, poll); seedErr != nil {
				return nil, 0, seedErr
			}
			_ = h.rdb.SAdd(ctx, votedKey, voterKey).Err()
			_ = h.rdb.Expire(ctx, votedKey, cacheTTL).Err()
		} else {
			// Another goroutine won the seed lock; apply atomic increment once hash is present.
			time.Sleep(15 * time.Millisecond)
			if _, recheck := h.rdb.Exists(ctx, countKey).Result(); recheck == nil {
				pipe := h.rdb.Pipeline()
				for _, oid := range optionIDs {
					pipe.HIncrBy(ctx, countKey, oid, 1)
				}
				pipe.HIncrBy(ctx, countKey, "__total__", 1)
				pipe.Expire(ctx, countKey, cacheTTL)
				pipe.SAdd(ctx, votedKey, voterKey)
				pipe.Expire(ctx, votedKey, cacheTTL)
				_, _ = pipe.Exec(ctx)
			}
		}
	} else {
		pipe := h.rdb.Pipeline()
		for _, oid := range optionIDs {
			pipe.HIncrBy(ctx, countKey, oid, 1)
		}
		pipe.HIncrBy(ctx, countKey, "__total__", 1)
		pipe.Expire(ctx, countKey, cacheTTL)
		pipe.SAdd(ctx, votedKey, voterKey)
		pipe.Expire(ctx, votedKey, cacheTTL)
		if _, err := pipe.Exec(ctx); err != nil {
			return nil, 0, err
		}
	}

	counts, total, err := h.GetLiveCounts(ctx, poll)
	if err != nil {
		counts = make(map[string]int64, len(poll.Options))
		for _, o := range poll.Options {
			counts[o.ID] = o.Votes
		}
		total = poll.TotalVotes
	}

	var feedItem *models.ActivityItem
	if votedLabel != "" {
		feedItem = h.RecordFeedItem(ctx, poll.Slug, votedLabel)
	}

	if err := h.PublishEvent(ctx, models.PollEvent{
		Type:        "vote_update",
		Slug:        poll.Slug,
		Counts:      counts,
		TotalVotes:  models.Int64Ptr(total),
		IsActive:    models.BoolPtr(poll.IsActive),
		ViewerCount: h.ViewerCount(poll.Slug),
		RecentVote:  feedItem,
		Timestamp:   time.Now().UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return counts, total, err
	}
	return counts, total, nil
}

// PublishStatusChange broadcasts poll open/close updates via Redis Pub/Sub.
func (h *RedisHub) PublishStatusChange(ctx context.Context, poll *models.Poll) error {
	counts, total, err := h.GetLiveCounts(ctx, poll)
	if err != nil {
		counts = make(map[string]int64, len(poll.Options))
		for _, o := range poll.Options {
			counts[o.ID] = o.Votes
		}
		total = poll.TotalVotes
	}
	return h.PublishEvent(ctx, models.PollEvent{
		Type:        "poll_status",
		Slug:        poll.Slug,
		Counts:      counts,
		TotalVotes:  models.Int64Ptr(total),
		IsActive:    models.BoolPtr(poll.IsActive),
		ViewerCount: h.ViewerCount(poll.Slug),
		Timestamp:   time.Now().UTC().Format(time.RFC3339Nano),
	})
}

func (h *RedisHub) PublishEvent(ctx context.Context, ev models.PollEvent) error {
	payload, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	return h.rdb.Publish(ctx, redisEventPrefix+ev.Slug, string(payload)).Err()
}

// DeletePollCache cleans Redis keys when a creator deletes a poll.
func (h *RedisHub) DeletePollCache(ctx context.Context, slug string) {
	_ = h.rdb.Del(ctx, redisCountsPrefix+slug, redisVotedPrefix+slug, redisFeedPrefix+slug).Err()
}

// ViewerCount returns the active WebSocket connection count watching a poll room.
func (h *RedisHub) ViewerCount(slug string) int64 {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return int64(len(h.rooms[slug]))
}

// Register creates a WebSocket client and ensures a Redis Pub/Sub listener exists for its poll slug.
func (h *RedisHub) Register(slug string, conn *websocket.Conn) *Client {
	client := &Client{
		slug: slug,
		conn: conn,
		send: make(chan []byte, 64),
		hub:  h,
	}

	h.mu.Lock()
	room, ok := h.rooms[slug]
	if !ok {
		room = make(map[*Client]struct{})
		h.rooms[slug] = room
	}
	room[client] = struct{}{}

	sub, subExists := h.roomSubs[slug]
	if !subExists {
		subCtx, cancel := context.WithCancel(context.Background())
		sub = &roomSub{cancel: cancel, ready: make(chan struct{})}
		h.roomSubs[slug] = sub
		go h.listenRedisRoom(subCtx, slug, sub.ready)
	}
	readyCh := sub.ready
	h.mu.Unlock()

	go client.writePump()
	go client.readPump()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		select {
		case <-readyCh:
		case <-ctx.Done():
			return
		}
		_ = h.PublishEvent(ctx, models.PollEvent{
			Type:        "viewer_count",
			Slug:        slug,
			ViewerCount: h.ViewerCount(slug),
			Timestamp:   time.Now().UTC().Format(time.RFC3339Nano),
		})
	}()
	return client
}

func (h *RedisHub) unregister(c *Client) {
	var viewers int64
	h.mu.Lock()
	if room, ok := h.rooms[c.slug]; ok {
		if _, exists := room[c]; exists {
			delete(room, c)
			close(c.send)
		}
		viewers = int64(len(room))
		if len(room) == 0 {
			delete(h.rooms, c.slug)
			if sub, subOk := h.roomSubs[c.slug]; subOk {
				sub.cancel()
				delete(h.roomSubs, c.slug)
			}
		}
	}
	h.mu.Unlock()
	_ = c.conn.Close()

	if viewers > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = h.PublishEvent(ctx, models.PollEvent{
			Type:        "viewer_count",
			Slug:        c.slug,
			ViewerCount: viewers,
			Timestamp:   time.Now().UTC().Format(time.RFC3339Nano),
		})
	}
}

func (h *RedisHub) listenRedisRoom(ctx context.Context, slug string, ready chan struct{}) {
	pubsub := h.rdb.Subscribe(ctx, redisEventPrefix+slug)
	defer func() { _ = pubsub.Close() }()

	if _, err := pubsub.Receive(ctx); err != nil {
		close(ready)
		if ctx.Err() == nil {
			log.Printf("redis subscribe failed (%s): %v", slug, err)
		}
		return
	}

	ch := pubsub.Channel()
	close(ready)
	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			h.broadcastLocal(slug, []byte(msg.Payload))
		}
	}
}

func (h *RedisHub) broadcastLocal(slug string, payload []byte) {
	h.mu.RLock()
	room := h.rooms[slug]
	clients := make([]*Client, 0, len(room))
	for c := range room {
		clients = append(clients, c)
	}
	h.mu.RUnlock()

	for _, c := range clients {
		select {
		case c.send <- payload:
		default:
			go h.unregister(c)
		}
	}
}

func (c *Client) writePump() {
	ticker := time.NewTicker(25 * time.Second)
	defer func() {
		ticker.Stop()
		c.hub.unregister(c)
	}()

	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func (c *Client) readPump() {
	defer c.hub.unregister(c)
	c.conn.SetReadLimit(1024)
	_ = c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	})
	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			return
		}
	}
}
