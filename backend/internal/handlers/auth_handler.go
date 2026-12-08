package handlers

import (
	"errors"
	"net/http"
	"net/mail"
	"strings"

	"github.com/dineshkumaarvs/pulsepoll/backend/internal/auth"
	"github.com/dineshkumaarvs/pulsepoll/backend/internal/models"
	"github.com/dineshkumaarvs/pulsepoll/backend/internal/store"
	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type AuthHandler struct {
	repo      store.Repository
	jwtSecret string
}

func NewAuthHandler(repo store.Repository, jwtSecret string) *AuthHandler {
	return &AuthHandler{repo: repo, jwtSecret: jwtSecret}
}

func (h *AuthHandler) Signup(c *gin.Context) {
	var req models.SignupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	name := strings.TrimSpace(req.Name)
	email := strings.ToLower(strings.TrimSpace(req.Email))
	pass := req.Password

	if len(name) < 2 || len(name) > 60 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name must be between 2 and 60 characters"})
		return
	}
	if _, err := mail.ParseAddress(email); err != nil || len(email) > 120 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "valid email address is required"})
		return
	}
	if len(pass) < 6 || len(pass) > 72 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "password must be 6–72 characters"})
		return
	}

	hash, err := auth.HashPassword(pass)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to secure password"})
		return
	}

	user := &models.User{
		Name:         name,
		Email:        email,
		PasswordHash: hash,
	}
	if err := h.repo.CreateUser(c.Request.Context(), user); err != nil {
		if errors.Is(err, store.ErrDuplicateKey) {
			c.JSON(http.StatusConflict, gin.H{"error": "an account with this email already exists"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not create user"})
		return
	}

	tok, err := auth.GenerateToken(h.jwtSecret, user.ID.Hex(), user.Name, user.Email)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not generate session token"})
		return
	}
	c.JSON(http.StatusCreated, models.AuthResponse{Token: tok, User: *user})
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req models.LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || req.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "email and password are required"})
		return
	}

	user, err := h.repo.GetUserByEmail(c.Request.Context(), email)
	if err != nil || !auth.CheckPassword(req.Password, user.PasswordHash) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid email or password"})
		return
	}

	tok, err := auth.GenerateToken(h.jwtSecret, user.ID.Hex(), user.Name, user.Email)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not generate session token"})
		return
	}
	c.JSON(http.StatusOK, models.AuthResponse{Token: tok, User: *user})
}

func (h *AuthHandler) Me(c *gin.Context) {
	uidStr, _ := c.Get(auth.ContextUserIDKey)
	oid, err := bson.ObjectIDFromHex(uidStr.(string))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid user session"})
		return
	}
	user, err := h.repo.GetUserByID(c.Request.Context(), oid)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "account not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"user": user})
}
