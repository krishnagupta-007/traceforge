package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/krishnagupta-007/traceforge/internal/model"
)

type Repository interface {
	SaveSpan(context.Context, model.Span) error
	SaveSpans(context.Context, []model.Span) error
	ListTraces(context.Context, int) ([]model.Trace, error)
	GetTrace(context.Context, string) (model.Trace, error)
	Summary(context.Context) (model.Summary, error)
}

type Postgres struct { db *sql.DB }

func NewPostgres(db *sql.DB) *Postgres { return &Postgres{db: db} }

const upsertSpan = `INSERT INTO spans
	(span_id, trace_id, parent_span_id, service, operation, status, start_time, duration_ms, error_message)
	VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
	ON CONFLICT (span_id) DO UPDATE SET
	parent_span_id=EXCLUDED.parent_span_id, service=EXCLUDED.service,
	operation=EXCLUDED.operation, status=EXCLUDED.status,
	start_time=EXCLUDED.start_time, duration_ms=EXCLUDED.duration_ms,
	error_message=EXCLUDED.error_message`

func (p *Postgres) SaveSpan(ctx context.Context, s model.Span) error {
	if _, err := p.db.ExecContext(ctx, upsertSpan, spanArgs(s)...); err != nil {
		return fmt.Errorf("save span: %w", err)
	}
	return nil
}

// SaveSpans persists a complete trace atomically so readers never see a partial demo trace.
func (p *Postgres) SaveSpans(ctx context.Context, spans []model.Span) error {
	if len(spans) == 0 {
		return fmt.Errorf("save spans: at least one span is required")
	}
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin span transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, span := range spans {
		if _, err := tx.ExecContext(ctx, upsertSpan, spanArgs(span)...); err != nil {
			return fmt.Errorf("save span %q: %w", span.SpanID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit spans: %w", err)
	}
	return nil
}

func spanArgs(s model.Span) []any {
	return []any{s.SpanID, s.TraceID, nullable(s.ParentSpanID), s.Service, s.Operation, s.Status, s.StartTime, s.DurationMs, nullable(s.ErrorMessage)}
}

func (p *Postgres) ListTraces(ctx context.Context, limit int) ([]model.Trace, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT trace_id, MIN(start_time),
		EXTRACT(EPOCH FROM (MAX(start_time + duration_ms * INTERVAL '1 millisecond') - MIN(start_time))) * 1000,
		COUNT(*), COUNT(*) FILTER (WHERE status='error')
		FROM spans GROUP BY trace_id ORDER BY MIN(start_time) DESC LIMIT $1`, limit)
	if err != nil { return nil, fmt.Errorf("list traces: %w", err) }
	defer rows.Close()
	result := make([]model.Trace, 0)
	for rows.Next() {
		var t model.Trace
		var duration float64
		if err := rows.Scan(&t.TraceID, &t.StartTime, &duration, &t.SpanCount, &t.ErrorCount); err != nil { return nil, fmt.Errorf("scan trace: %w", err) }
		t.DurationMs = int64(duration)
		result = append(result, t)
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("iterate traces: %w", err) }
	return result, nil
}

func (p *Postgres) GetTrace(ctx context.Context, id string) (model.Trace, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT trace_id, span_id, COALESCE(parent_span_id,''), service, operation, status, start_time, duration_ms, COALESCE(error_message,'')
		FROM spans WHERE trace_id=$1 ORDER BY start_time`, id)
	if err != nil { return model.Trace{}, fmt.Errorf("query trace: %w", err) }
	defer rows.Close()
	t := model.Trace{TraceID: id, Spans: make([]model.Span, 0)}
	var first, last time.Time
	for rows.Next() {
		var s model.Span
		if err := rows.Scan(&s.TraceID, &s.SpanID, &s.ParentSpanID, &s.Service, &s.Operation, &s.Status, &s.StartTime, &s.DurationMs, &s.ErrorMessage); err != nil { return model.Trace{}, fmt.Errorf("scan span: %w", err) }
		end := s.StartTime.Add(time.Duration(s.DurationMs) * time.Millisecond)
		if t.SpanCount == 0 || s.StartTime.Before(first) { first = s.StartTime }
		if t.SpanCount == 0 || end.After(last) { last = end }
		t.SpanCount++
		if s.Status == "error" { t.ErrorCount++ }
		t.Spans = append(t.Spans, s)
	}
	if err := rows.Err(); err != nil { return model.Trace{}, fmt.Errorf("iterate spans: %w", err) }
	if t.SpanCount == 0 { return model.Trace{}, sql.ErrNoRows }
	t.StartTime = first
	t.DurationMs = last.Sub(first).Milliseconds()
	return t, nil
}

func (p *Postgres) Summary(ctx context.Context) (model.Summary, error) {
	var s model.Summary
	err := p.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT trace_id), COUNT(*),
		COUNT(*) FILTER (WHERE status='error'), COALESCE(AVG(duration_ms),0) FROM spans`).
		Scan(&s.TotalTraces, &s.TotalSpans, &s.ErrorSpans, &s.AvgSpanMs)
	if err != nil { return model.Summary{}, fmt.Errorf("query summary: %w", err) }
	rows, err := p.db.QueryContext(ctx, "SELECT DISTINCT service FROM spans ORDER BY service")
	if err != nil { return model.Summary{}, fmt.Errorf("query services: %w", err) }
	defer rows.Close()
	s.Services = make([]string, 0)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil { return model.Summary{}, fmt.Errorf("scan service: %w", err) }
		s.Services = append(s.Services, name)
	}
	if err := rows.Err(); err != nil { return model.Summary{}, fmt.Errorf("iterate services: %w", err) }
	return s, nil
}

func nullable(value string) any { if value == "" { return nil }; return value }

var _ Repository = (*Postgres)(nil)
