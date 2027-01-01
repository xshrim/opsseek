package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"net"
	"strconv"
	"strings"
	"time"

	"opsseek/backend/observability"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

const emptyModelResponseRetries = 1
const modelRetryDelay = 2 * time.Second
const maxModelAttempts = 5

// ModelRetry describes one bounded retry before the first visible output.
type ModelRetry struct {
	Attempt int
	Err     error
	Delay   time.Duration
	Waiting bool
}

// After the first meaningful response the attempt is committed and cannot be replayed.
type retryingModel struct {
	delegate      model.LLM
	onUnpublished func(*model.LLMRequest, *genai.GenerateContentResponseUsageMetadata) error
	onRetry       func(ModelRetry) error
	retryDelay    time.Duration
}

func (m *retryingModel) Name() string { return m.delegate.Name() }

func (m *retryingModel) Capabilities() model.Capabilities { return m.delegate.Capabilities() }

func (m *retryingModel) GenerateContent(ctx context.Context, request *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		emptyRetries := 0
		for attempt := 1; attempt <= maxModelAttempts; attempt++ {
			visible, final := false, false
			var leading []*model.LLMResponse
			var streamed strings.Builder
			textOnly := true
			var requestErr error
			var sample modelTurnState
			for response, err := range m.delegate.GenerateContent(ctx, request, stream) {
				if !visible && response != nil {
					sample.observeUsage(response.UsageMetadata, response.Partial)
				}
				if err != nil {
					requestErr = err
					break
				}
				if response == nil {
					continue
				}
				if response.ErrorCode != "" || response.ErrorMessage != "" {
					requestErr = fmt.Errorf("%s: %s", response.ErrorCode, response.ErrorMessage)
					break
				}
				meaningful := modelResponseHasMeaningfulContent(response)
				if textOnly && !meaningful && visible && !final && !response.Partial && (response.TurnComplete || response.UsageMetadata != nil) && streamed.Len() > 0 {
					// ADK records only a final response containing the aggregate.
					complete := *response
					complete.Content = genai.NewContentFromText(streamed.String(), genai.RoleModel)
					complete.TurnComplete = true
					response = &complete
				} else if !meaningful {
					if !response.Partial || !modelResponseHasText(response) {
						continue
					}
					if !visible {
						if len(leading) < 32 {
							leading = append(leading, response)
						}
						continue
					}
				}
				if !visible && response.Partial {
					for _, prefix := range leading {
						for _, part := range prefix.Content.Parts {
							if part != nil && !part.Thought {
								streamed.WriteString(part.Text)
							}
						}
						if !yield(prefix, nil) {
							return
						}
					}
				}
				if response.Partial && response.Content != nil {
					for _, part := range response.Content.Parts {
						if part == nil {
							continue
						}
						if part.FunctionCall != nil || part.FunctionResponse != nil || part.ToolCall != nil || part.ToolResponse != nil || part.ExecutableCode != nil || part.CodeExecutionResult != nil || part.InlineData != nil || part.FileData != nil {
							textOnly = false
						}
						if !part.Thought {
							streamed.WriteString(part.Text)
						}
					}
				}
				visible = true
				final = !response.Partial
				if !yield(response, nil) {
					return
				}
			}
			// A provider can bill a request even if no visible answer was
			// produced. Frames forwarded to ADK are settled by the loop instead.
			if !visible && sample.usage != nil && m.onUnpublished != nil {
				if err := m.onUnpublished(request, sample.usage); err != nil {
					yield(nil, err)
					return
				}
			}
			if requestErr == nil && visible && !final {
				requestErr = io.ErrUnexpectedEOF
			}
			if requestErr != nil {
				if ctx.Err() != nil {
					yield(nil, ctx.Err())
					return
				}
				if visible || attempt == maxModelAttempts || !retryableModelError(requestErr) {
					yield(nil, requestErr)
					return
				}
				if err := m.retry(ctx, attempt, requestErr); err != nil {
					yield(nil, err)
					return
				}
				continue
			}
			if visible {
				return
			}
			if emptyRetries >= emptyModelResponseRetries || ctx.Err() != nil {
				return
			}
			emptyRetries++
			if attempt == maxModelAttempts {
				yield(nil, errors.New("model returned no usable response after bounded retries"))
				return
			}
			if retryErr := m.retry(ctx, attempt, errors.New("模型未返回可展示内容")); retryErr != nil {
				yield(nil, retryErr)
				return
			}
		}
	}
}

func (m *retryingModel) retry(ctx context.Context, attempt int, cause error) error {
	observability.RecordExecutionRetry(ctx, "model")
	delay := m.retryDelay
	if delay <= 0 {
		delay = modelRetryDelay * time.Duration(1<<min(attempt-1, 4))
	}
	if upstreamDelay := retryAfter(cause); upstreamDelay > delay {
		delay = upstreamDelay
	}
	if m.onRetry != nil {
		if err := m.onRetry(ModelRetry{Attempt: attempt, Err: cause, Delay: delay, Waiting: true}); err != nil {
			return err
		}
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
	}
	if m.onRetry != nil {
		if err := m.onRetry(ModelRetry{Attempt: attempt, Err: cause, Delay: delay}); err != nil {
			return err
		}
	}
	return nil
}

func retryableModelError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if errors.Is(err, io.EOF) {
		return true
	}
	var networkErr net.Error
	if errors.As(err, &networkErr) {
		return true
	}
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "eof") {
		return true
	}
	for _, code := range []string{"status 408", "status 409", "status 425", "status 429", "status 500", "status 502", "status 503", "status 504"} {
		if strings.Contains(message, code) {
			return true
		}
	}
	return strings.Contains(message, "connection reset") || strings.Contains(message, "temporarily unavailable") || strings.Contains(message, "unexpected eof")
}

func retryAfter(err error) time.Duration {
	var value interface{ RetryAfter() time.Duration }
	if errors.As(err, &value) {
		return min(value.RetryAfter(), time.Minute)
	}
	message := err.Error()
	marker := strings.Index(strings.ToLower(message), "retry-after=")
	if marker < 0 {
		return 0
	}
	raw := strings.Fields(message[marker+len("retry-after="):])
	if len(raw) == 0 {
		return 0
	}
	seconds, e := strconv.Atoi(strings.Trim(raw[0], ",;"))
	if e != nil || seconds < 0 {
		return 0
	}
	return min(time.Duration(seconds)*time.Second, time.Minute)
}

func modelResponseHasMeaningfulContent(response *model.LLMResponse) bool {
	if response == nil || response.Content == nil {
		return false
	}
	for _, part := range response.Content.Parts {
		if part == nil {
			continue
		}
		if (!part.Thought && strings.TrimSpace(part.Text) != "") ||
			part.FunctionCall != nil ||
			part.FunctionResponse != nil ||
			part.CodeExecutionResult != nil ||
			part.ExecutableCode != nil ||
			part.FileData != nil ||
			part.InlineData != nil ||
			part.ToolCall != nil ||
			part.ToolResponse != nil ||
			part.AudioTranscription != nil {
			return true
		}
	}
	return false
}

func modelResponseHasText(response *model.LLMResponse) bool {
	if response == nil || response.Content == nil {
		return false
	}
	for _, part := range response.Content.Parts {
		if part != nil && !part.Thought && part.Text != "" {
			return true
		}
	}
	return false
}

var _ model.LLM = (*retryingModel)(nil)
