package commander

import (
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"mission-control/internal/auth"
)

type Issuer struct {
	Secret          string
	BootstrapSecret string
	TTL             time.Duration
	Log             *slog.Logger
}

type tokenRequest struct {
	SoldierID       string `json:"soldier_id"`
	BootstrapSecret string `json:"bootstrap_secret"`
}

type tokenResponse struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (i *Issuer) Handler(w http.ResponseWriter, r *http.Request) {
	var req tokenRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if req.SoldierID == "" {
		http.Error(w, "soldier_id required", http.StatusBadRequest)
		return
	}
	if subtle.ConstantTimeCompare([]byte(req.BootstrapSecret), []byte(i.BootstrapSecret)) != 1 {
		i.Log.Warn("token rejected: bad bootstrap_secret", "soldier", req.SoldierID)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	token, exp, err := auth.Sign(i.Secret, req.SoldierID, i.TTL)
	if err != nil {
		http.Error(w, "sign failed", http.StatusInternalServerError)
		return
	}
	i.Log.Info("token issued", "sub", req.SoldierID, "exp", exp.Format(time.RFC3339), "ttl", i.TTL.String())
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(tokenResponse{Token: token, ExpiresAt: exp})
}
