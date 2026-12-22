import type { ObservabilityStep } from '../../lib/api';

export type FlowStep = {
  step: ObservabilityStep | null;
  depth: number;
  children: number;
  group?: string;
  parallelKind?: string;
  marker?: 'start' | 'end';
};

export function isTerminalStatus(status: string) {
  return ['succeeded', 'failed', 'cancelled'].includes(status);
}

export function formatDuration(step: ObservabilityStep) {
  if (step.duration_ms != null) return step.duration_ms + ' ms';
  if (step.started_at && step.completed_at)
    return (
      Math.max(0, Date.parse(step.completed_at) - Date.parse(step.started_at)) +
      ' ms'
    );
  return step.status === 'running' && !step.name.endsWith('.completed')
    ? '进行中'
    : '未记录';
}

export function mergeObservationSteps(
  current: ObservabilityStep[],
  incoming: ObservabilityStep[],
  replace: boolean
) {
  if (replace) return incoming;
  const steps = new Map(current.map((step) => [step.id, step]));
  for (const step of incoming) steps.set(step.id, step);
  return [...steps.values()].sort((left, right) => {
    const leftTime = left.started_at ? Date.parse(left.started_at) : 0;
    const rightTime = right.started_at ? Date.parse(right.started_at) : 0;
    return leftTime - rightTime || (left.sequence ?? 0) - (right.sequence ?? 0);
  });
}

export function flattenObservabilitySteps(
  items: ObservabilityStep[],
  collapsedIDs: ReadonlySet<string> = new Set()
): FlowStep[] {
  const byParent = new Map<string, ObservabilityStep[]>();
  const roots: ObservabilityStep[] = [];
  for (const step of items) {
    if (step.parent_id) {
      const siblings = byParent.get(step.parent_id) ?? [];
      siblings.push(step);
      byParent.set(step.parent_id, siblings);
    } else roots.push(step);
  }

  const flat: Array<{ step: ObservabilityStep; depth: number; group: string }> =
    [];
  const visited = new Set<string>();
  function visit(step: ObservabilityStep, depth: number) {
    if (visited.has(step.id)) return;
    visited.add(step.id);
    const children = byParent.get(step.id) ?? [];
    const group = step.parallel
      ? step.parent_id || step.execution_id || ''
      : '';
    flat.push({ step, depth, group });
    for (const child of children) visit(child, depth + 1);
  }
  for (const root of roots) visit(root, 0);
  for (const step of items) visit(step, 0);

  const byID = new Map(items.map((step) => [step.id, step]));
  const visible = flat.filter(({ step }) => {
    let parentID = step.parent_id;
    const parents = new Set<string>();
    while (parentID && !parents.has(parentID)) {
      parents.add(parentID);
      if (collapsedIDs.has(parentID)) return false;
      parentID = byID.get(parentID)?.parent_id;
    }
    return true;
  });
  const result: FlowStep[] = [];
  for (let index = 0; index < visible.length; index += 1) {
    const item = visible[index];
    const previous = visible[index - 1];
    const next = visible[index + 1];
    const begins = item.group && (!previous || previous.group !== item.group);
    if (begins) {
      result.push({
        step: null,
        depth: item.depth,
        children: 0,
        group: item.group,
        parallelKind: item.step.kind,
        marker: 'start'
      });
    }
    result.push({
      step: item.step,
      depth: item.depth,
      children: byParent.get(item.step.id)?.length ?? 0,
      group: item.group
    });
    const ends = item.group && (!next || next.group !== item.group);
    if (ends) {
      result.push({
        step: null,
        depth: item.depth,
        children: 0,
        group: item.group,
        parallelKind: item.step.kind,
        marker: 'end'
      });
    }
  }
  return result;
}
