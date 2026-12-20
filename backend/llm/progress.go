package llm

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

// One idle deadline per provider request. SSE pings do not count as progress.
type providerWatch struct {
	timer   *time.Timer
	timeout time.Duration
	cancel  context.CancelCauseFunc
}

func watchProvider(parent context.Context, client *http.Client) (context.Context, *providerWatch) {
	ctx, cancel := context.WithCancelCause(parent)
	timeout := defaultProviderTimeout
	if transport, ok := client.Transport.(*http.Transport); ok && transport != nil && transport.ResponseHeaderTimeout > 0 {
		timeout = transport.ResponseHeaderTimeout
	}
	w := &providerWatch{timeout: timeout, cancel: cancel}
	w.timer = time.AfterFunc(timeout, func() { cancel(errors.New("provider response idle timeout")) })
	return ctx, w
}
func (w *providerWatch) progress() { w.timer.Reset(w.timeout) }
func (w *providerWatch) stop()     { w.timer.Stop(); w.cancel(nil) }

func checkStopReason(reason string) error {
	switch reason {
	case "length", "max_tokens", "model_context_window_exceeded":
		return errors.New("model response truncated at token limit")
	case "content_filter", "refusal":
		return errors.New("model response blocked by provider")
	case "", "stop", "end_turn", "stop_sequence", "tool_use", "tool_calls", "function_call":
		return nil
	default:
		return errors.New("unexpected model stop reason")
	}
}

// Preserve formatting in output, but only meaningful tokens extend the idle deadline.
func streamProgress(progress func(), parts ...string) {
	for _, part := range parts {
		if strings.TrimSpace(part) != "" {
			progress()
			return
		}
	}
}

const maxStreamBytes = 32 << 20
