package httpapi

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/krishnagupta-007/traceforge/internal/model"
	"github.com/krishnagupta-007/traceforge/internal/store"
)

type Handler struct { repository store.Repository }

func New(repository store.Repository) *Handler { return &Handler{repository: repository} }

func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", h.health)
	mux.HandleFunc("POST /api/v1/spans", h.ingestSpan)
	mux.HandleFunc("GET /api/v1/traces", h.listTraces)
	mux.HandleFunc("GET /api/v1/traces/{traceID}", h.getTrace)
	mux.HandleFunc("GET /api/v1/summary", h.summary)
	mux.HandleFunc("POST /api/demo/trace", h.demoTrace)
	mux.Handle("/", http.FileServer(http.Dir("web")))
	return secureHeaders(mux)
}

func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	jsonResponse(w, http.StatusOK, map[string]string{"status": "ok", "service": "traceforge"})
}

func (h *Handler) ingestSpan(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var span model.Span
	if err := decoder.Decode(&span); err != nil {
		errorResponse(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if err := ensureEOF(decoder); err != nil {
		errorResponse(w, http.StatusBadRequest, "request must contain one JSON object")
		return
	}
	if err := validateSpan(span); err != nil {
		errorResponse(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err := h.repository.SaveSpan(r.Context(), span); err != nil {
		errorResponse(w, http.StatusInternalServerError, "could not persist span")
		return
	}
	jsonResponse(w, http.StatusAccepted, map[string]string{"status": "accepted", "trace_id": span.TraceID, "span_id": span.SpanID})
}

func (h *Handler) listTraces(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 200 {
			errorResponse(w, http.StatusBadRequest, "limit must be between 1 and 200")
			return
		}
		limit = n
	}
	traces, err := h.repository.ListTraces(r.Context(), limit)
	if err != nil {
		errorResponse(w, http.StatusInternalServerError, "could not list traces")
		return
	}
	jsonResponse(w, http.StatusOK, map[string]any{"traces": traces, "count": len(traces)})
}

func (h *Handler) getTrace(w http.ResponseWriter, r *http.Request) {
	trace, err := h.repository.GetTrace(r.Context(), r.PathValue("traceID"))
	if errors.Is(err, sql.ErrNoRows) {
		errorResponse(w, http.StatusNotFound, "trace not found")
		return
	}
	if errors.Is(err, context.Canceled) {
		errorResponse(w, http.StatusRequestTimeout, "request canceled")
		return
	}
	if err != nil {
		errorResponse(w, http.StatusInternalServerError, "could not load trace")
		return
	}
	jsonResponse(w, http.StatusOK, trace)
}

func (h *Handler) summary(w http.ResponseWriter, r *http.Request) {
	s, err := h.repository.Summary(r.Context())
	if err != nil {
		errorResponse(w, http.StatusInternalServerError, "could not load summary")
		return
	}
	jsonResponse(w, http.StatusOK, s)
}

func (h *Handler) demoTrace(w http.ResponseWriter, r *http.Request) {
	traceID, err := randomID()
	if err != nil {
		errorResponse(w, http.StatusInternalServerError, "could not create demo trace")
		return
	}
	rootID, err := randomID()
	if err != nil {
		errorResponse(w, http.StatusInternalServerError, "could not create demo trace")
		return
	}
	inventoryID, err := randomID()
	if err != nil {
		errorResponse(w, http.StatusInternalServerError, "could not create demo trace")
		return
	}
	paymentID, err := randomID()
	if err != nil {
		errorResponse(w, http.StatusInternalServerError, "could not create demo trace")
		return
	}

	now := time.Now().UTC()
	spans := []model.Span{
		{TraceID: traceID, SpanID: rootID, Service: "api-gateway", Operation: "POST /orders", Status: "ok", StartTime: now, DurationMs: 142},
		{TraceID: traceID, SpanID: inventoryID, ParentSpanID: rootID, Service: "inventory-service", Operation: "reserve-stock", Status: "ok", StartTime: now.Add(12 * time.Millisecond), DurationMs: 38},
		{TraceID: traceID, SpanID: paymentID, ParentSpanID: rootID, Service: "payment-service", Operation: "authorize-payment", Status: "ok", StartTime: now.Add(55 * time.Millisecond), DurationMs: 71},
	}
	if r.URL.Query().Get("fail") == "true" {
		spans[2].Status = "error"
		spans[2].ErrorMessage = "payment provider returned 502"
	}
	if err := h.repository.SaveSpans(r.Context(), spans); err != nil {
		errorResponse(w, http.StatusInternalServerError, "could not persist demo trace")
		return
	}
	trace, err := h.repository.GetTrace(r.Context(), traceID)
	if err != nil {
		errorResponse(w, http.StatusInternalServerError, "could not load generated trace")
		return
	}
	jsonResponse(w, http.StatusCreated, trace)
}

func validateSpan(s model.Span) error {
	if strings.TrimSpace(s.TraceID) == "" || len(s.TraceID) > 128 {
		return fmt.Errorf("trace_id is required (max 128 characters)")
	}
	if strings.TrimSpace(s.SpanID) == "" || len(s.SpanID) > 128 {
		return fmt.Errorf("span_id is required (max 128 characters)")
	}
	if len(s.ParentSpanID) > 128 {
		return fmt.Errorf("parent_span_id must be at most 128 characters")
	}
	if s.ParentSpanID == s.SpanID && s.ParentSpanID != "" {
		return fmt.Errorf("a span cannot be its own parent")
	}
	if strings.TrimSpace(s.Service) == "" || len(s.Service) > 120 {
		return fmt.Errorf("service is required (max 120 characters)")
	}
	if strings.TrimSpace(s.Operation) == "" || len(s.Operation) > 240 {
		return fmt.Errorf("operation is required (max 240 characters)")
	}
	if s.Status != "ok" && s.Status != "error" {
		return fmt.Errorf("status must be ok or error")
	}
	if s.StartTime.IsZero() {
		return fmt.Errorf("start_time must be an RFC3339 timestamp")
	}
	if s.DurationMs < 0 || s.DurationMs > 86400000 {
		return fmt.Errorf("duration_ms must be between 0 and 86400000")
	}
	if len(s.ErrorMessage) > 1000 {
		return fmt.Errorf("error_message must be at most 1000 characters")
	}
	if s.Status == "ok" && s.ErrorMessage != "" {
		return fmt.Errorf("error_message is only valid for error spans")
	}
	return nil
}

func ensureEOF(d *json.Decoder) error {
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return fmt.Errorf("unexpected trailing data")
	}
	return nil
}

func randomID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func jsonResponse(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func errorResponse(w http.ResponseWriter, status int, message string) {
	jsonResponse(w, status, map[string]string{"error": message})
}

func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}
