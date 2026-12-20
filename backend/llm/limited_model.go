package llm

import (
	"context"
	"iter"

	"google.golang.org/adk/v2/model"
)

type limitedModel struct {
	delegate               model.LLM
	gate                   ProviderExecutionGate
	providerID             string
	concurrency, perMinute int
}

func (m *limitedModel) Name() string                     { return m.delegate.Name() }
func (m *limitedModel) Capabilities() model.Capabilities { return m.delegate.Capabilities() }
func (m *limitedModel) GenerateContent(ctx context.Context, request *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		ctx, release, err := m.gate.AcquireProviderSlot(ctx, m.providerID, m.concurrency, m.perMinute)
		if err != nil {
			yield(nil, err)
			return
		}
		defer release()
		for response, callErr := range m.delegate.GenerateContent(ctx, request, stream) {
			if !yield(response, callErr) {
				return
			}
		}
	}
}
