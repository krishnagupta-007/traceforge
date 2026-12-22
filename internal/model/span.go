package model

import "time"

type Span struct {
	TraceID string `json:"trace_id"`
	SpanID string `json:"span_id"`
	ParentSpanID string `json:"parent_span_id,omitempty"`
	Service string `json:"service"`
	Operation string `json:"operation"`
	Status string `json:"status"`
	StartTime time.Time `json:"start_time"`
	DurationMs int64 `json:"duration_ms"`
	ErrorMessage string `json:"error_message,omitempty"`
}

type Trace struct {
	TraceID string `json:"trace_id"`
	StartTime time.Time `json:"start_time"`
	DurationMs int64 `json:"duration_ms"`
	SpanCount int `json:"span_count"`
	ErrorCount int `json:"error_count"`
	Spans []Span `json:"spans,omitempty"`
}

type Summary struct {
	TotalTraces int64 `json:"total_traces"`
	TotalSpans int64 `json:"total_spans"`
	ErrorSpans int64 `json:"error_spans"`
	AvgSpanMs float64 `json:"avg_span_ms"`
	Services []string `json:"services"`
}
