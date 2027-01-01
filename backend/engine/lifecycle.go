package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"opsseek/backend/observability"
)

// executionLifecycle owns the event and evidence bookkeeping shared by one
// Runtime.Execute call. Keeping this state together prevents the execution
// pipeline from coordinating several unrelated locks and closures inline.
type executionLifecycle struct {
	runtime   *Runtime
	ctx       context.Context
	request   *Request
	startedAt time.Time

	originalSink EventSink
	sequence     atomic.Int64
	eventMu      sync.Mutex
	delta        Event
	deltaText    strings.Builder
	lastDelta    time.Time
	deltaTimer   *time.Timer
	sinkErrMu    sync.Mutex
	sinkErr      error
	evidenceMu   sync.Mutex
	evidenceErr  error
	evidence     []EvidenceReference
	trace        *observability.ExecutionTrace
	iteration    int
}

func newExecutionLifecycle(ctx context.Context, runtime *Runtime, request *Request) *executionLifecycle {
	lifecycle := &executionLifecycle{
		runtime: runtime, ctx: ctx, request: request, startedAt: time.Now(),
		originalSink: request.EventSink,
		evidence:     append([]EvidenceReference(nil), request.EvidenceReferences...),
	}
	lifecycle.ctx = context.WithValue(ctx, delegatedEvidenceContextKey{}, lifecycle.addDelegatedEvidence)
	request.EventSink = lifecycle.emit
	lifecycle.configureEvidenceSink()
	return lifecycle
}

func (l *executionLifecycle) configureEvidenceSink() {
	if l.request.RequireEvidenceStorage && l.request.EvidenceSink == nil {
		if store, ok := l.runtime.store.(EvidenceStore); ok {
			l.request.EvidenceSink = func(ctx context.Context, observation ToolObservation) (string, error) {
				return store.SaveExecutionEvidence(ctx, l.request.ExecutionID, l.request.ScopeID, observation)
			}
		}
	}
	if l.request.EvidenceSink == nil {
		return
	}

	originalSink := l.request.EvidenceSink
	l.request.EvidenceSink = func(ctx context.Context, observation ToolObservation) (string, error) {
		started := time.Now()
		id, err := originalSink(ctx, observation)
		duration := time.Since(started)
		if err == nil && strings.TrimSpace(id) == "" {
			err = errors.New("evidence storage returned no ID")
		}
		payload := map[string]any{
			"call_id": observation.CallID, "tool": observation.ToolName,
			"call_sequence": observation.CallSequence, "status": observation.Status,
			"partial": observation.Result.Truncated, "error_code": observation.ErrorCode,
			"observation_id": observation.ObservationID, "duration_us": duration.Microseconds(),
		}
		if err != nil {
			l.evidenceMu.Lock()
			l.evidenceErr = errors.Join(l.evidenceErr, err)
			l.evidenceMu.Unlock()
			payload["error_code"] = "evidence_storage"
			payload["error"] = "证据保存失败"
			_ = l.emit(Event{Type: "evidence.failed", Status: StatusRunning, Payload: payload})
			return "", err
		}
		l.addEvidence([]EvidenceReference{evidenceReference(id, observation)})
		payload["evidence_id"] = id
		return id, l.emit(Event{Type: "evidence.recorded", Status: StatusRunning, Payload: payload})
	}
}

func (l *executionLifecycle) addDelegatedEvidence(items []EvidenceReference) {
	l.addEvidence(items)
	if l.request.Context.TrackTargetStates && l.request.Context.coverage != nil {
		for _, e := range items {
			if e.Type == "tool" && e.ResourceID != "" {
				l.request.Context.coverage.observe(ToolObservation{Target: e.Target, ResourceID: e.ResourceID, ToolName: e.Source, Status: e.Status, EvidenceID: e.ID, ErrorCode: e.ErrorCode, Result: ToolResult{Truncated: e.Partial}})
			}
		}
	}
}

func (l *executionLifecycle) addEvidence(items []EvidenceReference) {
	l.evidenceMu.Lock()
	l.evidence = append(l.evidence, items...)
	l.evidenceMu.Unlock()
}

func (l *executionLifecycle) evidenceSnapshot() ([]EvidenceReference, error) {
	l.evidenceMu.Lock()
	defer l.evidenceMu.Unlock()
	return append([]EvidenceReference(nil), l.evidence...), l.evidenceErr
}

func (l *executionLifecycle) firstSinkError() error {
	l.sinkErrMu.Lock()
	defer l.sinkErrMu.Unlock()
	return l.sinkErr
}

func (l *executionLifecycle) recordSinkError(err error) {
	if err == nil {
		return
	}
	l.sinkErrMu.Lock()
	if l.sinkErr == nil {
		l.sinkErr = err
	}
	l.sinkErrMu.Unlock()
}

func (l *executionLifecycle) emit(event Event) error {
	l.eventMu.Lock()
	defer l.eventMu.Unlock()

	// Deliver the first delta immediately. Coalesce bursts before both
	// persistence sinks, flushing before any other lifecycle event.
	if event.Type == "assistant.delta" && (l.request.Purpose == PurposeDiagnosis || l.request.PreferStream) {
		text, _ := event.Payload["text"].(string)
		if text != "" {
			if l.deltaText.Len() == 0 {
				l.delta = event
			}
			l.deltaText.WriteString(text)
			if remaining := 50*time.Millisecond - time.Since(l.lastDelta); l.deltaText.Len() < 1024 && remaining > 0 {
				// A quiet provider must not hold an already received chunk until its next token.
				if l.deltaTimer == nil {
					l.deltaTimer = time.AfterFunc(remaining, l.flushDelta)
				}
				return nil
			}
			return l.flushDeltaLocked()
		}
	}
	if err := l.flushDeltaLocked(); err != nil {
		return err
	}
	event.normalizeProgress()
	if event.Type == "model.started" {
		l.lastDelta = time.Time{}
	}
	return l.publish(event)
}

func (l *executionLifecycle) flushDelta() {
	l.eventMu.Lock()
	defer l.eventMu.Unlock()
	_ = l.flushDeltaLocked() // publish records failures for finalization.
}

func (l *executionLifecycle) flushDeltaLocked() error {
	if l.deltaText.Len() == 0 {
		return nil
	}
	if l.deltaTimer != nil {
		l.deltaTimer.Stop()
		l.deltaTimer = nil
	}
	event := l.delta
	event.Payload["text"] = l.deltaText.String()
	l.deltaText.Reset()
	l.delta = Event{}
	l.lastDelta = time.Now()
	return l.publish(event)
}

func (l *executionLifecycle) publish(event Event) error {
	if event.ExecutionID == "" {
		event.ExecutionID = l.request.ExecutionID
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now().UTC()
	}
	event.ScopeID, event.ActorID = l.request.ScopeID, l.request.ActorID
	if event.Sequence <= 0 {
		event.Sequence = l.sequence.Add(1)
	} else {
		for {
			current := l.sequence.Load()
			next := event.Sequence
			if next <= current {
				next = current + 1
			}
			if l.sequence.CompareAndSwap(current, next) {
				event.Sequence = next
				break
			}
		}
	}
	if event.Payload == nil {
		event.Payload = make(map[string]any)
	}
	event.normalizeProgress()
	if event.Type == "model.started" {
		l.iteration, _ = event.Payload["iteration"].(int)
	} else if l.iteration > 0 && event.Payload["iteration"] == nil && (event.Type == "assistant.completed" || event.Payload["activation"] == "on_demand") {
		event.Payload["iteration"] = l.iteration
	}
	if l.trace != nil {
		l.trace.Event(l.ctx, event.Type, event.Payload)
	}
	// Runtime owns the execution clock. Always replace a nested runner's
	// relative value so persisted and streamed events share one time base.
	event.Payload["elapsed_ms"] = time.Since(l.startedAt).Milliseconds()
	if event.Payload["error_code"] == "evidence_access" {
		event.Payload["answer_unverified"] = true
	}

	var persistenceErr error
	if l.runtime.store != nil {
		persistCtx, cancel := context.WithTimeout(context.WithoutCancel(l.ctx), 2*time.Second)
		if err := l.runtime.store.AppendEvent(persistCtx, event); err != nil {
			persistenceErr = fmt.Errorf("persist Engine event: %w", err)
			l.recordSinkError(persistenceErr)
		}
		cancel()
	}
	if persistenceErr != nil || l.originalSink == nil {
		return persistenceErr
	}
	if err := l.originalSink(event); err != nil {
		l.recordSinkError(err)
		return err
	}
	return persistenceErr
}
