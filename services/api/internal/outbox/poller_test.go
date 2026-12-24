package outbox

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/Sayantan-dev1003/aegis/api/internal/model"
	"github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

type fakeStore struct {
	events  []model.OutboxEvent
	marked  []string
	readErr error
	failID  string
}

func (s *fakeStore) GetUnpublished(_ context.Context, limit int) ([]model.OutboxEvent, error) {
	if limit != 100 {
		return nil, errors.New("unexpected batch size")
	}
	return s.events, s.readErr
}
func (s *fakeStore) MarkPublished(_ context.Context, id string) error {
	if id == s.failID {
		return errors.New("database offline")
	}
	s.marked = append(s.marked, id)
	return nil
}

type sendFunc func(context.Context, ...kafka.Message) error

func (f sendFunc) WriteMessages(ctx context.Context, m ...kafka.Message) error { return f(ctx, m...) }

func TestBatchAcknowledgements(t *testing.T) {
	bad := errors.New("broker offline")
	for _, tc := range []struct {
		name     string
		writeErr error
		failID   string
		want     []string
	}{
		{"success", nil, "", []string{"a", "b"}},
		{"broker offline", bad, "", nil},
		{"partial", kafka.WriteErrors{bad, nil}, "", []string{"b"}},
		{"ambiguous", kafka.WriteErrors{bad}, "", nil},
		{"mark failed", nil, "b", []string{"a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &fakeStore{failID: tc.failID, events: []model.OutboxEvent{
				{ID: "a", AggregateID: "account", EventType: "raw", Payload: []byte("first")},
				{ID: "b", AggregateID: "account", EventType: "scored", Payload: []byte("second")}}}
			calls := 0
			send := sendFunc(func(_ context.Context, m ...kafka.Message) error {
				calls++
				if len(s.marked) != 0 || len(m) != 2 {
					t.Fatal("expected one batch before any marks")
				}
				for i, e := range s.events {
					if m[i].Topic != e.EventType || string(m[i].Key) != e.AggregateID || string(m[i].Value) != string(e.Payload) || m[i].Headers[0].Key != "event_id" || string(m[i].Headers[0].Value) != e.ID {
						t.Fatalf("incorrect event %v", m[i])
					}
				}
				return tc.writeErr
			})
			err := NewPoller(s, send).processBatch(context.Background())
			if (err != nil) != (tc.writeErr != nil || tc.failID != "") || calls != 1 || !reflect.DeepEqual(s.marked, tc.want) {
				t.Fatalf("err=%v calls=%d marked=%v", err, calls, s.marked)
			}
		})
	}
}
func TestEmptyAndReadFailure(t *testing.T) {
	for _, err := range []error{nil, errors.New("read failed")} {
		if got := NewPoller(&fakeStore{readErr: err}, nil).processBatch(context.Background()); got != err {
			t.Fatal(got)
		}
	}
}
func TestRetryAndShutdown(t *testing.T) {
	old := otel.GetTextMapPropagator()
	defer otel.SetTextMapPropagator(old)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ctx = otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier{"traceparent": "00-12345678901234567890123456789012-1234567890123456-01"})
	s := &fakeStore{events: []model.OutboxEvent{{ID: "retry"}}}
	calls := 0
	NewPoller(s, sendFunc(func(_ context.Context, m ...kafka.Message) error {
		calls++
		if len(m[0].Headers) < 2 {
			t.Fatal("trace missing")
		}
		if calls == 1 {
			return errors.New("temporary failure")
		}
		cancel()
		return nil
	})).Start(ctx)
	if calls != 2 || !reflect.DeepEqual(s.marked, []string{"retry"}) {
		t.Fatalf("calls=%d marked=%v", calls, s.marked)
	}
}
