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
	defaults := DefaultBudget()
	if budget.MaxIterations <= 0 {
		budget.MaxIterations = defaults.MaxIterations
	}
	if budget.MaxToolCalls <= 0 {
		budget.MaxToolCalls = defaults.MaxToolCalls
	}
	if budget.MaxTokens <= 0 {
		budget.MaxTokens = defaults.MaxTokens
	}
	return context.WithValue(ctx, executionBudgetContextKey{}, newExecutionBudget(budget))
}

func newExecutionBudget(budget Budget) *executionBudget {
	return &executionBudget{
		maxIterations: int64(budget.MaxIterations),
		maxToolCalls:  int64(budget.MaxToolCalls),
		maxTokens:     budget.MaxTokens,
	}
}

func (b *executionBudget) reserveModelTokens(prompt, output int) (int, func(), bool) {
	for {
		reserved := b.reservedTokens.Load()
		available := b.maxTokens - b.tokens.Load() - reserved - int64(prompt)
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

func (b *executionBudget) addIteration() int64 {
	return b.iterations.Add(1)
}

func (b *executionBudget) addToolCall() int64 {
	return b.toolCalls.Add(1)
}

func (b *executionBudget) addTokens(count int64) int64 {
	if count <= 0 {
		return b.tokens.Load()
	}
	return b.tokens.Add(count)
}
func (b *executionBudget) exceededIterations() bool { return b.iterations.Load() > b.maxIterations }
func (b *executionBudget) exceededToolCalls() bool  { return b.toolCalls.Load() > b.maxToolCalls }
func (b *executionBudget) exceededTokens() bool     { return b.tokens.Load() > b.maxTokens }
