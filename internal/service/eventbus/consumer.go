package eventbus

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/kkonst40/chat-service/internal/config"
	"github.com/segmentio/kafka-go"
)

type UserLoginCache interface {
	GetUserLogins(ctx context.Context, userIDs []uuid.UUID) (map[uuid.UUID]string, error)
	SetUserLogins(ctx context.Context, logins map[uuid.UUID]string) error
}

type Consumer struct {
	reader     *kafka.Reader
	loginCache UserLoginCache
}

const (
	topicConsumerGroup = "iapp-consumer-group"
	topicUserEvents    = "user-events"
)

func NewConsumer(cfg *config.Config, userLoginCache UserLoginCache) *Consumer {
	return &Consumer{
		reader: kafka.NewReader(kafka.ReaderConfig{
			Brokers:        []string{fmt.Sprintf("%s:%s", cfg.Kafka.Host, cfg.Kafka.Port)},
			GroupID:        topicConsumerGroup,
			Topic:          topicUserEvents,
			CommitInterval: 0,
			StartOffset:    kafka.FirstOffset,
			MaxWait:        time.Second,
		}),
		loginCache: userLoginCache,
	}
}

func (c *Consumer) Run(ctx context.Context) {
	defer func() {
		if err := c.reader.Close(); err != nil {
			slog.Error("kafka_reader_close_failed", "error", err)
		}
	}()

	for {
		msg, err := c.reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Error("kafka_fetch_failed", "error", err)
			continue
		}

		slog.Debug(
			"kafka_record",
			"topic", msg.Topic,
			"partition", msg.Partition,
			"offset", msg.Offset,
			"value_bytes", len(msg.Value),
		)

		if err := c.handleMessage(ctx, msg.Value); err != nil {
			slog.Error(
				"kafka_message_failed",
				"topic", msg.Topic,
				"partition", msg.Partition,
				"offset", msg.Offset,
				"error", err,
			)
			continue
		}

		commitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := c.reader.CommitMessages(commitCtx, msg); err != nil {
			slog.Error(
				"kafka_commit_failed",
				"topic", msg.Topic,
				"partition", msg.Partition,
				"offset", msg.Offset,
				"error", err,
			)
		}
		cancel()
	}
}

func (c *Consumer) handleMessage(ctx context.Context, data []byte) error {
	var event eventMessage
	if err := json.Unmarshal(data, &event); err != nil {
		slog.Error("event_message_unmarshal_failed", "error", err)
		return err
	}

	switch event.Type {
	case eventTypeLoginUpdate:
		var p loginUpdatePayload
		json.Unmarshal(event.Payload, &p)

		if err := c.loginCache.SetUserLogins(ctx, map[uuid.UUID]string{p.UserID: p.Login}); err != nil {
			slog.Error("user login cache SetUserLogins error", "error", err)
			return err
		}

	default:
		slog.Error("unknown event", "type", event.Type)
		return fmt.Errorf("unknown event type")
	}

	return nil
}
