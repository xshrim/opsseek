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

export function formatElapsed(ms: number, unit: 'auto' | 'seconds' = 'auto') {
  if (!Number.isFinite(ms) || ms < 0) return '未记录';
  if (ms > 0 && ms < 1) return Math.max(1, Math.round(ms * 1000)) + ' 微秒';
  if (ms < 1000) return Number(ms.toFixed(2)) + ' 毫秒';
  const roundedSeconds = Math.round(ms / 10) / 100;
  if (unit === 'seconds' || roundedSeconds < 60) return roundedSeconds + ' 秒';
  const total = Math.round(ms / 1000);
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor(total / 60) % 60;
  const seconds = total % 60;
  return [
    hours && hours + ' 小时',
    minutes && minutes + ' 分',
    seconds && seconds + ' 秒'
  ]
    .filter(Boolean)
    .join(' ');
}

export function formatDuration(step: ObservabilityStep) {
  const micros = step.metadata?.duration_us;
  if (
    step.duration_ms === 0 &&
    typeof micros === 'number' &&
    micros > 0 &&
    micros < 1000
  )
    return formatElapsed(micros / 1000);
  if (step.duration_ms != null) return formatElapsed(step.duration_ms);
  if (step.started_at && step.completed_at)
    return formatElapsed(
      Date.parse(step.completed_at) - Date.parse(step.started_at)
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

// Keep failures and unpaired events visible, including during incremental updates.
export function groupSavedEvidence(rawSteps: ObservabilityStep[]) {
  const parents = new Set(
    rawSteps.filter((step) => step.kind !== 'evidence').map((step) => step.id)
  );
  const savedEvidence = new Map<string, ObservabilityStep[]>();
  const steps = rawSteps.filter((step) => {
    if (
      step.kind !== 'evidence' ||
      step.status !== 'succeeded' ||
      !step.parent_id ||
      !parents.has(step.parent_id)
    )
      return true;
    const records = savedEvidence.get(step.parent_id) ?? [];
    records.push(step);
    savedEvidence.set(step.parent_id, records);
    return false;
  });
  return { steps, savedEvidence };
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
    for (let i = 0; i < children.length;) {
      const first = children[i];
      let end = i + 1;
      if (first.parallel) {
        while (children[end]?.parallel) end++;
      }
      const parallel = end - i > 1;
      const marker = (type: 'start' | 'end') =>
        result.push({
          step: null,
          depth: depth + 1,
          children: 0,
          group: step.id,
          parallelKind: first.kind,
          marker: type
        });
      if (parallel) marker('start');
      while (i < end) visit(children[i++], depth + 1);
      if (parallel) marker('end');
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

export type FlowNode = FlowStep & { step: ObservabilityStep };
export type FlowBlock = FlowNode | { branches: FlowBlock[][] };

// Each parallel lane contains one sibling and its entire subtree.
export function diagramBlocks(rows: FlowStep[]): FlowBlock[] {
  const blocks: FlowBlock[] = [];
  const stack: {
    depth: number;
    parent: FlowBlock[];
    branches: FlowBlock[][];
  }[] = [];
  let target = blocks;
  for (const row of rows) {
    if (row.marker === 'start') {
      const branches: FlowBlock[][] = [];
      target.push({ branches });
      stack.push({ depth: row.depth, parent: target, branches });
    } else if (row.marker === 'end') {
      target = stack.pop()?.parent ?? blocks;
    } else if (row.step) {
      const fork = stack.at(-1);
      if (fork && fork.depth === row.depth) {
        target = [];
        fork.branches.push(target);
      }
      target.push({ ...row, step: row.step });
    }
  }
  return blocks;
}
