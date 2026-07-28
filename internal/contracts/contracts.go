// Package contracts defines the wire-level types shared between the
// Commander service and the Soldier worker. Both services import this
// package and nothing else from each other, so the message schema can
// never drift between producer and consumer.
package contracts

import (
	"errors"
	"fmt"
	"time"
)

// Queue names — the only two channels in the system. Declared here so a
// typo can't silently create a second queue on the broker.
const (
	OrdersQueue = "orders_queue"
	StatusQueue = "status_queue"
)

// Status is the lifecycle state of a mission.
type Status string

const (
	StatusQueued     Status = "QUEUED"
	StatusInProgress Status = "IN_PROGRESS"
	StatusCompleted  Status = "COMPLETED"
	StatusFailed     Status = "FAILED"
)

// Sentinel errors shared across services.
var (
	ErrInvalidStatus  = errors.New("contracts: invalid status value")
	ErrEmptyMissionID = errors.New("contracts: mission_id must not be empty")
	ErrEmptyToken     = errors.New("contracts: auth token must not be empty")
)

// Valid reports whether s is one of the four known states.
func (s Status) Valid() bool {
	switch s {
	case StatusQueued, StatusInProgress, StatusCompleted, StatusFailed:
		return true
	}
	return false
}

// Terminal reports whether a mission in this state will receive no
// further updates. The test script polls until Terminal() is true.
func (s Status) Terminal() bool {
	return s == StatusCompleted || s == StatusFailed
}

// Order is the message published by the Commander to orders_queue.
type Order struct {
	MissionID string    `json:"mission_id"`
	Name      string    `json:"name"`
	Objective string    `json:"objective,omitempty"`
	IssuedAt  time.Time `json:"issued_at"`
}

// Validate checks the invariants a consumer relies on before executing.
func (o Order) Validate() error {
	if o.MissionID == "" {
		return ErrEmptyMissionID
	}
	if o.Name == "" {
		return fmt.Errorf("contracts: order %s: name must not be empty", o.MissionID)
	}
	return nil
}

// StatusUpdate is the message published by a Soldier to status_queue.
// Token carries the soldier's current auth token; the Commander verifies
// it before applying the update (Task 3).
type StatusUpdate struct {
	MissionID string    `json:"mission_id"`
	Status    Status    `json:"status"`
	SoldierID string    `json:"soldier_id"`
	Token     string    `json:"token"`
	Detail    string    `json:"detail,omitempty"` // e.g. failure reason
	Timestamp time.Time `json:"timestamp"`
}

// Validate checks the invariants the Commander relies on before applying
// the update to its store. Token verification itself is the auth
// package's job — this only guards the message shape.
func (u StatusUpdate) Validate() error {
	if u.MissionID == "" {
		return ErrEmptyMissionID
	}
	if !u.Status.Valid() {
		return fmt.Errorf("%w: %q", ErrInvalidStatus, u.Status)
	}
	if u.Token == "" {
		return ErrEmptyToken
	}
	return nil
}
