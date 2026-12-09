package dto

import "time"

type FunctionResponse struct {
	ID     string `json:"id"`
	ARN    string `json:"arn"`
	Sha256 string `json:"sha256"`

	Name        string `json:"name"`
	Description string `json:"description"`
	Runtime     string `json:"runtime"`
	Handler     string `json:"handler"`
	TimeoutMS   int    `json:"timeout_ms"`
	MemoryMb    int    `json:"memory_mb"`
	UploadURL   string `json:"upload_url"`
}

type CreatePresignedURLResponse struct {
	UploadURL string `json:"upload_url"`
}

type RuntimeMetrics struct {
	SchemaVersion    int      `json:"schema_version"`
	RuntimeVersion   string   `json:"runtime_version"`
	InvocationID     string   `json:"invocation_id"`
	FunctionID       string   `json:"function_id"`
	Outcome          string   `json:"outcome"`
	ConfiguredMemMiB int      `json:"configured_mem_mib"`
	ExecMs           float64  `json:"exec_ms"`
	InitMs           float64  `json:"init_ms"`
	CPUMs            *float64 `json:"cpu_ms"`
	PeakMemMiB       *float64 `json:"peak_mem_mib"`
	ResponseBytes    int64    `json:"response_bytes"`
	Isolation        string   `json:"isolation"`
}

type RuntimeStatusMetricsRequest struct {
	RunID           string          `json:"run_id"`
	Step            string          `json:"step"`
	Status          string          `json:"status"`
	DurationSeconds float64         `json:"duration_seconds"`
	Error           string          `json:"error,omitempty"`
	Metadata        map[string]any  `json:"metadata,omitempty"`
	Metrics         *RuntimeMetrics `json:"metrics"`
}

type LambdaUsageMetrics struct {
	EventID          string    `json:"event_id"`
	OwnerID          string    `json:"owner_id"`
	FunctionID       string    `json:"function_id"`
	FunctionVersion  string    `json:"function_version"`
	InvokedAt        time.Time `json:"invoked_at"`
	Outcome          string    `json:"outcome"`
	ConfiguredMemMiB int       `json:"configured_mem_mib"`
	BilledMs         int64     `json:"billed_ms"`
	RuntimeExecMs    float64   `json:"runtime_exec_ms"`
	RoundTripMs      float64   `json:"round_trip_ms"`
	InitMs           *float64  `json:"init_ms,omitempty"`
	CPUMs            *float64  `json:"cpu_ms,omitempty"`
	PeakMemMiB       *float64  `json:"peak_mem_mib,omitempty"`
	ResponseBytes    int64     `json:"response_bytes"`
	RuntimeVersion   string    `json:"runtime_version"`
}

type LambdaUsageEnvelope struct {
	Code    int                `json:"code"`
	Message string             `json:"message"`
	Data    LambdaUsageMetrics `json:"data"`
}
