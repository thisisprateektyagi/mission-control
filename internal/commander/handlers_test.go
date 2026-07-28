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

	"mission-control/internal/contracts"
)

// newTestServer wires the real MissionService + MemoryStore behind a
// live httptest server, using a fake publisher (so no AMQP is needed)
// and a real Issuer for the /auth/token route.
func newTestServer(t *testing.T, pub OrderSender) (*httptest.Server, *MemoryStore) {
	t.Helper()
	store := NewMemoryStore()
	svc := NewMissionService(store, pub)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	issuer := &Issuer{
		Secret:          "test-jwt",
		BootstrapSecret: "test-boot",
		TTL:             30 * time.Second,
		Log:             log,
	}
	handlers := &Handlers{Service: svc, Issuer: issuer, Log: log}
	srv := httptest.NewServer(NewMux(handlers))
	t.Cleanup(srv.Close)
	return srv, store
}

func TestHealthz(t *testing.T) {
	srv, _ := newTestServer(t, &fakePublisher{})
	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
}

func TestPostMission(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantIDSet  bool
	}{
		{
			name:       "happy path with name only returns 202 and mission_id",
			body:       `{"name":"alpha"}`,
			wantStatus: http.StatusAccepted,
			wantIDSet:  true,
		},
		{
			name:       "objective-only body falls back to name (per API contract) and returns 202",
			body:       `{"objective":"hold the line"}`,
			wantStatus: http.StatusAccepted,
			wantIDSet:  true,
		},
		{
			name:       "priority is accepted and ignored",
			body:       `{"name":"alpha","priority":"HIGH"}`,
			wantStatus: http.StatusAccepted,
			wantIDSet:  true,
		},
		{
			name:       "empty body returns 400",
			body:       ``,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "malformed JSON returns 400",
			body:       `{"name":`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "JSON array (wrong shape) returns 400",
			body:       `[1,2,3]`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "neither name nor objective returns 400",
			body:       `{"priority":"HIGH"}`,
			wantStatus: http.StatusBadRequest,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv, store := newTestServer(t, &fakePublisher{})
			resp, err := http.Post(srv.URL+"/missions", "application/json", strings.NewReader(tc.body))
			if err != nil {
				t.Fatalf("POST: %v", err)
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)

			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", resp.StatusCode, tc.wantStatus, body)
			}
			if !tc.wantIDSet {
				return
			}
			var got missionResponse
			if err := json.Unmarshal(body, &got); err != nil {
				t.Fatalf("decode: %v (body: %s)", err, body)
			}
			if got.MissionID == "" {
				t.Fatal("mission_id was empty in the response")
			}
			if got.Status != contracts.StatusQueued {
				t.Errorf("status = %q, want %q", got.Status, contracts.StatusQueued)
			}
			// And the store should now know about it.
			if _, err := store.Get(got.MissionID); err != nil {
				t.Errorf("mission not in store after POST: %v", err)
			}
		})
	}
}

func TestPostMissionPublisherFailure(t *testing.T) {
	// A broker outage must surface as 503, not 202.
	srv, _ := newTestServer(t, &fakePublisher{err: assertErr("simulated broker outage")})
	resp, err := http.Post(srv.URL+"/missions", "application/json", strings.NewReader(`{"name":"x"}`))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusServiceUnavailable)
	}
}

func TestGetMission(t *testing.T) {
	srv, _ := newTestServer(t, &fakePublisher{})

	// Seed by going through POST — verifies the whole ingestion path.
	post, err := http.Post(srv.URL+"/missions", "application/json", strings.NewReader(`{"name":"seed"}`))
	if err != nil {
		t.Fatalf("seed POST: %v", err)
	}
	var created missionResponse
	_ = json.NewDecoder(post.Body).Decode(&created)
	post.Body.Close()

	tests := []struct {
		name       string
		path       string
		wantStatus int
		wantJSON   bool
	}{
		{
			name:       "known mission returns 200 with the record",
			path:       "/missions/" + created.MissionID,
			wantStatus: http.StatusOK,
			wantJSON:   true,
		},
		{
			name:       "unknown mission returns 404",
			path:       "/missions/00000000-0000-0000-0000-000000000000",
			wantStatus: http.StatusNotFound,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := http.Get(srv.URL + tc.path)
			if err != nil {
				t.Fatalf("GET: %v", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.wantStatus)
			}
			if !tc.wantJSON {
				return
			}
			var m Mission
			if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if m.MissionID != created.MissionID {
				t.Errorf("mission_id = %q, want %q", m.MissionID, created.MissionID)
			}
			if m.Status != contracts.StatusQueued {
				t.Errorf("status = %q, want %q", m.Status, contracts.StatusQueued)
			}
			if len(m.History) != 1 {
				t.Errorf("history length = %d, want 1 initial QUEUED entry", len(m.History))
			}
		})
	}
}

func TestRoutingRejections(t *testing.T) {
	srv, _ := newTestServer(t, &fakePublisher{})

	tests := []struct {
		name       string
		method     string
		path       string
		wantStatus int
	}{
		{"GET /missions (missing id) → 405", http.MethodGet, "/missions", http.StatusMethodNotAllowed},
		{"DELETE /missions → 405", http.MethodDelete, "/missions", http.StatusMethodNotAllowed},
		{"GET /nonexistent → 404", http.MethodGet, "/nonexistent-path", http.StatusNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req, _ := http.NewRequest(tc.method, srv.URL+tc.path, nil)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("Do: %v", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.wantStatus {
				t.Errorf("status = %d, want %d", resp.StatusCode, tc.wantStatus)
			}
		})
	}
}

// assertErr is a tiny helper that returns a fixed-message error, used
// where errors.New would need an extra import in the test file.
type assertErr string

func (e assertErr) Error() string { return string(e) }
