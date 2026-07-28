package commander

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mission-control/internal/auth"
)

func newTestIssuer() *Issuer {
	return &Issuer{
		Secret:          "test-jwt-secret",
		BootstrapSecret: "test-bootstrap-secret",
		TTL:             30 * time.Second,
		// io.Discard keeps the test output clean of the warn-level log
		// lines the issuer emits on rejection.
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func TestIssuerHandler(t *testing.T) {
	tests := []struct {
		name           string
		body           string
		wantStatus     int
		wantValidToken bool // when true, decode the response and verify the JWT
	}{
		{
			name:           "happy path returns 200 with a token that Verify accepts",
			body:           `{"soldier_id":"soldier-1","bootstrap_secret":"test-bootstrap-secret"}`,
			wantStatus:     http.StatusOK,
			wantValidToken: true,
		},
		{
			name:       "wrong bootstrap_secret returns 401",
			body:       `{"soldier_id":"soldier-1","bootstrap_secret":"WRONG"}`,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "empty soldier_id returns 400",
			body:       `{"soldier_id":"","bootstrap_secret":"test-bootstrap-secret"}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "missing soldier_id returns 400",
			body:       `{"bootstrap_secret":"test-bootstrap-secret"}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "malformed JSON returns 400",
			body:       `{"soldier_id":`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "empty body returns 400",
			body:       ``,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "bootstrap_secret empty (and required) returns 401 (constant-time compare against non-empty server secret)",
			body:       `{"soldier_id":"soldier-1","bootstrap_secret":""}`,
			wantStatus: http.StatusUnauthorized,
		},
	}

	issuer := newTestIssuer()
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/auth/token", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rr := httptest.NewRecorder()

			issuer.Handler(rr, req)

			if rr.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d — body: %s", rr.Code, tc.wantStatus, rr.Body.String())
			}
			if !tc.wantValidToken {
				return
			}

			var resp tokenResponse
			if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if resp.Token == "" {
				t.Fatal("response.token is empty")
			}
			if !resp.ExpiresAt.After(time.Now()) {
				t.Fatalf("expires_at %v is not in the future", resp.ExpiresAt)
			}

			// Sanity check: the returned token is a real JWT signed with
			// the issuer's secret and carries the requested subject.
			claims, err := auth.Verify(issuer.Secret, resp.Token)
			if err != nil {
				t.Fatalf("Verify(issued token): %v", err)
			}
			if claims.Subject != "soldier-1" {
				t.Errorf("Subject = %q, want %q", claims.Subject, "soldier-1")
			}
		})
	}
}
