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

  const result: FlowStep[] = [];
  const visited = new Set<string>();
  function visit(step: ObservabilityStep, depth: number) {
    if (visited.has(step.id)) return;
    visited.add(step.id);
    const children = byParent.get(step.id) ?? [];
    result.push({
      step,
      depth,
      children: children.length,
      group: step.parallel ? step.parent_id : undefined
    });
    if (collapsedIDs.has(step.id)) {
      for (const child of children) hide(child);
      return;
    }
    // Parallel markers surround whole sibling subtrees, including their evidence.
    const parallel = children.filter((child) => child.parallel);
    const marker = (type: 'start' | 'end') => {
      result.push({
        step: null,
        depth: depth + 1,
        children: 0,
        group: step.id,
        parallelKind: parallel[0].kind,
        marker: type
      });
    };
    for (const child of children) {
      if (parallel.length > 1 && child === parallel[0]) marker('start');
      visit(child, depth + 1);
      if (parallel.length > 1 && child === parallel.at(-1)) marker('end');
    }
  }
  function hide(step: ObservabilityStep) {
    if (visited.has(step.id)) return;
    visited.add(step.id);
    for (const child of byParent.get(step.id) ?? []) hide(child);
  }
  for (const root of roots) visit(root, 0);
  for (const step of items) visit(step, 0);
  return result;
}
