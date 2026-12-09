package application

import (
	"math"
	"testing"
	"time"

	"lambda/internal/domain/dto"
	"lambda/internal/domain/models"
)

func TestBuildLambdaUsageMetricsBillableOutcomes(t *testing.T) {
	fn := testBillingFunction()
	for _, outcome := range []string{"success", "error", "timeout", "oom"} {
		t.Run(outcome, func(t *testing.T) {
			runtime := testRuntimeMetrics(outcome)
			event, reason := BuildLambdaUsageMetrics(fn, runtime, time.Unix(1, 0), 200)
			if reason != "" {
				t.Fatalf("unexpected drop reason %q", reason)
			}
			if event.Outcome != outcome || event.BilledMs != 124 {
				t.Fatalf("unexpected event: %+v", event)
			}
		})
	}
}

func TestBuildLambdaUsageMetricsDropReasons(t *testing.T) {
	fn := testBillingFunction()
	cases := []struct {
		name    string
		metrics *dto.RuntimeMetrics
		reason  string
	}{
		{name: "missing", metrics: nil, reason: "missing_metrics"},
		{name: "schema", metrics: func() *dto.RuntimeMetrics { m := testRuntimeMetrics("success"); m.SchemaVersion = 2; return m }(), reason: "unsupported_schema"},
		{name: "id mismatch", metrics: func() *dto.RuntimeMetrics { m := testRuntimeMetrics("success"); m.FunctionID = "other"; return m }(), reason: "id_mismatch"},
		{name: "degraded", metrics: func() *dto.RuntimeMetrics { m := testRuntimeMetrics("success"); m.Isolation = "degraded"; return m }(), reason: "degraded_isolation"},
		{name: "init error", metrics: testRuntimeMetrics("init_error"), reason: "init_error"},
		{name: "unknown outcome", metrics: testRuntimeMetrics("other"), reason: "unknown_outcome"},
		{name: "nan", metrics: func() *dto.RuntimeMetrics { m := testRuntimeMetrics("success"); m.ExecMs = math.NaN(); return m }(), reason: "invalid_exec"},
		{name: "infinite", metrics: func() *dto.RuntimeMetrics { m := testRuntimeMetrics("success"); m.ExecMs = math.Inf(1); return m }(), reason: "invalid_exec"},
		{name: "negative", metrics: func() *dto.RuntimeMetrics { m := testRuntimeMetrics("success"); m.ExecMs = -1; return m }(), reason: "invalid_exec"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, reason := BuildLambdaUsageMetrics(fn, tc.metrics, time.Now(), 200)
			if reason != tc.reason {
				t.Fatalf("reason = %q, want %q", reason, tc.reason)
			}
		})
	}
}

func TestBuildLambdaUsageMetricsClampsAndUsesFunctionRecord(t *testing.T) {
	fn := testBillingFunction()
	fn.MemoryMb = 512
	fn.Version = "service-version"
	fn.TimeoutMS = 1000
	runtime := testRuntimeMetrics("success")
	runtime.ExecMs = 250.25
	runtime.ConfiguredMemMiB = 8192
	event, reason := BuildLambdaUsageMetrics(fn, runtime, time.Unix(2, 0), 100)
	if reason != "" {
		t.Fatalf("unexpected drop reason %q", reason)
	}
	if event.BilledMs != 100 || event.RoundTripMs != 100 {
		t.Fatalf("round-trip clamp failed: %+v", event)
	}
	if event.OwnerID != "owner-from-db" || event.ConfiguredMemMiB != 512 || event.FunctionVersion != "service-version" {
		t.Fatalf("service record was not used: %+v", event)
	}
}

func TestBuildLambdaUsageMetricsZeroAndTimeoutBound(t *testing.T) {
	fn := testBillingFunction()
	runtime := testRuntimeMetrics("success")
	runtime.ExecMs = 0
	event, reason := BuildLambdaUsageMetrics(fn, runtime, time.Now(), 0)
	if reason != "" || event.BilledMs != 1 {
		t.Fatalf("zero duration should bill 1ms; event=%+v reason=%q", event, reason)
	}

	runtime.ExecMs = 10000
	event, reason = BuildLambdaUsageMetrics(fn, runtime, time.Now().Add(time.Hour), 20000)
	if reason != "" || event.BilledMs != int64(fn.TimeoutMS)+100 {
		t.Fatalf("timeout bound failed; event=%+v reason=%q", event, reason)
	}
}

func testBillingFunction() *models.Function {
	return &models.Function{
		ID:        "function-id",
		UserID:    "owner-from-db",
		MemoryMb:  1024,
		Version:   "1",
		TimeoutMS: 1000,
	}
}

func testRuntimeMetrics(outcome string) *dto.RuntimeMetrics {
	return &dto.RuntimeMetrics{
		SchemaVersion:    1,
		RuntimeVersion:   "runtime-1",
		InvocationID:     "invocation-id",
		FunctionID:       "function-id",
		Outcome:          outcome,
		ConfiguredMemMiB: 1024,
		ExecMs:           123.1,
		InitMs:           10,
		ResponseBytes:    12,
		Isolation:        "full",
	}
}
