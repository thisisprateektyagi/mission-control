package commander

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"mission-control/internal/contracts"
)

type Handlers struct {
	Service *MissionService
	Issuer  *Issuer
	Log     *slog.Logger
}

// NewMux builds the stdlib ServeMux with method+path patterns and wraps it
// with a request-logging middleware.
func NewMux(h *Handlers) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.Healthz)
	mux.HandleFunc("POST /missions", h.PostMission)
	mux.HandleFunc("GET /missions/{mission_id}", h.GetMission)
	mux.HandleFunc("POST /auth/token", h.Issuer.Handler)
	return loggingMiddleware(mux, h.Log)
}

func (h *Handlers) Healthz(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

// missionRequest is the POST /missions body. Either `name` or `objective`
// is sufficient — the wire-level Order requires a non-empty Name, so if
// only Objective is supplied we use it as the label. `priority` is
// accepted but currently ignored.
type missionRequest struct {
	Name      string `json:"name,omitempty"`
	Objective string `json:"objective,omitempty"`
	Priority  string `json:"priority,omitempty"`
}

type missionResponse struct {
	MissionID string           `json:"mission_id"`
	Status    contracts.Status `json:"status"`
}

func (h *Handlers) PostMission(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var req missionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	name := req.Name
	if name == "" {
		name = req.Objective
	}
	if name == "" {
		http.Error(w, "one of `name` or `objective` is required", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	id, err := h.Service.Create(ctx, name, req.Objective)
	if err != nil {
		h.Log.Error("publish order failed", "err", err)
		http.Error(w, "queue unavailable", http.StatusServiceUnavailable)
		return
	}
	h.Log.Info("mission queued", "mission", id, "name", name)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(missionResponse{
		MissionID: id,
		Status:    contracts.StatusQueued,
	})
}

func (h *Handlers) GetMission(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("mission_id")
	m, err := h.Service.Get(id)
	if err != nil {
		if errors.Is(err, ErrMissionNotFound) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(m)
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func loggingMiddleware(next http.Handler, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		log.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", sw.status,
			"duration", time.Since(start).String(),
		)
	})
}
