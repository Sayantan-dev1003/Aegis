package outbox

import (
	"context"
	"errors"
	"time"

	"github.com/Sayantan-dev1003/aegis/api/internal/logger"

	"github.com/Sayantan-dev1003/aegis/api/internal/model"
	"github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

type eventStore interface {
	GetUnpublished(context.Context, int) ([]model.OutboxEvent, error)
	MarkPublished(context.Context, string) error
}
type publisher interface {
	WriteMessages(context.Context, ...kafka.Message) error
}

const batchLimit = 100

type Poller struct {
	repo     eventStore
	producer publisher
}

func NewPoller(repo eventStore, producer publisher) *Poller { return &Poller{repo, producer} }

func (p *Poller) Start(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			delay := 50 * time.Millisecond
			if err := p.processBatch(ctx); err != nil {
				logger.FromContext(ctx).Error().Err(err).Msg("outbox batch incomplete, retrying pending events")
				delay = 500 * time.Millisecond
			}
			timer.Reset(delay)
		}
	}
}

// Keep fetch order and let kafka-go batch by topic and partition. A failed
// database update leaves the event eligible for at-least-once redelivery.
func (p *Poller) processBatch(ctx context.Context) error {
	events, err := p.repo.GetUnpublished(ctx, batchLimit)
	if err != nil || len(events) == 0 {
		return err
	}
	ctx, span := otel.Tracer("aegis/outbox-poller").Start(ctx, "outbox.publish", trace.WithSpanKind(trace.SpanKindProducer))
	defer span.End()
	headers := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, headers)
	msgs := make([]kafka.Message, len(events))
	for i, e := range events {
		h := []kafka.Header{{Key: "event_id", Value: []byte(e.ID)}}
		for k, v := range headers {
			h = append(h, kafka.Header{Key: k, Value: []byte(v)})
		}
		msgs[i] = kafka.Message{Topic: e.EventType, Key: []byte(e.AggregateID), Value: e.Payload, Headers: h}
	}
	err = p.producer.WriteMessages(ctx, msgs...)
	var failures kafka.WriteErrors
	if err != nil && (!errors.As(err, &failures) || len(failures) != len(events)) {
		return err
	}
	for i, e := range events {
		if failures != nil && failures[i] != nil {
			continue
		}
		if markErr := p.repo.MarkPublished(ctx, e.ID); markErr != nil {
			err = errors.Join(err, markErr)
		}
	}
	return err
}
