package commander

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"mission-control/internal/auth"
	"mission-control/internal/contracts"
)

type StatusConsumer struct {
	Ch      *amqp.Channel
	Service *MissionService
	Secret  string
	Log     *slog.Logger
}

func (c *StatusConsumer) Run(ctx context.Context) error {
	deliveries, err := c.Ch.Consume(contracts.StatusQueue, "commander", false, false, false, false, nil)
	if err != nil {
		return err
	}
	c.Log.Info("consuming", "queue", contracts.StatusQueue)
	for {
		select {
		case <-ctx.Done():
			return nil
		case d, ok := <-deliveries:
			if !ok {
				return nil
			}
			c.handle(d)
		}
	}
}

func (c *StatusConsumer) handle(d amqp.Delivery) {
	var u contracts.StatusUpdate
	if err := json.Unmarshal(d.Body, &u); err != nil {
		c.Log.Error("status decode failed", "err", err)
		_ = d.Nack(false, false)
		return
	}
	if err := u.Validate(); err != nil {
		c.Log.Warn("status validation failed", "mission", u.MissionID, "err", err)
		_ = d.Nack(false, false)
		return
	}
	claims, err := auth.Verify(c.Secret, u.Token)
	if err != nil {
		c.Log.Warn("token rejected", "mission", u.MissionID, "soldier", u.SoldierID, "err", err)
		_ = d.Nack(false, false)
		return
	}
	regression, err := c.Service.RecordStatus(u.MissionID, u.Status)
	if err != nil {
		c.Log.Warn("status for unknown mission", "mission", u.MissionID, "status", u.Status)
		_ = d.Ack(false)
		return
	}
	if regression {
		c.Log.Warn("status regression ignored", "mission", u.MissionID, "attempted", u.Status)
	} else {
		c.Log.Info("token accepted",
			"mission", u.MissionID,
			"sub", claims.Subject,
			"status", u.Status,
			"exp", claims.ExpiresAt.Time.Format(time.RFC3339),
		)
	}
	_ = d.Ack(false)
}
