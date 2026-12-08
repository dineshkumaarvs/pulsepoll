package server

import (
	"context"
	"net/http"
	"time"

	"github.com/dineshkumaarvs/pulsepoll/backend/internal/auth"
	"github.com/dineshkumaarvs/pulsepoll/backend/internal/config"
	"github.com/dineshkumaarvs/pulsepoll/backend/internal/handlers"
	"github.com/dineshkumaarvs/pulsepoll/backend/internal/realtime"
	"github.com/dineshkumaarvs/pulsepoll/backend/internal/store"
	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

func SecurityMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
		if c.Request.Body != nil {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		}
		c.Next()
	}
}

func NewRouter(cfg config.Config, repo store.Repository, hub *realtime.RedisHub) *gin.Engine {
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery(), SecurityMiddleware())

	r.Use(cors.New(cors.Config{
		AllowOrigins:  cfg.CORSOrigins,
		AllowMethods:  []string{"GET", "POST", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:  []string{"Origin", "Content-Type", "Authorization", "X-Voter-Key"},
		ExposeHeaders: []string{"Content-Length", "Content-Disposition"},
		MaxAge:        12 * time.Hour,
	}))

	authHandler := handlers.NewAuthHandler(repo, cfg.JWTSecret)
	pollHandler := handlers.NewPollHandler(repo, hub)
	wsHandler := handlers.NewWSHandler(repo, hub, cfg.CORSOrigins)

	r.GET("/health", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()

		mongoErr := repo.Ping(ctx)
		redisErr := hub.Ping(ctx)
		if mongoErr != nil || redisErr != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"status": "degraded",
				"mongo":  errStatus(mongoErr),
				"redis":  errStatus(redisErr),
			})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"status": "ok",
			"mongo":  "connected",
			"redis":  "connected",
		})
	})

	api := r.Group("/api")
	{
		authGrp := api.Group("/auth")
		{
			authGrp.POST("/signup", authHandler.Signup)
			authGrp.POST("/login", authHandler.Login)
			authGrp.GET("/me", auth.RequireAuth(cfg.JWTSecret), authHandler.Me)
		}

		polls := api.Group("/polls")
		{
			polls.POST("", auth.RequireAuth(cfg.JWTSecret), pollHandler.CreatePoll)
			polls.GET("/public", pollHandler.ListPublicPolls)
			polls.GET("/mine", auth.RequireAuth(cfg.JWTSecret), pollHandler.ListMyPolls)
			polls.GET("/:slug", auth.OptionalAuth(cfg.JWTSecret), pollHandler.GetPoll)
			polls.POST("/:slug/vote", pollHandler.SubmitVote)
			polls.PATCH("/:slug/status", auth.RequireAuth(cfg.JWTSecret), pollHandler.ToggleStatus)
			polls.DELETE("/:slug", auth.RequireAuth(cfg.JWTSecret), pollHandler.DeletePoll)
			polls.GET("/:slug/export.csv", pollHandler.ExportCSV)
			polls.GET("/:slug/ws", wsHandler.StreamPoll)
		}
	}

	return r
}

func errStatus(err error) string {
	if err == nil {
		return "connected"
	}
	return "error"
}
