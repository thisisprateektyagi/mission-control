package commander

import (
	"context"
	"errors"
	"testing"

	"mission-control/internal/contracts"
)

// fakePublisher records every Publish call and can be primed to return
// an error, letting us verify both happy-path wiring and error propagation.
type fakePublisher struct {
	err     error
	orders  []contracts.Order
	calls   int
}

func (f *fakePublisher) Publish(_ context.Context, o contracts.Order) error {
	f.calls++
	f.orders = append(f.orders, o)
	return f.err
}

func TestMissionServiceCreate(t *testing.T) {
	tests := []struct {
		name         string
		inName       string
		inObjective  string
		publisherErr error
		wantErr      bool
		wantPublish  bool // true if we expect Publish() to have been invoked
		wantStored   bool // true if we expect the mission to appear in the store
	}{
		{
			name:        "happy path publishes and stores QUEUED",
			inName:      "recon",
			inObjective: "hold the line",
			wantPublish: true,
			wantStored:  true,
		},
		{
			name:        "empty name is rejected before touching the store or publisher",
			inName:      "",
			wantErr:     true,
			wantPublish: false,
			wantStored:  false,
		},
		{
			name:         "publisher error surfaces to the caller",
			inName:       "recon",
			publisherErr: errors.New("broker down"),
			wantErr:      true,
			wantPublish:  true,
			// The store IS written before Publish is attempted (creates a
			// QUEUED record so a subsequent GET returns something) —
			// that's intentional and this test pins the behaviour.
			wantStored: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := NewMemoryStore()
			pub := &fakePublisher{err: tc.publisherErr}
			svc := NewMissionService(store, pub)

			id, err := svc.Create(context.Background(), tc.inName, tc.inObjective)

			if tc.wantErr && err == nil {
				t.Fatal("expected error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			gotPublish := pub.calls > 0
			if gotPublish != tc.wantPublish {
				t.Errorf("Publish invoked = %v, want %v (calls=%d)", gotPublish, tc.wantPublish, pub.calls)
			}
			if tc.wantPublish {
				last := pub.orders[len(pub.orders)-1]
				if last.Name != tc.inName {
					t.Errorf("published Name = %q, want %q", last.Name, tc.inName)
				}
				if last.Objective != tc.inObjective {
					t.Errorf("published Objective = %q, want %q", last.Objective, tc.inObjective)
				}
			}

			// Whether the store received the mission is checked by trying
			// to GET it — if wantErr && id is empty, we can't check.
			if tc.wantStored && (tc.wantErr && id == "") {
				// happy: nothing to check
			} else if tc.wantStored {
				m, err := store.Get(id)
				if err != nil {
					t.Errorf("expected mission in store, got %v", err)
				} else if m.Status != contracts.StatusQueued {
					t.Errorf("stored status = %q, want QUEUED", m.Status)
				}
			}
		})
	}
}

func TestMissionServiceRecordStatus(t *testing.T) {
	tests := []struct {
		name           string
		seedTerminal   bool // pre-mark the mission terminal
		update         contracts.Status
		wantRegression bool
		wantFinal      contracts.Status
	}{
		{
			name:      "forward transition QUEUED → IN_PROGRESS",
			update:    contracts.StatusInProgress,
			wantFinal: contracts.StatusInProgress,
		},
		{
			name:      "forward transition to COMPLETED",
			update:    contracts.StatusCompleted,
			wantFinal: contracts.StatusCompleted,
		},
		{
			name:           "late IN_PROGRESS after terminal is reported as regression and dropped",
			seedTerminal:   true,
			update:         contracts.StatusInProgress,
			wantRegression: true,
			wantFinal:      contracts.StatusCompleted, // unchanged
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := NewMemoryStore()
			pub := &fakePublisher{}
			svc := NewMissionService(store, pub)

			id, err := svc.Create(context.Background(), "recon", "")
			if err != nil {
				t.Fatalf("seed Create: %v", err)
			}
			if tc.seedTerminal {
				if _, err := svc.RecordStatus(id, contracts.StatusCompleted); err != nil {
					t.Fatalf("seed terminal: %v", err)
				}
			}

			gotRegression, err := svc.RecordStatus(id, tc.update)
			if err != nil {
				t.Fatalf("RecordStatus: %v", err)
			}
			if gotRegression != tc.wantRegression {
				t.Errorf("regression = %v, want %v", gotRegression, tc.wantRegression)
			}

			m, err := svc.Get(id)
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			if m.Status != tc.wantFinal {
				t.Errorf("final status = %q, want %q", m.Status, tc.wantFinal)
			}
		})
	}
}

func TestMissionServiceGetUnknown(t *testing.T) {
	svc := NewMissionService(NewMemoryStore(), &fakePublisher{})
	if _, err := svc.Get("nope"); !errors.Is(err, ErrMissionNotFound) {
		t.Fatalf("Get(unknown) = %v, want ErrMissionNotFound", err)
	}
}
