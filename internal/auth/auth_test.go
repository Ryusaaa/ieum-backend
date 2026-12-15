package auth

import (
	"testing"
	"time"
)

func TestPasswordHashingAndVerification(t *testing.T) {
	hash, err := HashPassword("strongpass123")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	if !VerifyPassword("strongpass123", hash) {
		t.Fatal("expected password to verify")
	}
	if VerifyPassword("wrongpass123", hash) {
		t.Fatal("expected wrong password to fail verification")
	}
}

func TestJWTSignAndVerify(t *testing.T) {
	now := time.Unix(1700000000, 0)
	secret := "test-secret"
	token, err := SignAccessToken("user-123", secret, 15*time.Minute, now)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	claims, err := VerifyAccessToken(token, secret, now.Add(5*time.Minute))
	if err != nil {
		t.Fatalf("verify valid token: %v", err)
	}
	if claims.Sub != "user-123" {
		t.Fatalf("sub = %q, want user-123", claims.Sub)
	}
	if _, err := VerifyAccessToken(token, secret, now.Add(16*time.Minute)); err == nil {
		t.Fatal("expected expired token to fail")
	}
}
