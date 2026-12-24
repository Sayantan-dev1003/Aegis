package config

import (
	"testing"
	"time"
)

func TestLoadBrokerModes(t *testing.T) {
	for _, key := range []string{"POSTGRES_HOST", "POSTGRES_PORT", "POSTGRES_DB", "POSTGRES_USER", "POSTGRES_PASSWORD", "REDIS_URL", "KAFKA_BROKERS", "KAFKA_TOPIC_RAW", "KAFKA_TOPIC_SCORED", "KAFKA_TOPIC_DLQ", "KAFKA_CONSUMER_GROUP", "KAFKA_RESULTS_GROUP", "API_PORT", "BANK_API_KEY", "JWT_SECRET", "CORS_ALLOWED_ORIGINS", "OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_SERVICE_NAME_API"} {
		t.Setenv(key, "test")
	}
	for key, value := range map[string]string{"INGESTOR_RATE_LIMIT_RPS": "10", "JWT_ACCESS_TTL": "20m", "JWT_REFRESH_TTL": "7d", "KAFKA_USERNAME": "", "KAFKA_PASSWORD": "", "KAFKA_SASL_MECHANISM": "", "FRAUD_THRESHOLD": "0.4", "AUTO_BLOCK_THRESHOLD": "", "FRAUD_SPIKE_ALERT_RATE": ""} {
		t.Setenv(key, value)
	}
	c := Load()
	if c.KafkaUsername != "" || c.KafkaPassword != "" || c.KafkaSASLMechanism != "PLAIN" || c.FraudThreshold != .4 || c.AutoBlockThreshold != .92 || c.JWTRefreshTTL != 168*time.Hour || c.JWTAccessTTL != 20*time.Minute || c.IngestorRateLimitRPS != 10 {
		t.Fatal("unexpected defaults or overrides")
	}
	t.Setenv("KAFKA_USERNAME", "test")
	t.Setenv("KAFKA_SASL_MECHANISM", "SCRAM-SHA-256")
	if c = Load(); c.KafkaUsername != "test" || c.KafkaSASLMechanism != "SCRAM-SHA-256" {
		t.Fatal("missing broker settings")
	}
}
func TestMalformedSettings(t *testing.T) {
	for name, fn := range map[string]func(){
		"missing":  func() { getEnvRequired("TEST_EMPTY") },
		"integer":  func() { getEnvIntRequired("TEST_BAD") },
		"decimal":  func() { getEnvFloat64Default("TEST_BAD", .3) },
		"duration": func() { getEnvDurationRequired("TEST_BAD") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("TEST_EMPTY", " ")
			t.Setenv("TEST_BAD", "invalid")
			defer func() {
				if recover() == nil {
					t.Fatal("configuration accepted")
				}
			}()
			fn()
		})
	}
}
