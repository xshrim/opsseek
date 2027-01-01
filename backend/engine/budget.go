package engine

import (
	"context"
	"sync/atomic"
)

type executionBudgetContextKey struct{}

type executionBudget struct {
	maxIterations    int64
	maxToolCalls     int64
	maxTokens        int64
	iterations       atomic.Int64
	toolCalls        atomic.Int64
	tokens           atomic.Int64
	reservedTokens   atomic.Int64
	parentPrompt     atomic.Int64
	observationBytes atomic.Int64
}

// InheritExecutionBudget preserves the parent's shared counters across SDK contexts.
func InheritExecutionBudget(ctx, parent context.Context) context.Context {
	if budget := executionBudgetFromContext(parent); budget != nil {
		ctx = context.WithValue(ctx, executionBudgetContextKey{}, budget)
	}
	for _, key := range []any{admissionContextKey{}, delegatedEvidenceContextKey{}} {
		if value := parent.Value(key); value != nil {
			ctx = context.WithValue(ctx, key, value)
		}
	}
	return ctx
}

// WithExecutionBudget shares the task limits across a platform-scheduled set
// of executions. Each child still goes through Runtime.Execute.
func WithExecutionBudget(ctx context.Context, budget Budget) context.Context {
	if executionBudgetFromContext(ctx) != nil {
		return ctx
	}
	budget.setDefaults()
	return context.WithValue(ctx, executionBudgetContextKey{}, newExecutionBudget(budget))
}

func newExecutionBudget(budget Budget) *executionBudget {
	return &executionBudget{
		maxIterations: int64(budget.MaxIterations),
		maxToolCalls:  int64(budget.MaxToolCalls),
		maxTokens:     budget.MaxTokens,
	}
}

// Delegates share the same counters. Leave one turn and space for the parent to review findings.
func (b *executionBudget) reserveModelTokens(prompt, output int, headroom int64) (int, func(), bool) {
	for {
		reserved := b.reservedTokens.Load()
		available := b.maxTokens - b.tokens.Load() - reserved - int64(prompt) - headroom
		if available <= 0 {
			return 0, nil, false
		}
		allowed := min(int64(output), available)
		total := int64(prompt) + allowed
		if b.reservedTokens.CompareAndSwap(reserved, reserved+total) {
			return int(allowed), func() { b.reservedTokens.Add(-total) }, true
		}
	}
}

func executionBudgetFromContext(ctx context.Context) *executionBudget {
	if ctx == nil {
		return nil
	}
	budget, _ := ctx.Value(executionBudgetContextKey{}).(*executionBudget)
	return budget
}

func (b *executionBudget) beginIteration(delegated bool) bool {
	limit := b.maxIterations
	if delegated {
		limit--
	}
	for {
		n := b.iterations.Load()
		if n >= limit {
			return false
		}
		if b.iterations.CompareAndSwap(n, n+1) {
			return true
		}
	}
}

func (r Request) delegated() bool { return r.Context.Targets != nil && r.Context.Targets.delegated }

func (b *executionBudget) addToolCall() int64 {
	return b.toolCalls.Add(1)
}

func (b *executionBudget) addTokens(count int64) int64 {
	if count <= 0 {
		return b.tokens.Load()
	}
	return b.tokens.Add(count)
}

func (b *executionBudget) exceededToolCalls() bool { return b.toolCalls.Load() > b.maxToolCalls }
func (b *executionBudget) exceededTokens() bool    { return b.tokens.Load() > b.maxTokens }

func (b *Budget) setDefaults() {
	defaults := DefaultBudget()
	if b.MaxIterations <= 0 {
		b.MaxIterations = defaults.MaxIterations
	}
	if b.MaxToolCalls <= 0 {
		b.MaxToolCalls = defaults.MaxToolCalls
	}
	if b.MaxTokens <= 0 {
		b.MaxTokens = defaults.MaxTokens
	}
	if b.MaxOutputTokens <= 0 {
		b.MaxOutputTokens = defaults.MaxOutputTokens
	}
	if b.MaxOutputBytes <= 0 {
		b.MaxOutputBytes = defaults.MaxOutputBytes
	}
	if b.Timeout <= 0 {
		b.Timeout = defaults.Timeout
	}
}

// Remaining preserves unspecified limits and refuses an exhausted budget
// before setDefaults can turn zero into a fresh allowance.
func (b Budget) Remaining(used ExecutionTotals) (Budget, bool) {
	if b.MaxTokens > 0 {
		if used.TotalTokens >= b.MaxTokens {
			return Budget{}, false
		}
		b.MaxTokens -= used.TotalTokens
	}
	if b.MaxToolCalls > 0 {
		if used.ToolCallCount >= b.MaxToolCalls {
			return Budget{}, false
		}
		b.MaxToolCalls -= used.ToolCallCount
	}
	return b, true
}
