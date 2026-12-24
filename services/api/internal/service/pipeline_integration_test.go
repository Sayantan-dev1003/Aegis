package service

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/Sayantan-dev1003/aegis/api/internal/metrics"
	"github.com/Sayantan-dev1003/aegis/api/internal/model"
	"github.com/Sayantan-dev1003/aegis/api/internal/repository"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"
	"go.opentelemetry.io/otel"
)

// Use only session-local tables cloned from a migrated test schema.
// No application rows are read or modified. A lost connection fails closed.
func TestIngestionAndDecisionPostgres(t *testing.T) {
	dsn := os.Getenv("AEGIS_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set AEGIS_TEST_POSTGRES_DSN to a migrated test database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	cfg.ConnConfig.RuntimeParams["search_path"] = "pg_temp"
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range []string{"transactions", "fraud_results", "action_logs", "outbox_events", "queues", "analysts", "sla_breaches", "escalations", "system_config"} {
		exec("CREATE TEMP TABLE " + table + " (LIKE public." + table + " INCLUDING DEFAULTS INCLUDING INDEXES)")
	}
	exec("CREATE TEMP TABLE customers (account_id text primary key)")
	exec("INSERT INTO customers VALUES ('test')")
	metrics.Init(prometheus.NewRegistry())
	log := zerolog.Nop()
	// A closed cache forces the database/default fallback without a live Redis instance.
	cache := redis.NewClient(&redis.Options{})
	cache.Close()
	config := NewConfigService(repository.NewConfigRepository(db), cache, &log)
	txs := repository.NewTransactionRepository(db)
	events := repository.NewOutboxRepository(db)
	rules := &RulesEngine{tracer: otel.Tracer("test")}
	ingest := NewIngestService(db, txs, events, rules, nil, nil)
	fraud := NewFraudService(db, repository.NewFraudResultRepository(db), txs, config, nil, nil, nil, nil)
	for _, tc := range []struct {
		status string
		score  float64
	}{{"scored_approved", .1}, {"escalated", .6}, {"auto_blocked", .99}} {
		tx := &model.Transaction{ExternalID: tc.status, AccountID: "test", MerchantID: "shop", Currency: "INR", Amount: 100, CountryCode: "IN", TransactionType: "purchase", Channel: "online", Timestamp: time.Now()}
		id, err := ingest.IngestTransaction(ctx, tx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ingest.IngestTransaction(ctx, tx); err == nil {
			t.Fatal("accepted duplicate external id")
		}
		batch, err := events.GetUnpublished(ctx, 100)
		if err != nil || len(batch) != 1 || batch[0].AggregateID != id || batch[0].EventType != "transactions.raw" {
			t.Fatalf("outbox %v %v", batch, err)
		}
		if err := events.MarkPublished(ctx, batch[0].ID); err != nil {
			t.Fatal(err)
		}
		version, threshold := "test", .5
		result := &model.FraudResult{TransactionID: id, FraudScore: tc.score, IsFraud: tc.score >= threshold, ThresholdUsed: &threshold, ModelVersion: &version, SHAPValues: []byte("[]")}
		if err := fraud.HandleScoredResult(ctx, result); err != nil {
			t.Fatal(err)
		}
		got, err := txs.FindByID(ctx, id)
		if err != nil || got == nil || got.Status != tc.status {
			t.Fatalf("want %s got %+v err=%v", tc.status, got, err)
		}
	}
	// Make the outbox insert fail after the transaction and action log inserts.
	exec("ALTER TABLE outbox_events ADD CONSTRAINT reject_new CHECK (false) NOT VALID")
	tx := &model.Transaction{ExternalID: "rollback", AccountID: "test", MerchantID: "shop", Currency: "INR", Amount: 100, CountryCode: "IN", TransactionType: "purchase", Channel: "online", Timestamp: time.Now()}
	if _, err := ingest.IngestTransaction(ctx, tx); err == nil || tx.ID == "" {
		t.Fatal("expected failure after transaction insert")
	}
	for _, table := range []string{"transactions", "action_logs", "outbox_events", "fraud_results"} {
		var count int
		if err := db.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&count); err != nil || count != 3 {
			t.Fatalf("%s count %d: %v", table, count, err)
		}
	}
}
