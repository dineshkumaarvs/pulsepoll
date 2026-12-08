package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/dineshkumaarvs/pulsepoll/backend/internal/config"
	"github.com/dineshkumaarvs/pulsepoll/backend/internal/models"
	"github.com/dineshkumaarvs/pulsepoll/backend/internal/realtime"
	"github.com/dineshkumaarvs/pulsepoll/backend/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
)

func setupTestServer(t *testing.T) (*httptest.Server, *miniredis.Miniredis, func()) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis failed: %v", err)
	}
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	hub := realtime.NewRedisHubWithClient(rdb)
	repo := store.NewMemoryStore()

	cfg := config.Config{
		Port:        "8080",
		JWTSecret:   "test-secret-minimum-sixteen-chars",
		CORSOrigins: []string{"*"},
	}
	r := NewRouter(cfg, repo, hub)
	ts := httptest.NewServer(r)

	cleanup := func() {
		ts.Close()
		_ = hub.Close()
		mr.Close()
	}
	return ts, mr, cleanup
}

func doJSON(t *testing.T, method, url, token string, body any) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode json: %v", err)
		}
	}
	req, err := http.NewRequest(method, url, &buf)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("http %s %s failed: %v", method, url, err)
	}
	return resp
}

func TestEndToEndPollingAuthValidationAndRedisWebSocket(t *testing.T) {
	ts, mr, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. Health endpoint
	hResp := doJSON(t, http.MethodGet, ts.URL+"/health", "", nil)
	if hResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 /health, got %d", hResp.StatusCode)
	}
	_ = hResp.Body.Close()

	// 2. Unauthenticated poll creation rejected
	unauthResp := doJSON(t, http.MethodPost, ts.URL+"/api/polls", "", map[string]any{
		"question": "Which stack is fastest?",
		"options":  []string{"Go", "Rust"},
	})
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated create, got %d", unauthResp.StatusCode)
	}
	_ = unauthResp.Body.Close()

	// 3. Signup owner & second user
	sResp := doJSON(t, http.MethodPost, ts.URL+"/api/auth/signup", "", map[string]any{
		"name":     "Dinesh Kumaar",
		"email":    "dinesh@example.com",
		"password": "password123",
	})
	if sResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 signup, got %d", sResp.StatusCode)
	}
	var ownerAuth models.AuthResponse
	_ = json.NewDecoder(sResp.Body).Decode(&ownerAuth)
	_ = sResp.Body.Close()

	s2Resp := doJSON(t, http.MethodPost, ts.URL+"/api/auth/signup", "", map[string]any{
		"name":     "Other User",
		"email":    "other@example.com",
		"password": "password123",
	})
	var otherAuth models.AuthResponse
	_ = json.NewDecoder(s2Resp.Body).Decode(&otherAuth)
	_ = s2Resp.Body.Close()

	// 4. Server-side validation checks
	badPoll := doJSON(t, http.MethodPost, ts.URL+"/api/polls", ownerAuth.Token, map[string]any{
		"question": "Hi",
		"options":  []string{"Go", "Go"},
	})
	if badPoll.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 validation error, got %d", badPoll.StatusCode)
	}
	_ = badPoll.Body.Close()

	// 5. Create valid poll -> verifies Redis Hash initialized
	cResp := doJSON(t, http.MethodPost, ts.URL+"/api/polls", ownerAuth.Token, map[string]any{
		"question":      "Preferred real-time backend architecture?",
		"options":       []string{"Go + Redis Pub/Sub", "Node + Socket.io", "Polling Every 5s"},
		"allowMultiple": false,
	})
	if cResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 create poll, got %d", cResp.StatusCode)
	}
	var created models.Poll
	_ = json.NewDecoder(cResp.Body).Decode(&created)
	_ = cResp.Body.Close()

	if !mr.Exists("poll:counts:" + created.Slug) {
		t.Fatalf("expected Redis hash poll:counts:%s to be seeded", created.Slug)
	}

	// 6. Connect TWO WebSocket watchers and verify snapshot + real-time vote push
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/polls/" + created.Slug + "/ws"
	ws1, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("ws1 connect failed: %v", err)
	}
	defer func() { _ = ws1.Close() }()

	ws2, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("ws2 connect failed: %v", err)
	}
	defer func() { _ = ws2.Close() }()

	var snap1 models.PollEvent
	if err := ws1.ReadJSON(&snap1); err != nil || snap1.Type != "snapshot" {
		t.Fatalf("expected ws1 snapshot, got type=%s err=%v", snap1.Type, err)
	}
	var snap2 models.PollEvent
	if err := ws2.ReadJSON(&snap2); err != nil || snap2.Type != "snapshot" {
		t.Fatalf("expected ws2 snapshot, got type=%s err=%v", snap2.Type, err)
	}

	waitForEvent := func(ws *websocket.Conn, expectType string) models.PollEvent {
		_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
		for {
			var ev models.PollEvent
			if err := ws.ReadJSON(&ev); err != nil {
				t.Fatalf("ws read error waiting for %s: %v", expectType, err)
			}
			if ev.Type == expectType {
				return ev
			}
		}
	}

	// Ensure viewer_count updates omit counts/totalVotes/isActive so they never overwrite active poll state.
	viewerEv := waitForEvent(ws1, "viewer_count")
	for viewerEv.ViewerCount < 2 {
		viewerEv = waitForEvent(ws1, "viewer_count")
	}
	if viewerEv.Counts != nil || viewerEv.TotalVotes != nil || viewerEv.IsActive != nil {
		t.Fatalf("viewer_count must omit poll state fields, got %+v", viewerEv)
	}

	// 7. Submit vote from Voter 1
	vResp := doJSON(t, http.MethodPost, ts.URL+"/api/polls/"+created.Slug+"/vote", "", map[string]any{
		"optionIds": []string{"opt_0"},
		"voterKey":  "voter-alpha-browser-1",
	})
	if vResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 vote, got %d", vResp.StatusCode)
	}
	_ = vResp.Body.Close()

	// Both WS watchers must receive vote_update with counts["opt_0"] == 1
	ev1 := waitForEvent(ws1, "vote_update")
	ev2 := waitForEvent(ws2, "vote_update")
	if ev1.Counts["opt_0"] != 1 || ev2.TotalVotes == nil || *ev2.TotalVotes != 1 || ev1.RecentVote == nil || ev1.RecentVote.OptionText == "" {
		t.Fatalf("unexpected ws live counts/feed: ev1=%+v ev2=%+v", ev1, ev2)
	}

	// Verify /api/polls/public discovers the live poll
	pubResp := doJSON(t, http.MethodGet, ts.URL+"/api/polls/public", "", nil)
	var pubData struct {
		Polls []models.Poll `json:"polls"`
	}
	_ = json.NewDecoder(pubResp.Body).Decode(&pubData)
	_ = pubResp.Body.Close()
	if pubResp.StatusCode != http.StatusOK || len(pubData.Polls) != 1 || pubData.Polls[0].Slug != created.Slug {
		t.Fatalf("expected poll %s on /api/polls/public, got %+v", created.Slug, pubData.Polls)
	}

	// 8. Duplicate vote from same voterKey blocked with 409 Conflict
	dupResp := doJSON(t, http.MethodPost, ts.URL+"/api/polls/"+created.Slug+"/vote", "", map[string]any{
		"optionIds": []string{"opt_1"},
		"voterKey":  "voter-alpha-browser-1",
	})
	if dupResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 duplicate vote rejection, got %d", dupResp.StatusCode)
	}
	_ = dupResp.Body.Close()

	// 9. Concurrent burst of 15 votes
	var wg sync.WaitGroup
	for i := 0; i < 15; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			r := doJSON(t, http.MethodPost, ts.URL+"/api/polls/"+created.Slug+"/vote", "", map[string]any{
				"optionIds": []string{fmt.Sprintf("opt_%d", idx%3)},
				"voterKey":  fmt.Sprintf("concurrent-voter-%02d", idx),
			})
			if r.StatusCode != http.StatusOK {
				t.Errorf("concurrent vote %d failed: %d", idx, r.StatusCode)
			}
			_ = r.Body.Close()
		}(i)
	}
	wg.Wait()

	getResp := doJSON(t, http.MethodGet, ts.URL+"/api/polls/"+created.Slug+"?voterKey=voter-alpha-browser-1", "", nil)
	var view models.PollView
	_ = json.NewDecoder(getResp.Body).Decode(&view)
	_ = getResp.Body.Close()
	if view.TotalVotes != 16 || !view.HasVoted {
		t.Fatalf("expected TotalVotes=16 and HasVoted=true, got total=%d hasVoted=%v", view.TotalVotes, view.HasVoted)
	}

	// 10. Non-owner forbidden from closing poll; owner can close and stream status
	forbidResp := doJSON(t, http.MethodPatch, ts.URL+"/api/polls/"+created.Slug+"/status", otherAuth.Token, map[string]any{"isActive": false})
	if forbidResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for non-owner close, got %d", forbidResp.StatusCode)
	}
	_ = forbidResp.Body.Close()

	closeResp := doJSON(t, http.MethodPatch, ts.URL+"/api/polls/"+created.Slug+"/status", ownerAuth.Token, map[string]any{"isActive": false})
	if closeResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 owner close, got %d", closeResp.StatusCode)
	}
	_ = closeResp.Body.Close()
	closedEv := waitForEvent(ws1, "poll_status")
	if closedEv.IsActive == nil || *closedEv.IsActive {
		t.Fatal("expected poll_status event with isActive=false")
	}

	// Vote on closed poll rejected
	closedVote := doJSON(t, http.MethodPost, ts.URL+"/api/polls/"+created.Slug+"/vote", "", map[string]any{
		"optionIds": []string{"opt_0"},
		"voterKey":  "late-voter-xyz",
	})
	if closedVote.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 voting on closed poll, got %d", closedVote.StatusCode)
	}
	_ = closedVote.Body.Close()

	// 11. CSV export endpoint returns live tallies
	csvResp := doJSON(t, http.MethodGet, ts.URL+"/api/polls/"+created.Slug+"/export.csv", "", nil)
	if csvResp.StatusCode != http.StatusOK || !strings.Contains(csvResp.Header.Get("Content-Type"), "text/csv") {
		t.Fatalf("expected 200 text/csv export, got %d %s", csvResp.StatusCode, csvResp.Header.Get("Content-Type"))
	}
	_ = csvResp.Body.Close()
}

func TestMultiChoiceVoteMyPollsAndOwnerDelete(t *testing.T) {
	ts, mr, cleanup := setupTestServer(t)
	defer cleanup()

	sResp := doJSON(t, http.MethodPost, ts.URL+"/api/auth/signup", "", map[string]any{
		"name":     "Creator Two",
		"email":    "creator2@example.com",
		"password": "password123",
	})
	var auth models.AuthResponse
	_ = json.NewDecoder(sResp.Body).Decode(&auth)
	_ = sResp.Body.Close()

	cResp := doJSON(t, http.MethodPost, ts.URL+"/api/polls", auth.Token, map[string]any{
		"question":      "Pick all tools you use daily",
		"options":       []string{"Go", "React", "Redis", "MongoDB"},
		"allowMultiple": true,
	})
	if cResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 multi-choice poll, got %d", cResp.StatusCode)
	}
	var poll models.Poll
	_ = json.NewDecoder(cResp.Body).Decode(&poll)
	_ = cResp.Body.Close()

	vResp := doJSON(t, http.MethodPost, ts.URL+"/api/polls/"+poll.Slug+"/vote", "", map[string]any{
		"optionIds": []string{"opt_0", "opt_2", "opt_3"},
		"voterKey":  "multi-voter-key-1",
	})
	if vResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 multi-choice vote, got %d", vResp.StatusCode)
	}
	_ = vResp.Body.Close()

	// ListMyPolls reflects updated Redis tally (total=1, opt_0=1, opt_2=1, opt_3=1)
	mResp := doJSON(t, http.MethodGet, ts.URL+"/api/polls/mine", auth.Token, nil)
	var mine struct {
		Polls []models.Poll `json:"polls"`
	}
	_ = json.NewDecoder(mResp.Body).Decode(&mine)
	_ = mResp.Body.Close()
	if len(mine.Polls) != 1 || mine.Polls[0].TotalVotes != 1 || mine.Polls[0].Options[2].Votes != 1 {
		t.Fatalf("unexpected /mine payload: %+v", mine.Polls)
	}

	// Owner deletes poll -> clears Redis & returns 404 thereafter
	dResp := doJSON(t, http.MethodDelete, ts.URL+"/api/polls/"+poll.Slug, auth.Token, nil)
	if dResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 owner delete, got %d", dResp.StatusCode)
	}
	_ = dResp.Body.Close()
	if mr.Exists("poll:counts:" + poll.Slug) {
		t.Fatal("expected Redis counters cleared after poll deletion")
	}

	afterResp := doJSON(t, http.MethodGet, ts.URL+"/api/polls/"+poll.Slug, "", nil)
	if afterResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 after delete, got %d", afterResp.StatusCode)
	}
	_ = afterResp.Body.Close()
}
