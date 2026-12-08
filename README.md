# PulsePoll — Real-Time Live Polling Tool

A full-stack live polling application built with **React**, **Go (Gin)**, **MongoDB**, and **Redis**. Creators sign up/log in to launch polls, share a short URL or QR code, and watch audience votes stream live across all connected browsers with zero page refreshes.

## Live Deployment

- **Live Web App:** https://pulsepoll-web.onrender.com
- **API Health Check:** https://pulsepoll-api-5uv1.onrender.com/health (`{"mongo":"connected","redis":"connected","status":"ok"}`)
- **Cloud Stack:** Render Static SPA (`frontend/dist`), Render Docker Go (`Gin`) Web Service, Render Managed Valkey/Redis, and MongoDB Atlas (`M0`).

> Note: The backend runs on Render's free tier, so the very first request after 15 minutes of inactivity may take ~30–50s to wake the container before streaming instantaneously.

## Architecture Overview

```text
  +--------------------+        HTTPS REST + WSS         +-----------------------+
  |   React Frontend   | <=============================> |   Go (Gin) Backend    |
  | (Vite + TypeScript)|                                 |  REST + WS Upgrader   |
  +--------------------+                                 +-----------+-----------+
                                                                     |
                                         +---------------------------+---------------------------+
                                         |                                                       |
                                         v                                                       v
                           +---------------------------+                           +---------------------------+
                           |         MongoDB           |                           |           Redis           |
                           | Canonical Polls, Users,   |                           | - Hash: poll:counts:<slug>|
                           | & Unique Voter Deduplication|                         | - Set:  poll:voted:<slug> |
                           | Index (pollId, voterKey)  |                           | - Pub/Sub: poll:events:*  |
                           +---------------------------+                           +---------------------------+
```

### Why Every Layer Does Real Work
- **Frontend (`/frontend` — React + TypeScript + Vite):**
  - Token-protected poll creation & management dashboard, live poll viewing room (`/p/:slug`), persistent `voterKey`, scannable QR sharing, animated result bars, CSV export, and automatic WebSocket reconnection with exponential backoff.
- **Backend (`/backend` — Go + Gin):**
  - Clean separation across `cmd/server`, `internal/config`, `internal/models`, `internal/auth`, `internal/store`, `internal/realtime`, and `internal/handlers`.
  - Strict server-side validation for signup/login, poll questions/options, option ownership (`allowMultiple`), closed/expired poll guards, and creator authorization (`ownerId` check).
  - Basic JWT + `bcrypt` authentication protecting poll creation, status toggling, and deletion.
- **Database (MongoDB):**
  - Persists `users`, `polls`, and `votes` collections with unique indexes on `users.email`, `polls.slug`, and a compound unique index `(pollId, voterKey)` on `votes` so duplicate votes fail atomically at the database level even under concurrent bursts.
- **Realtime (Redis):**
  - **Atomic Counters (`poll:counts:<slug>` Hash):** `HINCRBY` updates option tallies and `__total__` on every vote; `HGETALL` serves live snapshots with cache-aside hydration from MongoDB on miss (`SetNX` lock).
  - **Fast-Path Voter Check (`poll:voted:<slug>` Set) & Rate Guard (`poll:rate:<slug>`):** Short-circuits repeat votes before DB writes and rate-limits rapid vote floods (`INCR` + `EXPIRE`).
  - **Live Vote Activity Feed (`poll:feed:<slug>` List):** Capped Redis List (`LPUSH`/`LTRIM`) preserves recent anonymized votes for live audience feeds.
  - **Pub/Sub Event Bus (`poll:events:<slug>`):** Every vote and creator open/close action publishes a typed JSON event (`vote_update`, `poll_status`, `viewer_count`) subscribed lazily by the Go WebSocket room hub, enabling horizontal scaling without losing live broadcasts.

## Project Structure

```text
pulsepoll/
├── backend/
│   ├── cmd/server/main.go          # Entrypoint & graceful shutdown
│   ├── internal/
│   │   ├── auth/                   # bcrypt + JWT helpers & Gin middleware
│   │   ├── config/                 # Environment validation
│   │   ├── handlers/               # Auth, Poll CRUD/Vote, and WebSocket handlers
│   │   ├── models/                 # Domain structs & request/event payloads
│   │   ├── realtime/               # Redis Hash/Set + Pub/Sub + WS Room Hub
│   │   ├── server/                 # Gin router + automated integration tests
│   │   └── store/                  # Repository interface, MongoDB store, test store
│   ├── Dockerfile
│   └── go.mod
├── frontend/
│   ├── public/_redirects           # SPA fallback for static deployments
│   ├── src/
│   │   ├── components/             # Navbar
│   │   ├── hooks/                  # AuthProvider context
│   │   ├── lib/                    # API client & WebSocket URL helper
│   │   └── pages/                  # Home, Auth, CreatePoll, Live PollRoom
│   ├── package.json
│   └── vercel.json
├── render.yaml                     # Render blueprint (Go API + Redis + Static Web)
└── README.md
```

## API Endpoints

| Method | Endpoint | Auth | Description |
|---|---|---|---|
| `GET` | `/health` | Public | Verifies live MongoDB and Redis connectivity |
| `POST` | `/api/auth/signup` | Public | Registers creator and returns JWT |
| `POST` | `/api/auth/login` | Public | Authenticates creator and returns JWT |
| `GET` | `/api/auth/me` | Bearer | Returns active user profile |
| `POST` | `/api/polls` | Bearer | Validates & creates poll + seeds Redis counters |
| `GET` | `/api/polls/public` | Public | Lists discoverable public polls with live tallies |
| `GET` | `/api/polls/mine` | Bearer | Lists polls created by caller |
| `GET` | `/api/polls/:slug` | Optional | Fetches poll state, live Redis tallies & viewer count |
| `POST` | `/api/polls/:slug/vote` | Public | Validates vote, enforces uniqueness, increments Redis & publishes Pub/Sub |
| `PATCH` | `/api/polls/:slug/status` | Bearer (Owner) | Opens/closes poll and broadcasts status live |
| `DELETE` | `/api/polls/:slug` | Bearer (Owner) | Deletes poll & cleans Redis cache |
| `GET` | `/api/polls/:slug/export.csv` | Public | Exports poll results as CSV |
| `GET` | `/api/polls/:slug/ws` | Public | Upgrades to WebSocket, sends snapshot, streams Redis Pub/Sub events |

## Local Development

### 1. Start MongoDB & Redis
Run local MongoDB (`mongodb://localhost:27017`) and Redis (`redis://localhost:6379/0`), or provide managed Atlas / Upstash / Render URLs.

### 2. Run Backend (Go)
```bash
cd backend
cp .env.example .env
go run ./cmd/server
```

### 3. Run Frontend (React)
```bash
cd frontend
cp .env.example .env
npm install
npm run dev
```

### 4. Run Automated Tests
```bash
cd backend
go test -v ./...
```
Tests verify JWT/bcrypt security, server-side input validation, unauthorized request blocking, duplicate-vote conflict rejection (`409`), concurrent vote accuracy, live Redis Hash + Pub/Sub updates, and multi-client WebSocket streaming.
