package contracts

import (
	"errors"
	"testing"
	"time"
)

func TestStatusValid(t *testing.T) {
	tests := []struct {
		s    Status
		want bool
	}{
		{StatusQueued, true},
		{StatusInProgress, true},
		{StatusCompleted, true},
		{StatusFailed, true},
		{Status(""), false},
		{Status("PENDING"), false},
		{Status("queued"), false}, // case-sensitive by design
	}
	for _, tc := range tests {
		if got := tc.s.Valid(); got != tc.want {
			t.Errorf("Status(%q).Valid() = %v, want %v", tc.s, got, tc.want)
		}
	}
}

func TestStatusTerminal(t *testing.T) {
	tests := []struct {
		s    Status
		want bool
	}{
		{StatusQueued, false},
		{StatusInProgress, false},
		{StatusCompleted, true},
		{StatusFailed, true},
		{Status("UNKNOWN"), false},
	}
	for _, tc := range tests {
		if got := tc.s.Terminal(); got != tc.want {
			t.Errorf("Status(%q).Terminal() = %v, want %v", tc.s, got, tc.want)
		}
	}
}

func TestOrderValidate(t *testing.T) {
	tests := []struct {
		name    string
		order   Order
		wantErr error
	}{
		{
			name:  "valid order",
			order: Order{MissionID: "mid-1", Name: "recon", IssuedAt: time.Now()},
		},
		{
			name:    "empty mission_id",
			order:   Order{Name: "recon"},
			wantErr: ErrEmptyMissionID,
		},
		{
			name:  "empty name is rejected",
			order: Order{MissionID: "mid-2"},
			// Error message contains the mission_id, but wraps nothing —
			// so we assert on non-nil rather than errors.Is.
		},
		{
			name:  "objective alone is not enough (schema requires name)",
			order: Order{MissionID: "mid-3", Objective: "hold the line"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.order.Validate()
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("Validate() error = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if tc.order.Name == "" && tc.order.MissionID != "" {
				if err == nil {
					t.Fatal("expected error for empty name, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("Validate() unexpected error: %v", err)
			}
		})
	}
}

func TestStatusUpdateValidate(t *testing.T) {
	good := StatusUpdate{
		MissionID: "mid-1",
		Status:    StatusInProgress,
		SoldierID: "s-1",
		Token:     "tok",
		Timestamp: time.Now(),
	}

	tests := []struct {
		name    string
		mutate  func(*StatusUpdate)
		wantErr error
	}{
		{name: "valid update", mutate: func(u *StatusUpdate) {}},
		{name: "empty mission_id", mutate: func(u *StatusUpdate) { u.MissionID = "" }, wantErr: ErrEmptyMissionID},
		{name: "empty token", mutate: func(u *StatusUpdate) { u.Token = "" }, wantErr: ErrEmptyToken},
		{name: "invalid status", mutate: func(u *StatusUpdate) { u.Status = "WEIRD" }, wantErr: ErrInvalidStatus},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			u := good
			tc.mutate(&u)
			err := u.Validate()
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("Validate() error = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Validate() unexpected error: %v", err)
			}
		})
	}
}
