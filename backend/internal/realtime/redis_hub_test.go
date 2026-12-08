package realtime

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/dineshkumaarvs/pulsepoll/backend/internal/models"
	"github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestRedisHubCacheMissHydrationAndIncrement(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis failed: %v", err)
	}
	defer mr.Close()

	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	hub := NewRedisHubWithClient(rdb)
	defer func() { _ = hub.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	poll := &models.Poll{
		ID:       bson.NewObjectID(),
		Slug:     "hydr1234",
		Question: "Test hydration?",
		IsActive: true,
		TotalVotes: 5,
		Options: []models.PollOption{
			{ID: "opt_0", Text: "Yes", Votes: 3},
			{ID: "opt_1", Text: "No", Votes: 2},
		},
	}

	// Cache miss should hydrate from poll DB counts
	counts, total, err := hub.GetLiveCounts(ctx, poll)
	if err != nil {
		t.Fatalf("GetLiveCounts failed: %v", err)
	}
	if counts["opt_0"] != 3 || counts["opt_1"] != 2 || total != 5 {
		t.Fatalf("unexpected hydrated counts=%v total=%d", counts, total)
	}

	// Simulate Redis flush before next vote, with updated post-DB poll object
	mr.FlushAll()
	poll.TotalVotes = 6
	poll.Options[0].Votes = 4

	counts2, total2, err := hub.IncrementAndPublish(ctx, poll, []string{"opt_0"}, "voter-hydrate-1", "Yes")
	if err != nil {
		t.Fatalf("IncrementAndPublish after cache miss failed: %v", err)
	}
	if counts2["opt_0"] != 4 || total2 != 6 {
		t.Fatalf("expected post-miss sync opt_0=4 total=6, got %v %d", counts2, total2)
	}
	feed := hub.GetRecentFeed(ctx, poll.Slug)
	if len(feed) != 1 || feed[0].OptionText != "Yes" {
		t.Fatalf("expected Redis recent feed to contain Yes, got %+v", feed)
	}

	voted, err := hub.HasVoterKeyCached(ctx, poll.Slug, "voter-hydrate-1")
	if err != nil || !voted {
		t.Fatalf("expected voter-hydrate-1 cached in Redis set, err=%v", err)
	}

	hub.DeletePollCache(ctx, poll.Slug)
	if mr.Exists("poll:counts:"+poll.Slug) || mr.Exists("poll:voted:"+poll.Slug) {
		t.Fatal("expected Redis keys deleted on poll removal")
	}
}

func TestRedisRateLimitWindow(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis failed: %v", err)
	}
	defer mr.Close()

	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	hub := NewRedisHubWithClient(rdb)
	defer func() { _ = hub.Close() }()

	ctx := context.Background()
	for i := 0; i < 3; i++ {
		ok, err := hub.AllowVoteAttempt(ctx, "slug1234", "ip1:voter1", 3, time.Minute)
		if err != nil || !ok {
			t.Fatalf("attempt %d should be allowed, ok=%v err=%v", i+1, ok, err)
		}
	}
	blocked, err := hub.AllowVoteAttempt(ctx, "slug1234", "ip1:voter1", 3, time.Minute)
	if err != nil || blocked {
		t.Fatalf("4th attempt should be rate-limited, blocked=%v err=%v", blocked, err)
	}
}
