import { currentDiagnosisEvents } from './diagnosisSession';
export function diagnosisStatusLabel(status: string) {
  const labels: Record<string, string> = {
    queued: '排队中',
    planning: '规划中',
    collecting: '采集中',
    analyzing: '分析中',
    answering: '回答中',
    generating: '正在生成回答',
    succeeded: '已完成',
    failed: '失败',
    cancelled: '已取消',
    skipped: '已跳过',
    warning: '需核验'
  };
  return labels[status] ?? status;
}

export function diagnosisApplicationRuntimeLabel(runtimeKind: string) {
  const labels: Record<string, string> = {
    virtual_machine: '虚拟机',
    containerized: '容器化',
    cloud_native: '云原生',
    host: '虚拟机',
    vm: '虚拟机',
    container: '容器化',
    docker: '容器化',
    kubernetes: '云原生'
  };
  const normalized = String(runtimeKind ?? '')
    .trim()
    .toLowerCase();
  return labels[normalized] ?? (normalized || '未知');
}

export function diagnosisDuration(start: string, end?: string) {
  const begin = new Date(start).getTime();
  const finish = end ? new Date(end).getTime() : Date.now();
  if (!Number.isFinite(begin) || !Number.isFinite(finish)) return '—';
  const seconds = Math.max(0, Math.round((finish - begin) / 1000));
  return seconds < 60
    ? `${seconds}s`
    : `${Math.floor(seconds / 60)}m ${seconds % 60}s`;
}

export function diagnosisMilliseconds(value: unknown, fallback = 0) {
  const milliseconds = Number(value);
  return Number.isFinite(milliseconds) && milliseconds >= 0
    ? milliseconds
    : fallback;
}

export function diagnosisDurationMilliseconds(milliseconds: number) {
  if (!Number.isFinite(milliseconds) || milliseconds < 0) return '—';
  return milliseconds < 1000
    ? `${Math.max(1, Math.round(milliseconds))}ms`
    : `${(milliseconds / 1000)
        .toFixed(milliseconds >= 10000 ? 1 : 2)
        .replace(/\.0+$/, '')
        .replace(/(\.\d)0$/, '$1')}s`;
}

export function diagnosisActionLabel(item: {
  label?: string;
  tool?: string;
  purpose?: string;
}) {
  const label =
    item.label ||
    (item.tool === 'diagnosis_investigate'
      ? '并行调查任务'
      : item.tool
        ? `调用工具 ${item.tool}`
        : '执行动作');
  return item.purpose ? `${label} · ${item.purpose}` : label;
}

export function diagnosisProcessActionCount(
  snapshot: DiagnosisSnapshot | null
) {
  if (!snapshot) return 0;
  return currentDiagnosisEvents(snapshot).filter(
    (event) =>
      event.type === 'tool.completed' ||
      event.type === 'tool.failed' ||
      event.type === 'knowledge.completed' ||
      event.type === 'knowledge.failed'
  ).length;
}

export function diagnosisProcessDuration(snapshot: DiagnosisSnapshot | null) {
  if (!snapshot) return '—';
  const events = [...currentDiagnosisEvents(snapshot)].sort(
    (a, b) => a.id - b.id
  );
  const started = events.find((event) => event.type === 'execution.started');
  if (!started) return '—';
  const finished = [...events]
    .reverse()
    .find(
      (event) =>
        event.type === 'execution.completed' ||
        event.type === 'execution.failed' ||
        event.type === 'execution.cancelled' ||
        event.type === 'report.ready'
    );
  return diagnosisDuration(started.created_at, finished?.created_at);
}
import type { DiagnosisCausalChain, DiagnosisSnapshot } from '../../lib/api';

export function diagnosisCausalNodes(chain: DiagnosisCausalChain) {
  const nodes = new Map(chain.nodes.map((node) => [node.id, node]));
  const incoming = new Set(chain.links.map((link) => link.to));
  const ordered: typeof chain.nodes = [];
  const seen = new Set<string>();
  const visit = (id: string) => {
    if (seen.has(id)) return;
    const node = nodes.get(id);
    if (!node) return;
    seen.add(id);
    ordered.push(node);
    for (const link of chain.links.filter((item) => item.from === id))
      visit(link.to);
  };
  for (const node of chain.nodes) if (!incoming.has(node.id)) visit(node.id);
  for (const node of chain.nodes) visit(node.id);
  return ordered;
}

export function diagnosisCausalEvidenceIDs(
  chain: DiagnosisCausalChain,
  nodeID: string
) {
  const node = chain.nodes.find((item) => item.id === nodeID);
  const related = chain.links.filter(
    (item) => item.from === nodeID || item.to === nodeID
  );
  return [
    ...new Set([
      ...(node?.evidence_ids ?? []),
      ...related.flatMap((item) => item.evidence_ids ?? [])
    ])
  ];
}

export type DiagnosisAction = {
  id: string;
  icon: 'lucide:Wrench' | 'lucide:BookOpen';
  title: string;
  status: string;
  duration: string;
  input: string;
  output: string;
  created_at: string;
  updated_at: string;
  tool: string;
  resourceID: string;
  callID: string;
};

export type DiagnosisActionGroup = {
  id: string;
  title: string;
  status: string;
  duration: string;
  children: DiagnosisAction[];
};

export function diagnosisActionData(
  snapshot: DiagnosisSnapshot
): DiagnosisActionGroup[] {
  const events = [...currentDiagnosisEvents(snapshot)].sort(
    (a, b) => a.id - b.id
  );
  const titleForTool = (name: string) => {
    const titles: Record<string, string> = {
      prometheus_query_metrics: '查询监控指标',
      prometheus_get_alerts: '查询告警',
      loki_query_logs: '查询日志',
      'connector.inspect_postgresql': '检查 PostgreSQL',
      'connector.read_kubernetes': '查询 Kubernetes'
    };
    return titles[name] ?? `调用 ${name}`;
  };
  const groups: DiagnosisActionGroup[] = [];
  let currentGroup: DiagnosisActionGroup | null = null;
  let currentKnowledgeActivity = false;

  for (const event of events) {
    // A new model turn or progress summary is a user-visible boundary:
    // tool calls on either side belong to different collapsed groups.
    if (event.type === 'model.started') {
      currentGroup = null;
      currentKnowledgeActivity = false;
      continue;
    }
    if (
      event.type === 'assistant.delta' ||
      event.type === 'assistant.progress'
    ) {
      if (String(event.payload?.text ?? '').trim()) currentGroup = null;
      continue;
    }
    const knowledgeEvent = event.type.startsWith('knowledge.');
    if (currentGroup && currentKnowledgeActivity !== knowledgeEvent)
      currentGroup = null;
    currentKnowledgeActivity = knowledgeEvent;
    const lifecycle = knowledgeEvent
      ? `tool.${event.type.slice('knowledge.'.length)}`
      : event.type;
    if (!lifecycle.startsWith('tool.')) continue;
    const payload = event.payload ?? {};
    const tool = String(payload.tool ?? '');
    const resourceID = String(payload.resource_id ?? '');
    const callID = String(payload.call_id ?? payload.call_sequence ?? '');
    // Evidence bookkeeping also emits tool.completed, but it is not an
    // Engine invocation and therefore must not appear in this trace.
    const isEngineToolEvent =
      Object.prototype.hasOwnProperty.call(payload, 'resource_id') ||
      Boolean(callID);
    if (!tool || !isEngineToolEvent) continue;
    if (!currentGroup) {
      currentGroup = {
        id: `tool-group-${event.id}`,
        title: knowledgeEvent ? '知识检索' : '调用工具',
        status: '进行中',
        duration: '—',
        children: []
      };
      groups.push(currentGroup);
    }
    let action = [...currentGroup.children]
      .reverse()
      .find(
        (item) =>
          item.tool === tool &&
          item.resourceID === resourceID &&
          item.status === '进行中' &&
          (callID ? item.callID === callID : !item.callID)
      );
    if (!action) {
      action = {
        id: `tool-${event.id}`,
        icon: knowledgeEvent ? 'lucide:BookOpen' : 'lucide:Wrench',
        title: knowledgeEvent ? '检索知识' : titleForTool(tool),
        status: '进行中',
        duration: '—',
        input: diagnosisJSONText(
          payload.arguments,
          JSON.stringify({ tool, resource_id: resourceID }, null, 2)
        ),
        output: '等待工具执行结果…',
        created_at: event.created_at,
        updated_at: event.created_at,
        tool,
        resourceID,
        callID
      };
      currentGroup.children.push(action);
    }
    action.updated_at = event.created_at;
    if (Object.prototype.hasOwnProperty.call(payload, 'arguments')) {
      action.input = diagnosisJSONText(payload.arguments, action.input);
    }
    if (lifecycle === 'tool.completed') {
      action.status = '已完成';
      const duration = Number(payload.duration_ms ?? 0);
      action.duration =
        duration > 0
          ? `${Math.max(1, Math.round(duration / 1000))}s`
          : diagnosisDuration(action.created_at, event.created_at);
      action.output = diagnosisJSONText(
        payload.output,
        JSON.stringify(
          { status: 'succeeded', duration_ms: payload.duration_ms ?? 0 },
          null,
          2
        )
      );
    } else if (lifecycle === 'tool.failed') {
      action.status = '失败';
      const duration = Number(payload.duration_ms ?? 0);
      action.duration =
        duration > 0
          ? `${Math.max(1, Math.round(duration / 1000))}s`
          : diagnosisDuration(action.created_at, event.created_at);
      action.output = diagnosisJSONText(
        payload.output,
        JSON.stringify(
          { status: 'failed', error: payload.error ?? '工具调用失败' },
          null,
          2
        )
      );
    }
    const completed = currentGroup.children.every(
      (item) => item.status !== '进行中'
    );
    currentGroup.status = completed
      ? currentGroup.children.some((item) => item.status === '失败')
        ? '失败'
        : '已完成'
      : '进行中';
    currentGroup.duration = diagnosisDuration(
      currentGroup.children[0].created_at,
      action.updated_at
    );
  }
  return groups;
}

export function diagnosisHasRunningActions(snapshot: DiagnosisSnapshot | null) {
  if (
    snapshot &&
    (snapshot.session.status === 'succeeded' ||
      snapshot.session.status === 'failed' ||
      snapshot.session.status === 'cancelled')
  ) {
    return false;
  }
  return Boolean(
    snapshot &&
    diagnosisActionData(snapshot).some((group) => group.status === '进行中')
  );
}

export function diagnosisJSONText(
  value: unknown,
  fallback = '暂无数据'
): string {
  if (value == null) return fallback;
  if (typeof value === 'string') {
    try {
      return JSON.stringify(JSON.parse(value), null, 2);
    } catch {
      return value;
    }
  }
  try {
    return JSON.stringify(value, null, 2) ?? fallback;
  } catch {
    return fallback;
  }
}
