package commander

import (
	"context"
	"time"

	"github.com/google/uuid"

	"mission-control/internal/contracts"
)

// OrderSender is the narrow slice of *OrderPublisher that MissionService
// needs. Interface-typed so tests can substitute a fake without an AMQP
// connection — the concrete OrderPublisher satisfies this by having a
// Publish method with the matching signature.
type OrderSender interface {
	Publish(ctx context.Context, order contracts.Order) error
}

type MissionService struct {
	Repo      Repository
	Publisher OrderSender
}

func NewMissionService(repo Repository, pub OrderSender) *MissionService {
	return &MissionService{Repo: repo, Publisher: pub}
}

func (s *MissionService) Create(ctx context.Context, name, objective string) (string, error) {
	id := uuid.NewString()
	order := contracts.Order{
		MissionID: id,
		Name:      name,
		Objective: objective,
		IssuedAt:  time.Now().UTC(),
	}
	if err := order.Validate(); err != nil {
		return "", err
	}
	s.Repo.Create(id)
	if err := s.Publisher.Publish(ctx, order); err != nil {
		return "", err
	}
	return id, nil
}

func (s *MissionService) Get(id string) (*Mission, error) {
	return s.Repo.Get(id)
}

func (s *MissionService) RecordStatus(id string, status contracts.Status) (regression bool, err error) {
	return s.Repo.Update(id, status)
}
