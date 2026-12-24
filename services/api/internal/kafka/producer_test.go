package kafka

import (
	"context"
	"github.com/segmentio/kafka-go"
	"testing"
	"time"
)

func TestProducerTransport(t *testing.T) {
	for _, mechanism := range []string{"", "PLAIN", "SCRAM-SHA-256", "SCRAM-SHA-512"} {
		t.Run("auth-"+mechanism, func(t *testing.T) {
			user := ""
			if mechanism != "" {
				user = "local"
			}
			p := NewProducer("localhost:9092", user, "test", mechanism)
			defer p.Close()
			w := p.writer
			if w.RequiredAcks != kafka.RequireAll || w.Async || w.BatchTimeout != 5*time.Millisecond {
				t.Fatal("unexpected delivery policy")
			}
			if user == "" {
				if w.Transport != nil {
					t.Fatal("plaintext must use kafka-go default transport")
				}
			} else {
				tr, ok := w.Transport.(*kafka.Transport)
				if !ok || tr == nil || tr.TLS == nil || tr.SASL == nil || tr.SASL.Name() != mechanism {
					t.Fatal("missing TLS or SASL")
				}
			}
		})
	}
}
func TestClosedProducerReturnsErrors(t *testing.T) {
	p := NewProducer("localhost:9092", "", "", "")
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if p.Produce(context.Background(), "topic", nil, nil, map[string]string{"id": "1"}) == nil || p.PublishRawTransaction(context.Background(), "id", nil) == nil {
		t.Fatal("closed producer accepted message")
	}
}

func TestResultsConsumerDoesNotWaitForBatch(t *testing.T) {
	c := NewResultsConsumer("localhost:9092", "", "", "", nil)
	defer c.reader.Close()
	if c.reader.Config().MinBytes != 1 {
		t.Fatal("single decisions must be readable immediately")
	}
}
