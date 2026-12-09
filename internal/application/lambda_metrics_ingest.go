package application

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"lambda/internal/domain/dto"
	"lambda/internal/metrics"
	"lambda/internal/utils/logger"

	"go.uber.org/zap"
)

func (h *InvokeService) IngestRuntimeMetrics(ctx context.Context, functionID string, req dto.RuntimeStatusMetricsRequest) error {
	fn, err := h.DB.GetFunctionByID(functionID)
	if err != nil {
		return fmt.Errorf("load function record: %w", err)
	}
	if fn.UserID == "" {
		return fmt.Errorf("function owner is missing")
	}

	if req.Metrics == nil {
		metrics.RecordLambdaMetricsDropped("missing_metrics")
		logger.Log.Warn("Lambda runtime status omitted metrics",
			zap.String("function_id", fn.ID),
		)
		return nil
	}
	if req.Metrics.ConfiguredMemMiB != fn.MemoryMb {
		logger.Log.Warn("runtime configured memory differs from function record",
			zap.String("function_id", fn.ID),
			zap.Int("runtime_configured_mem_mib", req.Metrics.ConfiguredMemMiB),
			zap.Int("configured_mem_mib", fn.MemoryMb),
		)
	}

	roundTripMs := req.DurationSeconds * 1000
	if math.IsNaN(roundTripMs) || math.IsInf(roundTripMs, 0) || roundTripMs < 0 {
		metrics.RecordLambdaMetricsDropped("invalid_roundtrip")
		logger.Log.Warn("Lambda runtime status has invalid duration",
			zap.String("function_id", fn.ID),
		)
		return nil
	}
	if roundTripMs == 0 {
		roundTripMs = req.Metrics.ExecMs
	}
	if req.Metrics.ExecMs > roundTripMs {
		metrics.RecordLambdaMetricsDropped("exec_exceeds_roundtrip")
		logger.Log.Warn("runtime execution duration exceeds status duration",
			zap.String("function_id", fn.ID),
			zap.Float64("runtime_exec_ms", req.Metrics.ExecMs),
			zap.Float64("status_duration_ms", roundTripMs),
		)
	}

	eventData, reason := BuildLambdaUsageMetrics(fn, req.Metrics, time.Now().UTC(), roundTripMs)
	if reason != "" {
		metrics.RecordLambdaMetricsDropped(reason)
		logger.Log.Warn("Lambda runtime metrics dropped",
			zap.String("function_id", fn.ID),
			zap.String("reason", reason),
		)
		return nil
	}

	payload, err := json.Marshal(dto.LambdaUsageEnvelope{
		Code:    200,
		Message: "Lambda usage metrics",
		Data:    *eventData,
	})
	if err != nil {
		return fmt.Errorf("encode Lambda usage event: %w", err)
	}
	persistCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	inserted, err := h.DB.InsertLambdaBillingOutbox(persistCtx, eventData.EventID, payload)
	if err != nil {
		metrics.RecordLambdaBillingPublishFailure()
		return err
	}
	if inserted {
		metrics.RecordLambdaInvocation(eventData.Outcome, eventData.BilledMs, eventData.RuntimeExecMs, eventData.RoundTripMs)
	}
	return nil
}
