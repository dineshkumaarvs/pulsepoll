package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/joho/godotenv"
)

// Config holds validated runtime configuration for the PulsePoll API server.
type Config struct {
	Port        string
	MongoURI    string
	MongoDB     string
	RedisURL    string
	JWTSecret   string
	CORSOrigins []string
}

// Load reads environment variables (and optional .env in local dev) and validates required settings.
func Load() (Config, error) {
	_ = godotenv.Load()

	port := getEnv("PORT", "8080")
	mongoURI := strings.TrimSpace(os.Getenv("MONGO_URI"))
	mongoDB := getEnv("MONGO_DB", "pulsepoll")
	redisURL := strings.TrimSpace(os.Getenv("REDIS_URL"))
	jwtSecret := strings.TrimSpace(os.Getenv("JWT_SECRET"))
	corsRaw := getEnv("CORS_ORIGIN", "http://localhost:5173")

	if mongoURI == "" {
		return Config{}, fmt.Errorf("MONGO_URI is required")
	}
	if redisURL == "" {
		return Config{}, fmt.Errorf("REDIS_URL is required")
	}
	if len(jwtSecret) < 16 {
		return Config{}, fmt.Errorf("JWT_SECRET must be at least 16 characters")
	}

	var origins []string
	for _, part := range strings.Split(corsRaw, ",") {
		if trimmed := strings.TrimRight(strings.TrimSpace(part), "/"); trimmed != "" {
			origins = append(origins, trimmed)
		}
	}

	return Config{
		Port:        port,
		MongoURI:    mongoURI,
		MongoDB:     mongoDB,
		RedisURL:    redisURL,
		JWTSecret:   jwtSecret,
		CORSOrigins: origins,
	}, nil
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
