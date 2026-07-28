package mq

import (
	"fmt"
	"log"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"mission-control/internal/contracts"
)

func Dial(url string) (*amqp.Connection, error) {
	var lastErr error
	backoff := time.Second
	for attempt := 1; attempt <= 20; attempt++ {
		conn, err := amqp.Dial(url)
		if err == nil {
			return conn, nil
		}
		lastErr = err
		log.Printf("amqp dial attempt %d failed: %v (retry in %s)", attempt, err, backoff)
		time.Sleep(backoff)
		if backoff < 8*time.Second {
			backoff *= 2
		}
	}
	return nil, fmt.Errorf("amqp dial gave up: %w", lastErr)
}

func DeclareTopology(ch *amqp.Channel) error {
	for _, q := range []string{contracts.OrdersQueue, contracts.StatusQueue} {
		if _, err := ch.QueueDeclare(q, true, false, false, false, nil); err != nil {
			return fmt.Errorf("declare %s: %w", q, err)
		}
	}
	return nil
}
