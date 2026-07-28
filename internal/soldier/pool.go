package soldier

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"mission-control/internal/contracts"
)

type PoolConfig struct {
	SoldierID string
	Workers   int
	Conn      *amqp.Connection
	Tokens    TokenGetter
	MinDelay  time.Duration
	MaxDelay  time.Duration
	SuccessP  float64
	Log       *slog.Logger
}

func RunPool(ctx context.Context, cfg PoolConfig) error {
	if cfg.Workers <= 0 {
		cfg.Workers = 4
	}

	consumeCh, err := cfg.Conn.Channel()
	if err != nil {
		return fmt.Errorf("open consume channel: %w", err)
	}
	defer consumeCh.Close()

	if err := consumeCh.Qos(cfg.Workers, 0, false); err != nil {
		return fmt.Errorf("qos: %w", err)
	}

	deliveries, err := consumeCh.Consume(contracts.OrdersQueue, cfg.SoldierID, false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("consume: %w", err)
	}
	cfg.Log.Info("consuming orders", "soldier", cfg.SoldierID, "workers", cfg.Workers)

	work := make(chan amqp.Delivery, cfg.Workers)
	var wg sync.WaitGroup
	for i := 0; i < cfg.Workers; i++ {
		wg.Add(1)
		workerID := fmt.Sprintf("%s#%d", cfg.SoldierID, i)

		publishCh, err := cfg.Conn.Channel()
		if err != nil {
			return fmt.Errorf("open publish channel for %s: %w", workerID, err)
		}
		publisher := NewStatusPublisher(publishCh, cfg.Tokens)

		w := &Worker{
			ID:        workerID,
			Publisher: publisher,
			MinDelay:  cfg.MinDelay,
			MaxDelay:  cfg.MaxDelay,
			SuccessP:  cfg.SuccessP,
			Rand:      rand.New(rand.NewSource(time.Now().UnixNano() + int64(i))),
			Log:       cfg.Log,
		}
		go func() {
			defer wg.Done()
			defer publishCh.Close()
			for d := range work {
				w.Handle(ctx, d)
			}
		}()
	}

dispatch:
	for {
		select {
		case <-ctx.Done():
			break dispatch
		case d, ok := <-deliveries:
			if !ok {
				break dispatch
			}
			work <- d
		}
	}
	close(work)
	wg.Wait()
	return nil
}
