package engine

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// RecoverAttempt runs under the caller's lease lock. Only physical executions
// from the lost attempt are eligible. No report, evidence or tool output is read.
func RecoverAttempt(ctx context.Context, tx pgx.Tx, owner Request, runID string, attempt int) (ExecutionTotals, error) {
	var total ExecutionTotals
	node := "main"
	switch owner.Purpose {
	case PurposeInspection:
		node = "report"
	case PurposeDiagnosis:
	default:
		return total, fmt.Errorf("unsupported attempt purpose %q", owner.Purpose)
	}
	if attempt < 1 || runID == "" {
		return total, fmt.Errorf("invalid execution attempt")
	}
	ids := make([]string, 0, MaxInvestigationTasks+1)
	for i := 0; i <= MaxInvestigationTasks; i++ {
		if i > 0 {
			node = investigationRef(i)
		}
		ids = append(ids, AttemptExecutionID(string(owner.Purpose), runID, attempt, node, 1))
	}
	// AppendEvent takes the same execution row lock. Request cancellation of
	// stale workers and include all events committed before taking the lock.
	if _, err := tx.Exec(ctx, `UPDATE engine_executions SET cancel_requested=true,updated_at=now()
 WHERE execution_id=ANY($1) AND scope_id=$2 AND actor_id=$3 AND purpose=$4 AND status='running' AND NOT cancel_requested`,
		ids, owner.ScopeID, owner.ActorID, owner.Purpose); err != nil {
		return total, err
	}
	// A retry snapshot and model.completed cover the same iteration. A
	// terminal snapshot covers all iterations of that execution, never its
	// children. Tool sequences are cumulative and exclude management calls.
	rows, err := tx.Query(ctx, `WITH samples AS (
 SELECT e.execution_id,
 CASE WHEN e.type IN ('model.completed','assistant.progress') THEN coalesce(e.payload->>'iteration',e.sequence::text) END AS turn,
 CASE WHEN e.payload->>'total_tokens' ~ '^[0-9]{1,18}$' THEN (e.payload->>'total_tokens')::bigint ELSE 0 END AS tokens,
 CASE WHEN e.type IN ('tool.requested','knowledge.requested') THEN e.payload->>'call_sequence' ELSE e.payload->>'tool_call_count' END AS calls,
 e.payload->>'estimated'='true' AS estimated
 FROM engine_executions x JOIN engine_execution_events e USING(execution_id)
 WHERE x.execution_id=ANY($1) AND x.scope_id=$2 AND x.actor_id=$3 AND x.purpose=$4
 AND (e.type IN ('model.completed','execution.completed','execution.failed','execution.cancelled')
 OR (e.type='assistant.progress' AND e.payload->>'kind'='model_retry_wait')
 OR (e.type IN ('tool.requested','knowledge.requested') AND e.payload->>'activity' IS DISTINCT FROM 'engine-context'))
 ), turns AS (
 SELECT execution_id,turn,max(tokens) AS tokens,bool_or(estimated) AS estimated,
 max(CASE WHEN calls ~ '^[0-9]{1,9}$' THEN calls::int ELSE 0 END) AS calls
 FROM samples GROUP BY execution_id,turn
 )
 SELECT execution_id,greatest(max(tokens) FILTER(WHERE turn IS NULL),sum(tokens) FILTER(WHERE turn IS NOT NULL)),
 max(calls),coalesce(bool_or(estimated),false)
 FROM turns GROUP BY execution_id ORDER BY array_position($1::text[],execution_id)`, ids, owner.ScopeID, owner.ActorID, owner.Purpose)
	if err != nil {
		return total, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var tokens int64
		var calls int
		var estimated bool
		if err := rows.Scan(&id, &tokens, &calls, &estimated); err != nil {
			return ExecutionTotals{}, err
		}
		total.ExecutionIDs = append(total.ExecutionIDs, id)
		total.TotalTokens += tokens
		total.ToolCallCount += calls
		total.Estimated = total.Estimated || estimated
	}
	return total, rows.Err()
}
