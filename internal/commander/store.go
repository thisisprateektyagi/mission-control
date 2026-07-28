package commander

import (
	"sync"
	"time"

	"mission-control/internal/contracts"
)

type Event struct {
	Status contracts.Status `json:"status"`
	At     time.Time        `json:"at"`
}

type Mission struct {
	MissionID string           `json:"mission_id"`
	Status    contracts.Status `json:"status"`
	History   []Event          `json:"history"`
}

type Repository interface {
	Create(id string)
	Update(id string, status contracts.Status) (isRegression bool, err error)
	Get(id string) (*Mission, error)
}

type MemoryStore struct {
	mu   sync.RWMutex
	data map[string]*Mission
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{data: make(map[string]*Mission)}
}

func (s *MemoryStore) Create(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	s.data[id] = &Mission{
		MissionID: id,
		Status:    contracts.StatusQueued,
		History:   []Event{{Status: contracts.StatusQueued, At: now}},
	}
}

func (s *MemoryStore) Update(id string, status contracts.Status) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, exists := s.data[id]
	if !exists {
		return false, ErrMissionNotFound
	}
	if m.Status.Terminal() && !status.Terminal() {
		return true, nil
	}
	m.Status = status
	m.History = append(m.History, Event{Status: status, At: time.Now().UTC()})
	return false, nil
}

func (s *MemoryStore) Get(id string) (*Mission, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.data[id]
	if !ok {
		return nil, ErrMissionNotFound
	}
	cp := *m
	cp.History = append([]Event(nil), m.History...)
	return &cp, nil
}
