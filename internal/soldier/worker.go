package soldier

import (
	"context"
	"encoding/json"
	"log/slog"
	"math/rand"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"mission-control/internal/contracts"
)

type Worker struct {
	ID        string
	Publisher *StatusPublisher
	MinDelay  time.Duration
	MaxDelay  time.Duration
	SuccessP  float64
	Rand      *rand.Rand
	Log       *slog.Logger
}

func (w *Worker) Handle(ctx context.Context, d amqp.Delivery) {
	var order contracts.Order
	if err := json.Unmarshal(d.Body, &order); err != nil {
		w.Log.Error("bad order body", "worker", w.ID, "err", err)
		_ = d.Nack(false, false)
		return
	}
	if err := order.Validate(); err != nil {
		w.Log.Error("invalid order", "worker", w.ID, "mission", order.MissionID, "err", err)
		_ = d.Nack(false, false)
		return
	}

	if err := w.Publisher.Publish(ctx, w.ID, order.MissionID, contracts.StatusInProgress, ""); err != nil {
		w.Log.Error("publish IN_PROGRESS failed", "worker", w.ID, "mission", order.MissionID, "err", err)
		_ = d.Nack(false, true)
		return
	}
	w.Log.Info("mission IN_PROGRESS", "worker", w.ID, "mission", order.MissionID, "name", order.Name)

	span := w.MaxDelay - w.MinDelay
	delay := w.MinDelay + time.Duration(w.Rand.Int63n(int64(span)+1))
	select {
	case <-ctx.Done():
		return
	case <-time.After(delay):
	}

	final := contracts.StatusCompleted
	detail := ""
	if w.Rand.Float64() > w.SuccessP {
		final = contracts.StatusFailed
		detail = "simulated failure"
	}
	if err := w.Publisher.Publish(ctx, w.ID, order.MissionID, final, detail); err != nil {
		w.Log.Error("publish terminal failed", "worker", w.ID, "mission", order.MissionID, "status", final, "err", err)
		_ = d.Nack(false, true)
		return
	}
	w.Log.Info("mission terminal", "worker", w.ID, "mission", order.MissionID, "status", final, "duration", delay.String())
	_ = d.Ack(false)
}
