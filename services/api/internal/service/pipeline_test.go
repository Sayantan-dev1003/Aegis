package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Sayantan-dev1003/aegis/api/internal/model"
	"go.opentelemetry.io/otel"
)

func TestMLPayload(t *testing.T) {
	for _, tc := range []struct{ kind, channel, product, device string }{
		{"transfer", "upi", "H", "mobile device"}, {"withdrawal", "atm", "C", "mobile device"}, {"purchase", "online", "W", "desktop"},
	} {
		device := "device-7"
		b, err := buildMLPayload(&model.Transaction{ID: "t", AccountID: "a", TransactionType: tc.kind, Channel: tc.channel, Timestamp: ieeeEpoch.Add(90 * time.Second), Amount: 125.75, DeviceID: &device})
		if err != nil {
			t.Fatal(err)
		}
		var p map[string]any
		if err = json.Unmarshal(b, &p); err != nil {
			t.Fatal(err)
		}
		for k, v := range map[string]any{"TransactionID": "t", "AccountID": "a", "TransactionDT": 90.0, "TransactionAmt": 125.75, "ProductCD": tc.product, "DeviceType": tc.device, "DeviceID": device} {
			if p[k] != v {
				t.Errorf("%s: %s=%v, want %v", tc.kind, k, p[k], v)
			}
		}
	}
}
func TestRiskBoundaries(t *testing.T) {
	for score, want := range map[float64]string{0: "low", .449: "low", .45: "medium", .849: "medium", .85: "high", .949: "high", .95: "critical", 1: "critical"} {
		if got := getRiskBand(score); got != want {
			t.Errorf("%v: %s", score, got)
		}
	}
}
func TestAmountOperators(t *testing.T) {
	e := &RulesEngine{tracer: otel.Tracer("test")}
	tx := &model.Transaction{Amount: 100}
	ctx := context.Background()
	for op, want := range map[string]bool{">": false, ">=": true, "<": false, "==": true, "unknown": false} {
		e.rules = []model.Rule{{Metric: "amount", Operator: op, Value: 100, Action: "block"}}
		action, rule, err := e.Evaluate(ctx, tx)
		if err != nil || (rule != nil) != want || (action == "block") != want {
			t.Errorf("%s: %s %v", op, action, err)
		}
	}
}
func TestRulesSkipInvalidWindows(t *testing.T) {
	bad := "oops"
	e := &RulesEngine{tracer: otel.Tracer("test")}
	tx := &model.Transaction{Amount: 101}
	if a, r, err := e.Evaluate(context.Background(), tx); err != nil || a != "" || r != nil {
		t.Fatal(a, r, err)
	}
	e.rules = []model.Rule{{Metric: "velocity"}, {Metric: "velocity", Window: &bad}, {Metric: "unsupported"}, {Metric: "amount", Value: 100, Operator: ">", Action: "flag"}}
	if a, _, err := e.Evaluate(context.Background(), tx); err != nil || a != "flag" {
		t.Fatal(a, err)
	}
}
func TestRulePriorityAndWindows(t *testing.T) {
	for i, r := range []model.Rule{{Action: "block"}, {Name: "VIP"}, {Name: "takeover"}, {Name: "AML"}, {Name: "other"}} {
		if getRulePriority(r) != []int{0, 20, 30, 40, 50}[i] {
			t.Errorf("priority %s", r.Name)
		}
	}
	for w, d := range map[string]time.Duration{"1d": 24 * time.Hour, "5m": 5 * time.Minute} {
		if got, err := parseWindow(w); err != nil || got != d {
			t.Fatal(w, got, err)
		}
	}
	if _, err := parseWindow("bad"); err == nil {
		t.Fatal("invalid days accepted")
	}
}
