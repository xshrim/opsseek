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
	observationBytes atomic.Int64
}

// InheritExecutionBudget preserves the parent's shared counters across SDK contexts.
func InheritExecutionBudget(ctx, parent context.Context) context.Context {
	if budget := executionBudgetFromContext(parent); budget != nil {
		return context.WithValue(ctx, executionBudgetContextKey{}, budget)
	}
	return ctx
}

func newExecutionBudget(budget Budget) *executionBudget {
	return &executionBudget{
		maxIterations: int64(budget.MaxIterations),
		maxToolCalls:  int64(budget.MaxToolCalls),
		maxTokens:     budget.MaxTokens,
	}
}

func (b *executionBudget) remainingTokens() int64 {
	if b == nil {
		return 0
	}
	remaining := b.maxTokens - b.tokens.Load()
	if remaining < 0 {
		return 0
	}
	return remaining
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
