package soldier

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// stubIssuer stands in for the Commander /auth/token endpoint. Each call
// increments a counter and returns a token whose value/expiry can be
// controlled per-test.
type stubIssuer struct {
	calls    atomic.Int32
	status   int
	ttl      time.Duration
	tokenFmt string // e.g. "tok-%d"; the counter is spliced in
}

func (s *stubIssuer) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		n := s.calls.Add(1)
		if s.status != 0 && s.status != http.StatusOK {
			http.Error(w, "reject", s.status)
			return
		}
		ttl := s.ttl
		if ttl == 0 {
			ttl = 30 * time.Second
		}
		body, _ := json.Marshal(tokenResponse{
			Token:     stubToken(s.tokenFmt, n),
			ExpiresAt: time.Now().Add(ttl),
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}
}

func stubToken(fmtStr string, n int32) string {
	if fmtStr == "" {
		fmtStr = "tok-%d"
	}
	// tiny inline sprintf to avoid pulling fmt into the test helper
	// call site (readability only).
	buf := []byte(fmtStr)
	for i := 0; i < len(buf)-1; i++ {
		if buf[i] == '%' && buf[i+1] == 'd' {
			return string(buf[:i]) + itoa(n) + string(buf[i+2:])
		}
	}
	return fmtStr
}

func itoa(n int32) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func newTM(url, secret string) *TokenManager {
	return &TokenManager{
		CommanderURL:    url,
		SoldierID:       "soldier-test",
		BootstrapSecret: secret,
		HTTP:            &http.Client{Timeout: 2 * time.Second},
		Log:             slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func TestTokenManagerBootstrap(t *testing.T) {
	// Happy path: Start hits the fake issuer, stores a token, and Get()
	// returns exactly what the server issued.
	stub := &stubIssuer{ttl: 30 * time.Second}
	srv := httptest.NewServer(stub.handler())
	defer srv.Close()

	tm := newTM(srv.URL, "any")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := tm.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if got := tm.Get(); got != "tok-1" {
		t.Errorf("Get() = %q, want %q", got, "tok-1")
	}
	if stub.calls.Load() != 1 {
		t.Errorf("issuer calls = %d, want 1", stub.calls.Load())
	}
}

func TestTokenManagerStartFailsOnRejection(t *testing.T) {
	// If the Commander persistently returns 401, Start should eventually
	// give up. We use a very short client timeout and depend on Start's
	// context cancellation to bound the test — Start's retry loop is
	// bounded by attempts (30) and backoff, so we cancel after a beat.
	stub := &stubIssuer{status: http.StatusUnauthorized}
	srv := httptest.NewServer(stub.handler())
	defer srv.Close()

	tm := newTM(srv.URL, "wrong")

	// Cancel the context quickly — Start observes ctx.Done() between
	// retries and returns ctx.Err().
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	err := tm.Start(ctx)
	if err == nil {
		t.Fatal("Start returned nil error despite 401 responses")
	}
	// Any error is fine; the point is Start didn't succeed. Log for
	// visibility.
	t.Logf("Start returned expected error: %v", err)
	if tm.Get() != "" {
		t.Errorf("Get() = %q, want empty string on failed bootstrap", tm.Get())
	}
}

func TestTokenManagerRotates(t *testing.T) {
	// Set a very short TTL so the refresh loop fires before the test
	// deadline. The loop waits max(TTL*0.6, 2s) — so with TTL=3s the
	// wait floor of 2s dominates.
	stub := &stubIssuer{ttl: 3 * time.Second}
	srv := httptest.NewServer(stub.handler())
	defer srv.Close()

	tm := newTM(srv.URL, "any")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := tm.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	first := tm.Get()

	// Wait long enough for at least one rotation cycle (2s floor + jitter).
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if tm.Get() != first {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	if tm.Get() == first {
		t.Fatalf("token did not rotate within deadline; still %q after 4s", first)
	}
	if stub.calls.Load() < 2 {
		t.Errorf("issuer calls = %d, want ≥2 (initial + at least one rotation)", stub.calls.Load())
	}
}

func TestTokenManagerConcurrentGet(t *testing.T) {
	// Get() is called from every worker goroutine at publish time. Under
	// -race this test surfaces any missing locking in the Get/refresh
	// path.
	stub := &stubIssuer{ttl: 3 * time.Second}
	srv := httptest.NewServer(stub.handler())
	defer srv.Close()

	tm := newTM(srv.URL, "any")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := tm.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// Spin 50 readers that call Get() in a tight loop for 3.5s (long
	// enough for at least one rotation to interleave with reads). Use a
	// context-with-cancel rather than time.After: context.Done()'s
	// channel closes on cancel, which delivers to every waiting reader,
	// whereas time.After's channel only delivers to one — the rest would
	// spin forever.
	readCtx, readCancel := context.WithTimeout(context.Background(), 3500*time.Millisecond)
	defer readCancel()

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-readCtx.Done():
					return
				default:
					_ = tm.Get()
				}
			}
		}()
	}
	wg.Wait()
	// If we got here without -race complaining, the test passes.
}
