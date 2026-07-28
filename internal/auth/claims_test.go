package auth

import (
	"strings"
	"testing"
	"time"
)

const testSecret = "unit-test-secret"

func TestSignAndVerifyRoundTrip(t *testing.T) {
	tok, exp, err := Sign(testSecret, "soldier-1", 30*time.Second)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if tok == "" {
		t.Fatal("Sign returned empty token")
	}
	if exp.Before(time.Now()) {
		t.Fatalf("expiry %v already in the past", exp)
	}

	claims, err := Verify(testSecret, tok)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if claims.Subject != "soldier-1" {
		t.Errorf("Subject = %q, want %q", claims.Subject, "soldier-1")
	}
}

func TestVerifyRejectsBadSignature(t *testing.T) {
	tok, _, err := Sign(testSecret, "soldier-1", 30*time.Second)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}

	if _, err := Verify("different-secret", tok); err == nil {
		t.Fatal("Verify accepted a token signed with a different secret")
	}
}

func TestVerifyRejectsTamperedPayload(t *testing.T) {
	tok, _, err := Sign(testSecret, "soldier-1", 30*time.Second)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("expected 3-part JWT, got %d parts", len(parts))
	}
	// Flip a byte in the payload segment. The signature no longer matches.
	tampered := parts[0] + "." + parts[1] + "x" + "." + parts[2]

	if _, err := Verify(testSecret, tampered); err == nil {
		t.Fatal("Verify accepted a tampered token")
	}
}

func TestVerifyRejectsExpiredToken(t *testing.T) {
	// TTL of -10s => exp is well past even the 2s leeway.
	tok, _, err := Sign(testSecret, "soldier-1", -10*time.Second)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if _, err := Verify(testSecret, tok); err == nil {
		t.Fatal("Verify accepted a token past leeway")
	}
}

func TestVerifyAcceptsWithinLeeway(t *testing.T) {
	// TTL of -1s: expired 1s ago, well inside the 2s leeway.
	tok, _, err := Sign(testSecret, "soldier-1", -1*time.Second)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if _, err := Verify(testSecret, tok); err != nil {
		t.Fatalf("Verify rejected token within leeway: %v", err)
	}
}

func TestVerifyRejectsEmptyToken(t *testing.T) {
	if _, err := Verify(testSecret, ""); err == nil {
		t.Fatal("Verify accepted an empty token string")
	}
}
