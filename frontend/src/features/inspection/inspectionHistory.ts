import {
  api,
  type InspectionDebugProgress,
  type InspectionDebugStep,
  type InspectionRun,
  type ExecutionEvidence
} from '../../lib/api';

function pending(step: InspectionDebugStep) {
  return step.type.endsWith('.requested') || step.type === 'model.started';
}

export function mergeDebugSteps(
  previous: InspectionDebugStep[],
  next: InspectionDebugProgress
) {
  const steps = previous.filter((s) => s.type !== 'report');
  let draft = previous.find((s) => s.type === 'report');
  for (const step of next.steps) {
    if (step.type === 'report') {
      draft = step;
      continue;
    }
    if (step.type === 'model.started') draft = undefined;
    if (
      step.sequence !== undefined &&
      steps.some((s) => s.sequence === step.sequence)
    )
      continue;
    if (
      step.type.endsWith('.completed') ||
      step.type.endsWith('.failed') ||
      step.type.endsWith('.cancelled')
    ) {
      const kind = step.type.split('.')[0];
      const index = steps.findIndex(
        (s) =>
          pending(s) &&
          s.type.startsWith(kind + '.') &&
          (kind === 'model'
            ? s.iteration === step.iteration
            : step.call_id
              ? s.call_id === step.call_id && s.iteration === step.iteration
              : !s.call_id && s.tool === step.tool)
      );
      if (index >= 0) {
        const start = steps[index];
        const elapsed =
          step.at && start.at
            ? Math.max(0, Date.parse(step.at) - Date.parse(start.at))
            : undefined;
        steps[index] = {
          ...start,
          ...step,
          sequence: start.sequence,
          at: start.at,
          text: start.text || step.text,
          output:
            step.output ||
            (step.type === 'model.failed' ? step.text : undefined),
          duration_ms: step.duration_ms ?? elapsed
        };
        continue;
      }
    }
    steps.push(step);
  }
  if (next.status === 'running' && draft) steps.push(draft);
  if (next.status !== 'running' && next.status !== 'queued') {
    return steps.map((s) =>
      pending(s) ? { ...s, type: s.type.split('.')[0] + '.interrupted' } : s
    );
  }
  return steps;
}

export function activeRun(run: InspectionRun) {
  return run.status === 'queued' || run.status === 'running';
}

export function mergeRuns(
  current: InspectionRun[],
  updates: InspectionRun[],
  removed: string[] = []
) {
  const byId = new Map(current.map((run) => [run.id, run]));
  for (const id of removed) byId.delete(id);
  for (const run of updates) {
    const previous = byId.get(run.id);
    if (previous && !activeRun(previous) && activeRun(run)) continue;
    // Late list responses must not replace requested details. Open runs poll in full.
    if (run.summary && previous && !previous.summary) continue;
    byId.set(run.id, run);
  }
  return [...byId.values()].sort(
    (left, right) =>
      Date.parse(right.window_start) - Date.parse(left.window_start)
  );
}

export async function readActiveRuns(
  scope: string,
  runs: InspectionRun[],
  signal: AbortSignal
) {
  const active = runs.filter(activeRun);
  const updates: InspectionRun[] = [];
  for (const summary of [false, true]) {
    const ids = active
      .filter((run) => Boolean(run.summary) === summary)
      .map((run) => run.id);
    for (let i = 0; i < ids.length; i += 50) {
      signal.throwIfAborted();
      const page = await api.inspectionRuns(scope, {
        summary,
        runIds: ids.slice(i, i + 50),
        signal
      });
      updates.push(...page.items);
    }
  }
  const returned = new Set(updates.map((run) => run.id));
  return {
    updates,
    removed: active.map((run) => run.id).filter((id) => !returned.has(id))
  };
}

export async function readEvidenceDirectory(
  run: Pick<InspectionRun, 'execution_ids'>,
  signal: AbortSignal
) {
  const entries: ExecutionEvidence[] = [];
  for (const executionId of new Set(run.execution_ids)) {
    let cursor: string | undefined;
    do {
      signal.throwIfAborted();
      const page = await api.executionEvidencePage(executionId, cursor, signal);
      entries.push(...page.items);
      cursor = page.next ?? undefined;
    } while (cursor);
  }
  return entries;
}
