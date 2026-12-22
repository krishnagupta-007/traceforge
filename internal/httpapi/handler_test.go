package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/krishnagupta-007/traceforge/internal/model"
)

type memoryRepo struct {
	mu sync.RWMutex
	spans map[string]model.Span
}

func newMemoryRepo() *memoryRepo { return &memoryRepo{spans: map[string]model.Span{}} }

func (m *memoryRepo) SaveSpan(_ context.Context, s model.Span) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.spans[s.SpanID] = s
	return nil
}

func (m *memoryRepo) SaveSpans(ctx context.Context, spans []model.Span) error {
	for _, span := range spans {
		if err := m.SaveSpan(ctx, span); err != nil { return err }
	}
	return nil
}

func (m *memoryRepo) ListTraces(_ context.Context, limit int) ([]model.Trace, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	byID := map[string]*model.Trace{}
	for _, s := range m.spans {
		t := byID[s.TraceID]
		if t == nil { t = &model.Trace{TraceID: s.TraceID, StartTime: s.StartTime}; byID[s.TraceID] = t }
		t.SpanCount++
		if s.Status == "error" { t.ErrorCount++ }
		if s.StartTime.Before(t.StartTime) { t.StartTime = s.StartTime }
	}
	out := make([]model.Trace, 0, len(byID))
	for _, t := range byID { out = append(out, *t) }
	sort.Slice(out, func(i, j int) bool { return out[i].StartTime.After(out[j].StartTime) })
	if len(out) > limit { out = out[:limit] }
	return out, nil
}

func (m *memoryRepo) GetTrace(_ context.Context, id string) (model.Trace, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	t := model.Trace{TraceID: id, Spans: []model.Span{}}
	for _, s := range m.spans {
		if s.TraceID == id {
			t.Spans = append(t.Spans, s)
			t.SpanCount++
			if s.Status == "error" { t.ErrorCount++ }
		}
	}
	if t.SpanCount == 0 { return model.Trace{}, sql.ErrNoRows }
	sort.Slice(t.Spans, func(i, j int) bool { return t.Spans[i].StartTime.Before(t.Spans[j].StartTime) })
	return t, nil
}

func (m *memoryRepo) Summary(_ context.Context) (model.Summary, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s := model.Summary{Services: []string{}}
	services, traces := map[string]bool{}, map[string]bool{}
	for _, span := range m.spans {
		s.TotalSpans++
		traces[span.TraceID] = true
		services[span.Service] = true
		if span.Status == "error" { s.ErrorSpans++ }
	}
	s.TotalTraces = int64(len(traces))
	for name := range services { s.Services = append(s.Services, name) }
	return s, nil
}

const validSpanJSON = `{"trace_id":"trace-1","span_id":"span-1","service":"orders","operation":"POST /orders","status":"ok","start_time":"2026-12-22T10:00:00Z","duration_ms":24}`

func TestIngestSpanAcceptsValidPayload(t *testing.T) {
	repo := newMemoryRepo()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/spans", strings.NewReader(validSpanJSON))
	rec := httptest.NewRecorder()
	New(repo).Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted { t.Fatalf("want 202, got %d: %s", rec.Code, rec.Body.String()) }
	if len(repo.spans) != 1 { t.Fatalf("want one span, got %d", len(repo.spans)) }
}

func TestIngestRejectsInvalidStatus(t *testing.T) {
	body := `{"trace_id":"t","span_id":"s","service":"orders","operation":"create","status":"unknown","start_time":"2026-12-22T10:00:00Z","duration_ms":1}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/spans", strings.NewReader(body))
	rec := httptest.NewRecorder()
	New(newMemoryRepo()).Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity { t.Fatalf("want 422, got %d", rec.Code) }
}

func TestIngestRejectsUnknownFieldsAndTrailingJSON(t *testing.T) {
	for _, body := range []string{
		strings.TrimSuffix(validSpanJSON, "}") + `,"unexpected":true}`,
		validSpanJSON + ` {}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/spans", strings.NewReader(body))
		rec := httptest.NewRecorder()
		New(newMemoryRepo()).Routes().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest { t.Errorf("want 400, got %d for %s", rec.Code, body) }
	}
}

func TestIngestRejectsOversizedPayload(t *testing.T) {
	body := validSpanJSON + strings.Repeat(" ", (1<<20)+1)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/spans", strings.NewReader(body))
	rec := httptest.NewRecorder()
	New(newMemoryRepo()).Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest { t.Fatalf("want 400, got %d", rec.Code) }
}

func TestListTracesReturnsTraceCount(t *testing.T) {
	repo := newMemoryRepo()
	_ = repo.SaveSpan(context.Background(), model.Span{TraceID: "t1", SpanID: "s1", Service: "orders", Operation: "create", Status: "ok", StartTime: time.Now(), DurationMs: 10})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/traces", nil)
	rec := httptest.NewRecorder()
	New(repo).Routes().ServeHTTP(rec, req)
	var result struct { Count int `json:"count"` }
	if rec.Code != http.StatusOK { t.Fatalf("want 200, got %d", rec.Code) }
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil { t.Fatal(err) }
	if result.Count != 1 { t.Fatalf("want count 1, got %d", result.Count) }
}

func TestUnknownTraceReturns404(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/traces/missing", nil)
	rec := httptest.NewRecorder()
	New(newMemoryRepo()).Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound { t.Fatalf("want 404, got %d", rec.Code) }
}

func TestDemoTraceCreatesThreeLinkedSpans(t *testing.T) {
	repo := newMemoryRepo()
	req := httptest.NewRequest(http.MethodPost, "/api/demo/trace?fail=true", nil)
	rec := httptest.NewRecorder()
	New(repo).Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated { t.Fatalf("want 201, got %d: %s", rec.Code, rec.Body.String()) }
	var trace model.Trace
	if err := json.Unmarshal(rec.Body.Bytes(), &trace); err != nil { t.Fatal(err) }
	if trace.SpanCount != 3 || len(trace.Spans) != 3 { t.Fatalf("want 3 spans, got %d", trace.SpanCount) }
	if trace.ErrorCount != 1 { t.Fatalf("want 1 error, got %d", trace.ErrorCount) }
	var root model.Span
	for _, span := range trace.Spans {
		if span.ParentSpanID == "" { root = span; break }
	}
	if root.SpanID == "" { t.Fatal("root span is missing") }
	children := 0
	for _, span := range trace.Spans {
		if span.ParentSpanID == root.SpanID { children++ }
	}
	if children != 2 { t.Fatalf("want 2 child spans, got %d", children) }
}

func TestInvalidTraceLimitReturns400(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/traces?limit=999", nil)
	rec := httptest.NewRecorder()
	New(newMemoryRepo()).Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest { t.Fatalf("want 400, got %d", rec.Code) }
}
