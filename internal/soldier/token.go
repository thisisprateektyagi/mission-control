package soldier

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

type TokenManager struct {
	CommanderURL    string
	SoldierID       string
	BootstrapSecret string
	HTTP            *http.Client
	Log             *slog.Logger
	mu              sync.RWMutex
	token           string
	expiresAt       time.Time
}

type tokenResponse struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (tm *TokenManager) Start(ctx context.Context) error {
	if tm.HTTP == nil {
		tm.HTTP = &http.Client{Timeout: 10 * time.Second}
	}
	// Retry the initial fetch: on cold start the Commander HTTP listener
	// may not yet be accepting connections.
	backoff := time.Second
	var lastErr error
	for attempt := 1; attempt <= 30; attempt++ {
		if err := tm.fetch(ctx); err == nil {
			lastErr = nil
			break
		} else {
			lastErr = err
			tm.Log.Warn("initial token fetch failed", "attempt", attempt, "err", err, "retry_in", backoff.String())
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(backoff):
			}
			if backoff < 8*time.Second {
				backoff *= 2
			}
		}
	}
	if lastErr != nil {
		return fmt.Errorf("initial token fetch gave up: %w", lastErr)
	}
	go tm.refreshLoop(ctx)
	return nil
}

func (tm *TokenManager) Get() string {
	tm.mu.RLock()
	defer tm.mu.RUnlock()
	return tm.token
}

func (tm *TokenManager) refreshLoop(ctx context.Context) {
	for {
		tm.mu.RLock()
		exp := tm.expiresAt
		tm.mu.RUnlock()
		ttl := time.Until(exp)
		wait := time.Duration(float64(ttl) * 0.6)
		if wait < 2*time.Second {
			wait = 2 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if err := tm.fetch(ctx); err != nil {
			tm.Log.Warn("token refresh failed", "err", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
	}
}

func (tm *TokenManager) fetch(ctx context.Context) error {
	body, _ := json.Marshal(map[string]string{
		"soldier_id":       tm.SoldierID,
		"bootstrap_secret": tm.BootstrapSecret,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tm.CommanderURL+"/auth/token", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := tm.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return errors.New(fmt.Sprintf("status %d: %s", resp.StatusCode, string(b)))
	}
	var tr tokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&tr); err != nil {
		return err
	}
	tm.mu.Lock()
	oldExp := tm.expiresAt
	tm.token = tr.Token
	tm.expiresAt = tr.ExpiresAt
	tm.mu.Unlock()
	if oldExp.IsZero() {
		tm.Log.Info("token acquired", "sub", tm.SoldierID, "exp", tr.ExpiresAt.Format(time.RFC3339))
	} else {
		tm.Log.Info("token rotated",
			"sub", tm.SoldierID,
			"old_exp", oldExp.Format(time.RFC3339),
			"new_exp", tr.ExpiresAt.Format(time.RFC3339),
		)
	}
	return nil
}
