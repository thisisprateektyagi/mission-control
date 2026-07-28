package commander

import (
	"errors"
	"sync"
	"testing"

	"mission-control/internal/contracts"
)

func TestMemoryStoreCreateAndGet(t *testing.T) {
	s := NewMemoryStore()
	s.Create("mid-1")

	m, err := s.Get("mid-1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if m.MissionID != "mid-1" {
		t.Errorf("MissionID = %q, want %q", m.MissionID, "mid-1")
	}
	if m.Status != contracts.StatusQueued {
		t.Errorf("Status = %q, want %q", m.Status, contracts.StatusQueued)
	}
	if len(m.History) != 1 || m.History[0].Status != contracts.StatusQueued {
		t.Errorf("History = %+v, want single QUEUED entry", m.History)
	}
}

func TestMemoryStoreGetUnknown(t *testing.T) {
	s := NewMemoryStore()
	_, err := s.Get("nope")
	if !errors.Is(err, ErrMissionNotFound) {
		t.Fatalf("Get(unknown) error = %v, want ErrMissionNotFound", err)
	}
}

func TestMemoryStoreUpdateLifecycle(t *testing.T) {
	s := NewMemoryStore()
	s.Create("mid-1")

	steps := []contracts.Status{contracts.StatusInProgress, contracts.StatusCompleted}
	for _, step := range steps {
		regression, err := s.Update("mid-1", step)
		if err != nil {
			t.Fatalf("Update(%s): %v", step, err)
		}
		if regression {
			t.Errorf("Update(%s) reported regression on forward progression", step)
		}
	}

	m, _ := s.Get("mid-1")
	if m.Status != contracts.StatusCompleted {
		t.Errorf("final Status = %q, want %q", m.Status, contracts.StatusCompleted)
	}
	if len(m.History) != 3 {
		t.Errorf("History length = %d, want 3 (QUEUED, IN_PROGRESS, COMPLETED)", len(m.History))
	}
}

func TestMemoryStoreTerminalStickiness(t *testing.T) {
	// A late IN_PROGRESS after a terminal COMPLETED must not roll the
	// status back — this is the redelivery-race invariant.
	s := NewMemoryStore()
	s.Create("mid-1")

	if _, err := s.Update("mid-1", contracts.StatusCompleted); err != nil {
		t.Fatalf("Update(COMPLETED): %v", err)
	}
	regression, err := s.Update("mid-1", contracts.StatusInProgress)
	if err != nil {
		t.Fatalf("Update(IN_PROGRESS): %v", err)
	}
	if !regression {
		t.Error("expected regression=true when reverting from terminal state")
	}
	m, _ := s.Get("mid-1")
	if m.Status != contracts.StatusCompleted {
		t.Errorf("Status changed to %q, want %q", m.Status, contracts.StatusCompleted)
	}
}

func TestMemoryStoreUpdateUnknown(t *testing.T) {
	s := NewMemoryStore()
	if _, err := s.Update("nope", contracts.StatusInProgress); !errors.Is(err, ErrMissionNotFound) {
		t.Fatalf("Update(unknown) error = %v, want ErrMissionNotFound", err)
	}
}

func TestMemoryStoreGetReturnsHistoryCopy(t *testing.T) {
	// Callers must not be able to mutate the store's internal slice via
	// the returned Mission.
	s := NewMemoryStore()
	s.Create("mid-1")

	m1, _ := s.Get("mid-1")
	m1.History[0].Status = contracts.StatusFailed

	m2, _ := s.Get("mid-1")
	if m2.History[0].Status != contracts.StatusQueued {
		t.Fatalf("caller mutation leaked into store; got %q, want %q",
			m2.History[0].Status, contracts.StatusQueued)
	}
}

func TestMemoryStoreConcurrentAccess(t *testing.T) {
	s := NewMemoryStore()
	const N = 50
	for i := 0; i < N; i++ {
		s.Create(idFor(i))
	}

	var wg sync.WaitGroup
	// Half the goroutines write, the other half read; if any locking is
	// missing, `go test -race` picks it up.
	for i := 0; i < N; i++ {
		wg.Add(2)
		id := idFor(i)
		go func() {
			defer wg.Done()
			_, _ = s.Update(id, contracts.StatusInProgress)
			_, _ = s.Update(id, contracts.StatusCompleted)
		}()
		go func() {
			defer wg.Done()
			_, _ = s.Get(id)
		}()
	}
	wg.Wait()

	for i := 0; i < N; i++ {
		m, err := s.Get(idFor(i))
		if err != nil {
			t.Fatalf("Get(%s): %v", idFor(i), err)
		}
		if m.Status != contracts.StatusCompleted {
			t.Errorf("mission %s ended in %q, want COMPLETED", idFor(i), m.Status)
		}
	}
}

func idFor(i int) string {
	return "mid-" + string(rune('a'+i%26)) + string(rune('a'+(i/26)%26))
}
