package engine

import (
	"fmt"
	"net/url"
)

// AttemptExecutionID keeps a logical run stable while each physical execution
// (including a replay of a whole workflow) owns a separate event stream.
func AttemptExecutionID(kind, runID string, attempt int, node string, nodeAttempt int) string {
	return fmt.Sprintf("%s:%s:%d:%s:%d", kind, url.QueryEscape(runID), max(1, attempt), url.QueryEscape(node), max(1, nodeAttempt))
}
