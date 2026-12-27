# Execution observability

OpsSeek uses OpenTelemetry as the only external tracing and metrics protocol.
Set `OPSK_OTEL_ENDPOINT` to the OTLP HTTP base URL exposed by an OpenTelemetry
Collector, Phoenix, Langfuse, or another compatible backend. The application
continues to run when the collector is unavailable.
For an endpoint that requires authentication, set `OPSK_OTEL_HEADERS` to a
comma-separated list such as `Authorization=Bearer token`.
OpsSeek appends `/v1/metrics` and `/v1/traces` to the base URL, preserving any proxy path prefix.

Each diagnosis session, inspection run, and workflow run has an execution root
span. Engine stages and model, tool, knowledge, evidence, and workflow-node
operations are child spans. Durable Engine and domain events remain in
PostgreSQL and are the source for replay, SSE, permissions, and recovery.

Stable identifiers are attached to spans so a trace can be joined back to the
business record. These include execution ID, diagnosis session or run ID,
inspection run ID, workflow run and node ID, actor, scope, provider, model,
attempt, and queue backend.

Prompts, tool arguments, retrieval results, and model output are never copied
in full into high-cardinality attributes by default. Spans contain byte count,
SHA-256 and a bounded summary. The complete, ordered payload is retained in
the existing event and evidence stores and can be opened from the execution
identifier. This keeps secrets and large responses out of telemetry while
preserving an exact debugging record.

The top-level `观测` page searches the current
user's visible diagnosis sessions, inspection runs, and workflow runs, then
loads the durable Engine events for the selected record into a three-column
trace view. The left column indexes executions, the middle column shows the
ordered orchestration, skill, expert, model, tool, retrieval, and workflow steps, and the
right column exposes the selected step's input, output, error, and metadata.
Successful evidence writes appear in their parent step's details with the
evidence ID and save duration. Failed or unpaired writes remain separate steps.
The list and stream return `summary.kind_counts` across all pages, respecting
access, scope, search, status, and time filters. Selecting types narrows the
records and summary metrics while keeping the other type counts visible.
An empty selection includes all types.
The view is backed by the same PostgreSQL event store used for SSE and
permission checks. Lists use `limit` and an opaque `cursor` ordered by creation time and ID. Pass the
last page's `boundary` as `through` to keep the loaded window live (maximum 200 records).
Each stream starts with a `snapshot`. List `delta` events contain changed items,
the complete ordered ID list, summary and continuation. Detail deltas carry only
new steps per execution sequence. A reconnect replaces local state with a fresh snapshot.
PostgreSQL LISTEN requires a session connection. Notifications wake readers on each
replica and periodic reads recover missed changes. Relative windows refresh every second.

The database baseline records the effective scope binding, build, resolved provider
and model for new executions. Historical filters use captured values. Records
without snapshots remain unclassified. The built-in skill directory is pinned
to the embedded package set.
Langfuse, Phoenix, and other
OTLP systems remain useful for cross-service trace analysis and long-term
metrics.

The execution list and its live stream accept the same creation-time filter.
Use `recent_seconds` for a rolling window recalculated on each snapshot, or
`from` and `to` for fixed RFC3339 timestamps. The picker uses local time
and includes both selected seconds. A relative day means 24 hours.
Free text can be combined with fields such as `slow provider:"Acme Cloud" model:gpt`.

For a controlled non-production debugging session, set
`OPSK_OTEL_CAPTURE_CONTENT=full`. Content is still replaced with `[redacted]`
when common credential field names are present. Full capture can produce large
spans and should be disabled again after the investigation.

The following metrics are emitted through OTLP metrics.

- `opsseek.llm.steps` counts finished steps and `opsseek.llm.step.duration` records their durations in seconds.
  Both use `purpose`, `step.kind` and `result`. Step kinds include `execution`, `skill`, `expert`,
  `model`, `tool`, `knowledge`, `evidence` and `workflow`. Filter by kind before aggregating durations because scopes overlap.
  Expert investigation spans participation from expert or group resolution through execution termination.
  Configuration resolution time is separate metadata. Each model round ends before tool execution.
  Skipped skills and unavailable libraries have distinct results. Evidence status describes persistence,
  with acquisition status in the event metadata. Names and execution IDs stay out of step metric labels.
- `opsseek.engine.slot.active`, `opsseek.engine.slot.capacity`, and
  `opsseek.engine.slot.queued`
- `opsseek.engine.slot.wait.duration` and `opsseek.execution.queue.wait.duration`
- `opsseek.execution.retries` and `opsseek.execution.lease.recoveries`
- `opsseek.llm.request.duration`, `opsseek.llm.request.input_tokens`, and
  `opsseek.llm.request.output_tokens`
- `opsseek.tool.call.duration` and `opsseek.knowledge.retrieval.duration`
- `opsseek.evidence.persist.duration` and
  `opsseek.evidence.persist.failures`

The checked-in contract baseline is [`docs/api/openapi.yaml`](../api/openapi.yaml).
`backend/httpapi/api_contract_test.go` validates the document and the common
collection envelope in CI. New stable route groups should be added to the
document before they are consumed by generated or external clients.
