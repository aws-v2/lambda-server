package application

import (
	"math"
	"strings"
	"time"

	"lambda/internal/domain/dto"
	"lambda/internal/domain/models"
)

const (
	billingMinimumMs int64 = 1
	// Policy grace added to configured timeout when capping billable time.
	billingTimeoutGraceMs float64 = 100
)

// BuildLambdaUsageMetrics validates runtime measurements and applies the
// Lambda metering policy using configured values from the function record.
func BuildLambdaUsageMetrics(fn *models.Function, runtime *dto.RuntimeMetrics, invokedAt time.Time, roundTripMs float64) (*dto.LambdaUsageMetrics, string) {
	if runtime == nil {
		return nil, "missing_metrics"
	}
	if runtime.SchemaVersion != 1 {
		return nil, "unsupported_schema"
	}
	if runtime.FunctionID != fn.ID || strings.TrimSpace(runtime.InvocationID) == "" {
		return nil, "id_mismatch"
	}
	if runtime.Isolation != "full" {
		return nil, "degraded_isolation"
	}
	switch runtime.Outcome {
	case "success", "error", "timeout", "oom":
	case "init_error":
		return nil, "init_error"
	default:
		return nil, "unknown_outcome"
	}
	if !finiteNonNegative(runtime.ExecMs) || !finiteNonNegative(roundTripMs) {
		return nil, "invalid_exec"
	}
	if fn.MemoryMb <= 0 || fn.TimeoutMS < 0 {
		return nil, "invalid_function_config"
	}

	effectiveMs := math.Min(runtime.ExecMs, roundTripMs)
	timeoutBound := float64(fn.TimeoutMS) + billingTimeoutGraceMs
	effectiveMs = math.Min(effectiveMs, timeoutBound)

	// Policy: ceil fractional milliseconds and bill at least 1 ms so zero-
	// duration invocations are safe and consistently represented.
	billedMs := int64(math.Ceil(effectiveMs))
	if billedMs < billingMinimumMs {
		billedMs = billingMinimumMs
	}
	if maxBilled := int64(math.Ceil(timeoutBound)); billedMs > maxBilled {
		billedMs = maxBilled
	}

	return &dto.LambdaUsageMetrics{
		EventID:          runtime.InvocationID,
		OwnerID:          fn.UserID,
		FunctionID:       fn.ID,
		FunctionVersion:  fn.Version,
		InvokedAt:        invokedAt.UTC(),
		Outcome:          runtime.Outcome,
		ConfiguredMemMiB: fn.MemoryMb,
		BilledMs:         billedMs,
		RuntimeExecMs:    runtime.ExecMs,
		RoundTripMs:      roundTripMs,
		InitMs:           optionalFiniteNonNegative(runtime.InitMs),
		CPUMs:            optionalFinitePointer(runtime.CPUMs),
		PeakMemMiB:       optionalFinitePointer(runtime.PeakMemMiB),
		ResponseBytes:    max(runtime.ResponseBytes, 0),
		RuntimeVersion:   runtime.RuntimeVersion,
	}, ""
}

func finiteNonNegative(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0
}

func optionalFiniteNonNegative(value float64) *float64 {
	if !finiteNonNegative(value) {
		return nil
	}
	return &value
}

func optionalFinitePointer(value *float64) *float64 {
	if value == nil || !finiteNonNegative(*value) {
		return nil
	}
	copy := *value
	return &copy
}
