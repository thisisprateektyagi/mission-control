package soldier

import (
	"context"
	"encoding/json"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"mission-control/internal/contracts"
)

type TokenGetter interface {
	Get() string
}

type StatusPublisher struct {
	Ch     *amqp.Channel
	Tokens TokenGetter
}

func NewStatusPublisher(ch *amqp.Channel, tokens TokenGetter) *StatusPublisher {
	return &StatusPublisher{Ch: ch, Tokens: tokens}
}

func (p *StatusPublisher) Publish(ctx context.Context, soldierID, missionID string, status contracts.Status, detail string) error {
	msg := contracts.StatusUpdate{
		MissionID: missionID,
		Status:    status,
		SoldierID: soldierID,
		Token:     p.Tokens.Get(),
		Detail:    detail,
		Timestamp: time.Now().UTC(),
	}
	body, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	pub := amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		MessageId:    missionID + ":" + string(status),
		Timestamp:    time.Now().UTC(),
		Body:         body,
	}
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return p.Ch.PublishWithContext(pctx, "", contracts.StatusQueue, false, false, pub)
}
