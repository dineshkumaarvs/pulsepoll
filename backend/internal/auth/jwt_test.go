package auth

import "testing"

func TestPasswordAndTokenLifecycle(t *testing.T) {
	hash, err := HashPassword("strongpass123")
	if err != nil {
		t.Fatalf("HashPassword error: %v", err)
	}
	if !CheckPassword("strongpass123", hash) {
		t.Fatal("expected CheckPassword to pass for valid password")
	}
	if CheckPassword("wrongpass", hash) {
		t.Fatal("expected CheckPassword to fail for wrong password")
	}

	secret := "unit-test-secret-key-min-16-chars"
	tok, err := GenerateToken(secret, "65f1a2b3c4d5e6f7a8b9c0d1", "Dinesh", "dinesh@example.com")
	if err != nil {
		t.Fatalf("GenerateToken error: %v", err)
	}
	claims, err := ParseToken(secret, tok)
	if err != nil {
		t.Fatalf("ParseToken error: %v", err)
	}
	if claims.UserID != "65f1a2b3c4d5e6f7a8b9c0d1" || claims.Email != "dinesh@example.com" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	if _, err := ParseToken("different-secret-key-min-16-chars", tok); err == nil {
		t.Fatal("expected tampered secret verification to fail")
	}
}
