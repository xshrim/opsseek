import { api, type InspectionRun, type ExecutionEvidence } from '../../lib/api';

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
  signal: AbortSignal,
  currentOnly = false
) {
  const ids = runs.filter(activeRun).map((run) => run.id);
  const updates: InspectionRun[] = [];
  for (let i = 0; i < ids.length; i += 50) {
    const batch = ids.slice(i, i + 50);
    signal.throwIfAborted();
    const page = await api.inspectionRuns(scope, {
      runIds: batch,
      signal,
      ...(currentOnly ? { currentOnly } : {})
    });
    updates.push(...page.items);
  }
  const returned = new Set(updates.map((run) => run.id));
  return { updates, removed: ids.filter((id) => !returned.has(id)) };
}

export async function readEvidenceDirectory(
  run: InspectionRun,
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
