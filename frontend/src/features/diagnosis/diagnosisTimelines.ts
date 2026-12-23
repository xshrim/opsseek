import type {
  DiagnosisEvent,
  DiagnosisInvestigationTask,
  DiagnosisSnapshot
} from '../../lib/api';
import {
  diagnosisDurationMilliseconds,
  diagnosisMilliseconds,
  diagnosisStatusLabel
} from './diagnosisUtils';

const sortedDiagnosisEvents = (snapshot: DiagnosisSnapshot) =>
  [...(snapshot.events ?? [])].sort((left, right) => left.id - right.id);

const latestExecutionIndex = (events: DiagnosisEvent[]) =>
  events.reduce(
    (index, event, currentIndex) =>
      event.type === 'execution.started' ? currentIndex : index,
    -1
  );

const diagnosisRunIsTerminal = (
  snapshot: DiagnosisSnapshot,
  events: DiagnosisEvent[],
  executionIndex: number
) => {
  const runEvents =
    executionIndex >= 0 ? events.slice(executionIndex + 1) : events;
  return Boolean(
    snapshot.session.status === 'succeeded' ||
    snapshot.session.status === 'failed' ||
    snapshot.session.status === 'cancelled' ||
    runEvents.some(
      (event) =>
        event.type === 'assistant.completed' ||
        event.type === 'report.ready' ||
        event.type === 'diagnosis.failed' ||
        event.type === 'diagnosis.cancelled'
    )
  );
};

export type DiagnosisEvidenceTimelineItem = {
  id: string;
  kind:
    | 'turn'
    | 'analysis'
    | 'phase'
    | 'tool-group'
    | 'knowledge-group'
    | 'tool'
    | 'observation'
    | 'status';
  title: string;
  detail?: string;
  status?: string;
  tool?: string;
  input?: string;
  output?: string;
  duration?: string;
  children?: DiagnosisEvidenceTimelineItem[];
  resourceID?: string;
  evidenceIds?: string[];
};

export function diagnosisEvidenceTimeline(
  snapshot: DiagnosisSnapshot | null
): DiagnosisEvidenceTimelineItem[] {
  if (!snapshot) return [];
  const events = sortedDiagnosisEvents(snapshot);
  const items: DiagnosisEvidenceTimelineItem[] = [];
  const tools = new Map<string, DiagnosisEvidenceTimelineItem>();
  let currentToolGroup: DiagnosisEvidenceTimelineItem | null = null;
  let currentKnowledgeGroup: DiagnosisEvidenceTimelineItem | null = null;
  let currentTurn: DiagnosisEvidenceTimelineItem | null = null;
  let activeExecutionStarted = false;
  let userMessageCursor = 0;
  const userMessages = [...(snapshot.messages ?? [])].filter(
    (message) => message.role === 'user'
  );
  const jsonText = (value: unknown, fallback = '暂无数据') => {
    if (value === undefined || value === null) return fallback;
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
  };
  const toolName = (value: unknown) => String(value ?? '').trim() || '受控工具';
  const collectedEvidence = (snapshot.evidence ?? []).map((evidence) => ({
    id: evidence.id,
    sourceResourceID:
      evidence.source_resource_id ?? evidence.target_resource_id ?? '',
    capability: evidence.capability
  }));
  const compactQuestion = (value: string) =>
    value.replace(/\s+/g, ' ').trim() || '本次诊断';
  const beginTurn = (event: DiagnosisEvent) => {
    if (currentTurn) return currentTurn;
    const run = snapshot.runs.find((item) => item.id === event.payload?.run_id);
    const message = run
      ? userMessages.find((item) => item.id === run.question_message_id)
      : userMessages[userMessageCursor++];
    currentTurn = {
      id: `chain-${event.id}`,
      kind: 'turn',
      title: compactQuestion(message?.content ?? '本次诊断'),
      detail: '从规划到结论的完整回答过程',
      children: []
    };
    items.push(currentTurn);
    currentToolGroup = null;
    tools.clear();
    return currentTurn;
  };
  const addChild = (item: DiagnosisEvidenceTimelineItem) => {
    beginTurn(events[0] ?? ({ id: 0 } as DiagnosisEvent));
    currentTurn?.children?.push(item);
  };
  for (const event of events) {
    const payload = event.payload ?? {};
    // Planning is the beginning of a response chain. This keeps the plan,
    // actions, observations and terminal state together in their original
    // event order, including events emitted before execution.started.
    if (
      event.type === 'phase.changed' &&
      String(payload.phase ?? '').trim() === 'planning'
    ) {
      if (currentTurn && activeExecutionStarted) {
        currentTurn = null;
        activeExecutionStarted = false;
      }
      if (!currentTurn) beginTurn(event);
    }
    if (event.type === 'execution.started') {
      // Every execution is a separate answer chain, including follow-up
      // questions in the same diagnosis session.
      const turnBeforeExecution =
        currentTurn as DiagnosisEvidenceTimelineItem | null;
      if (
        turnBeforeExecution &&
        (turnBeforeExecution.children ?? []).some(
          (child) => child.kind === 'status'
        )
      )
        currentTurn = null;
      if (!currentTurn) beginTurn(event);
      activeExecutionStarted = true;
      currentToolGroup = null;
      currentKnowledgeGroup = null;
      tools.clear();
      continue;
    }
    if (event.type === 'model.started') {
      currentToolGroup = null;
      currentKnowledgeGroup = null;
      tools.clear();
      addChild({
        id: `event-${event.id}`,
        kind: 'analysis',
        title: '开始分析',
        detail: String(payload.detail ?? '正在评估问题并决定下一步行动')
      });
      continue;
    }
    if (event.type === 'assistant.progress') {
      currentToolGroup = null;
      currentKnowledgeGroup = null;
      tools.clear();
      const text = String(payload.text ?? '').trim();
      if (text)
        addChild({
          id: `event-${event.id}`,
          kind: 'analysis',
          title: '阶段说明',
          detail: text
        });
      continue;
    }
    if (event.type === 'phase.changed') {
      currentToolGroup = null;
      currentKnowledgeGroup = null;
      tools.clear();
      const phase = String(payload.phase ?? '').trim();
      if (phase)
        addChild({
          id: `event-${event.id}`,
          kind: 'phase',
          title: diagnosisStatusLabel(phase),
          detail: String(payload.detail ?? '') || undefined
        });
      continue;
    }
    if (event.type === 'model.resumed') {
      currentToolGroup = null;
      currentKnowledgeGroup = null;
      tools.clear();
      const observation = payload.observation ?? payload.observations;
      if (observation !== undefined)
        addChild({
          id: `event-${event.id}`,
          kind: 'observation',
          title: '收到工具结果，重新评估',
          detail: jsonText(observation)
        });
      continue;
    }
    if (event.type === 'context.compacted') {
      currentToolGroup = null;
      currentKnowledgeGroup = null;
      tools.clear();
      const compacted = Array.isArray(payload.compacted_observations)
        ? payload.compacted_observations
        : [];
      const count = Number(
        payload.evicted_observation_count ?? compacted.length
      );
      addChild({
        id: `event-${event.id}`,
        kind: 'status',
        title: '已压缩执行上下文',
        detail: jsonText({
          evicted_message_count: Number(payload.evicted_message_count ?? 0),
          evicted_observation_count: count,
          compacted_observations: compacted
        })
      });
      continue;
    }
    if (
      event.type === 'execution.completed' ||
      event.type === 'execution.failed' ||
      event.type === 'execution.cancelled'
    ) {
      activeExecutionStarted = false;
      currentToolGroup = null;
      currentKnowledgeGroup = null;
      tools.clear();
      addChild({
        id: `event-${event.id}`,
        kind: 'status',
        title:
          event.type === 'execution.completed'
            ? '本轮执行完成'
            : event.type === 'execution.cancelled'
              ? '本轮执行已取消'
              : '本轮执行失败',
        detail: String(payload.error ?? payload.message ?? '') || undefined
      });
      continue;
    }
    if (event.type === 'evidence.collected') continue;
    const knowledgeEvent = event.type.startsWith('knowledge.');
    const lifecycle = knowledgeEvent
      ? `tool.${event.type.slice('knowledge.'.length)}`
      : event.type;
    if (
      (!lifecycle.startsWith('tool.') && !knowledgeEvent) ||
      !Object.prototype.hasOwnProperty.call(payload, 'resource_id')
    )
      continue;
    const key = String(payload.call_id ?? payload.call_sequence ?? event.id);
    const activeGroup = knowledgeEvent
      ? currentKnowledgeGroup
      : currentToolGroup;
    if (!activeGroup) {
      const nextGroup: DiagnosisEvidenceTimelineItem = {
        id: `tool-group-${event.id}`,
        kind: knowledgeEvent ? 'knowledge-group' : 'tool-group',
        title: knowledgeEvent ? '知识检索' : '连续调用工具',
        status: '执行中',
        children: []
      };
      addChild(nextGroup);
      if (knowledgeEvent) currentKnowledgeGroup = nextGroup;
      else currentToolGroup = nextGroup;
    }
    const group = knowledgeEvent ? currentKnowledgeGroup : currentToolGroup;
    if (!group) continue;
    const children = group.children ?? (group.children = []);
    let item = tools.get(key);
    if (!item) {
      item = {
        id: `tool-${key}`,
        kind: 'tool',
        title: toolName(payload.tool),
        tool: toolName(payload.tool),
        status: '等待执行',
        input: jsonText(payload.arguments),
        output: '等待工具执行结果…',
        resourceID: String(payload.resource_id ?? '')
      };
      tools.set(key, item);
      children.push(item);
    }
    if (Object.prototype.hasOwnProperty.call(payload, 'arguments'))
      item.input = jsonText(payload.arguments);
    if (lifecycle === 'tool.requested') item.status = '等待执行';
    if (lifecycle === 'tool.started') item.status = '执行中';
    if (lifecycle === 'tool.completed' || lifecycle === 'tool.failed') {
      item.status = lifecycle === 'tool.completed' ? '已完成' : '失败';
      item.output = jsonText(
        payload.output,
        payload.error ? jsonText({ error: payload.error }) : '暂无出参'
      );
      const duration = Number(payload.duration_ms ?? 0);
      if (duration > 0) item.duration = diagnosisDurationMilliseconds(duration);
    }
    group.status = children.some((child) => child.status === '失败')
      ? '存在失败'
      : children.every((child) => child.status === '已完成')
        ? '已完成'
        : '执行中';
    const names = [
      ...new Set(
        children.map((child) => child.tool ?? child.title).filter(Boolean)
      )
    ];
    group.detail = `${children.length} 个动作${names.length ? ` · ${names.join('、')}` : ''}`;
  }
  // Evidence is persisted after the tool result. Link it back to the most
  // likely tool by source resource and capability, while keeping the
  // evidence drawer useful even when a connector does not expose a call id.
  const toolItems = items.flatMap(
    (item) =>
      item.children?.flatMap((child) =>
        child.kind === 'tool-group' || child.kind === 'knowledge-group'
          ? (child.children ?? [])
          : []
      ) ?? []
  );
  for (const evidence of collectedEvidence) {
    const candidate =
      [...toolItems]
        .reverse()
        .find(
          (tool) =>
            (!evidence.sourceResourceID ||
              tool.resourceID === evidence.sourceResourceID) &&
            (!evidence.capability ||
              tool.tool === evidence.capability ||
              tool.tool?.includes(evidence.capability) ||
              evidence.capability.includes(tool.tool ?? ''))
        ) ??
      [...toolItems]
        .reverse()
        .find(
          (tool) =>
            !evidence.sourceResourceID ||
            tool.resourceID === evidence.sourceResourceID
        );
    if (candidate)
      candidate.evidenceIds = [...(candidate.evidenceIds ?? []), evidence.id];
  }
  const terminal = diagnosisRunIsTerminal(
    snapshot,
    events,
    latestExecutionIndex(events)
  );
  if (!terminal) return items;
  return items.map((turn) => ({
    ...turn,
    children: (turn.children ?? []).map((child) => {
      if (child.kind !== 'tool-group' && child.kind !== 'knowledge-group')
        return child;
      const children = (child.children ?? []).map((tool) => {
        if (tool.status === '等待执行') return { ...tool, status: '未执行' };
        if (tool.status === '执行中') return { ...tool, status: '已中断' };
        return tool;
      });
      return {
        ...child,
        children,
        status: children.some((tool) => tool.status === '失败')
          ? '存在失败'
          : '已完成'
      };
    })
  }));
}

export type DiagnosisLiveTimelineItem = {
  id: number;
  kind: 'analysis' | 'action' | 'investigation';
  text?: string;
  tool?: string;
  label?: string;
  detail?: string;
  status?: string;
  duration?: string;
  elapsed?: string;
  iteration?: number;
  input?: string;
  output?: string;
  actions?: DiagnosisLiveTimelineItem[];
  createdAt?: string;
  updatedAt?: string;
};

export function diagnosisLiveTimeline(snapshot: DiagnosisSnapshot | null) {
  return diagnosisAnswerView(snapshot, '').timeline;
}

// Only split the public answer at a tool boundary. Event text locates the
// boundary, but the saved answer remains authoritative after citation cleanup.
export function diagnosisAnswerView(
  snapshot: DiagnosisSnapshot | null,
  content: string,
  answerID?: string
) {
  const empty = {
    interruption: '',
    timeline: [] as DiagnosisLiveTimelineItem[],
    answer: content
  };
  if (!snapshot) return empty;
  const run = answerID
    ? snapshot.runs.find((item) => item.answer_message_id === answerID)
    : snapshot.runs.find((item) => item.status === 'running');
  if (answerID && !run) return empty;
  if (run) {
    snapshot = {
      ...snapshot,
      events: (snapshot.events ?? []).filter(
        (event) =>
          event.payload?.run_id === run.id &&
          event.payload.attempt === run.attempt &&
          event.type !== 'message.created'
      )
    };
  }
  const events = sortedDiagnosisEvents(snapshot);
  const executionIndex = latestExecutionIndex(events);
  const latestMessageIndex = events.reduce(
    (index, event, currentIndex) =>
      event.type === 'message.created' ? currentIndex : index,
    -1
  );
  // A follow-up message is persisted before its background run starts. During
  // that gap, the last execution belongs to the previous answer and must not
  // be rendered as the new live process.
  if (latestMessageIndex > executionIndex) return empty;
  const activeEvents =
    executionIndex < 0 ? events : events.slice(executionIndex);
  const interruption =
    answerID && (run?.status === 'failed' || run?.status === 'cancelled')
      ? String(
          activeEvents.find(
            (event) =>
              event.type === 'diagnosis.failed' ||
              event.type === 'diagnosis.cancelled'
          )?.payload?.message ||
            (run.status === 'cancelled' ? '已停止生成。' : '未生成最终回答。')
        )
      : '';
  const completed =
    run?.status === 'succeeded' ||
    activeEvents.some((event) => event.type === 'assistant.completed');
  const items: DiagnosisLiveTimelineItem[] = [];
  let answer = content;
  let draft = '';
  let draftStart: DiagnosisEvent | undefined;
  function commitExplanation(event: DiagnosisEvent, fallback = '') {
    const explanation = draft.trim() || fallback.trim();
    const start = draftStart ?? event;
    draft = '';
    draftStart = undefined;
    if (!explanation || !answer.trimStart().startsWith(explanation)) return;
    const tail = answer.trimStart().slice(explanation.length);
    if (tail && !tail.startsWith('\n')) return;
    // A cleaned final answer can coincide with an earlier progress message.
    if (completed && !tail.trim()) return;
    items.push({
      id: start.id,
      kind: 'analysis',
      text: explanation,
      iteration: Number(start.payload?.iteration) || undefined,
      createdAt: start.created_at
    });
    answer = tail.trimStart();
  }
  const startedAt = activeEvents.find(
    (event) => event.type === 'execution.started'
  )?.created_at;
  const calls = new Map<
    string,
    { group: DiagnosisLiveTimelineItem; action: DiagnosisLiveTimelineItem }
  >();
  const toolStarted = new Map<string, string>();
  const toolRequested = new Map<string, string>();
  let currentGroup: DiagnosisLiveTimelineItem | null = null;
  let currentKnowledgeActivity: boolean | null = null;
  const investigations = new Map<string, DiagnosisLiveTimelineItem>();
  const investigationActions = new Map<
    string,
    Map<string, DiagnosisLiveTimelineItem>
  >();
  let lastAnalysis = '';
  const toolName = (event: DiagnosisEvent) =>
    String(event.payload?.tool ?? '').trim();
  const toolKey = (event: DiagnosisEvent) =>
    String(event.payload?.call_id || event.payload?.call_sequence || '');
  const actionLabel = (tool: string) => {
    const normalized = tool.toLowerCase();
    return /(?:^|[._-])(exec|command|shell|terminal|run)(?:$|[._-])/.test(
      normalized
    )
      ? `执行命令 ${tool}`
      : `调用工具 ${tool}`;
  };
  const eventLifecycle = (type: string) =>
    type.startsWith('knowledge.')
      ? `tool.${type.slice('knowledge.'.length)}`
      : type;
  const jsonText = (value: unknown, fallback = '{}') => {
    if (value === undefined || value === null) return fallback;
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
  };
  const objectValue = (value: unknown): Record<string, unknown> =>
    value && typeof value === 'object' && !Array.isArray(value)
      ? (value as Record<string, unknown>)
      : {};
  const investigationFailureDetail = (task: DiagnosisInvestigationTask) => {
    if (task.status !== 'failed') return undefined;
    const unchecked = task.result?.unchecked ?? [];
    const message = String(unchecked.find(Boolean) ?? '').trim();
    if (!message) return '调查未完成，未返回具体原因';
    if (/tool call budget exceeded/i.test(message))
      return '调查范围较大，单轮工具调用预算已用尽。';
    if (/jsonschema validation failed/i.test(message))
      return '调查报告格式不符合要求';
    return message.replace(/\s+/g, ' ').slice(0, 160);
  };
  const investigationOutput = (task: DiagnosisInvestigationTask) => {
    if (task.status === 'queued') return '等待子智能体开始调查。';
    if (task.status === 'running')
      return '子智能体正在调查，完成后将显示证据和结论。';
    return jsonText({
      facts: task.result?.facts ?? [],
      unchecked: task.result?.unchecked ?? [],
      inferences: task.result?.inferences ?? [],
      suggestions: task.result?.suggestions ?? []
    });
  };
  const ensureGroup = (event: DiagnosisEvent) => {
    const iteration = Number(event.payload?.iteration) || undefined;
    if (currentGroup && currentGroup.iteration === iteration)
      return currentGroup;
    currentGroup = {
      id: event.id,
      kind: 'action',
      label: event.type.startsWith('knowledge.') ? '知识检索' : '调用工具',
      tool: '',
      status: '执行中',
      duration: '—',
      elapsed: '—',
      iteration: Number(event.payload?.iteration ?? 0) || undefined,
      actions: [],
      createdAt: event.created_at,
      updatedAt: event.created_at
    };
    items.push(currentGroup);
    return currentGroup;
  };
  for (const event of activeEvents) {
    const payload = event.payload ?? {};
    const iteration = Number(payload.iteration ?? 0) || undefined;
    if (event.type === 'assistant.delta') {
      if (content && payload.text) {
        currentGroup = null;
        draftStart ??= event;
        draft += String(payload.text);
      }
      continue;
    }
    if (event.type === 'assistant.progress') {
      currentGroup = null;
      if (payload.in_answer === true) {
        commitExplanation(event, String(payload.text ?? ''));
        continue;
      }
      const text = String(payload.text ?? '').trim();
      if (text && text !== lastAnalysis) {
        items.push({ id: event.id, kind: 'analysis', text, iteration });
        lastAnalysis = text;
      }
      continue;
    }
    if (event.type === 'model.started' || event.type === 'model.resumed') {
      currentGroup = null;
      lastAnalysis = '';
      continue;
    }
    if (event.type === 'context.compacted') {
      currentGroup = null;
      const compacted = Array.isArray(payload.compacted_observations)
        ? payload.compacted_observations
        : [];
      items.push({
        id: event.id,
        kind: 'action',
        tool: 'context.compacted',
        label: '压缩执行上下文',
        status: '已完成',
        duration: diagnosisDurationMilliseconds(
          Number(payload.duration_ms ?? 0)
        ),
        elapsed: diagnosisDurationMilliseconds(Number(payload.elapsed_ms ?? 0)),
        iteration,
        input: jsonText({
          evicted_message_count: Number(payload.evicted_message_count ?? 0)
        }),
        output: jsonText({ compacted_observations: compacted }),
        createdAt: event.created_at,
        updatedAt: event.created_at
      });
      continue;
    }
    if (event.type === 'investigation.updated') {
      currentGroup = null;
      const task = payload as unknown as DiagnosisInvestigationTask;
      const ref = String(task.task_ref ?? '');
      if (!ref) continue;
      let item = investigations.get(ref);
      if (!item) {
        if (draftStart) commitExplanation(event);
        item = {
          id: event.id,
          kind: 'investigation',
          createdAt: event.created_at
        };
        investigations.set(ref, item);
        investigationActions.set(ref, new Map());
        items.push(item);
      }
      const labels: Record<string, string> = {
        queued: '排队中',
        running: '执行中',
        succeeded: '已完成',
        failed: '失败',
        cancelled: '已取消'
      };
      item.label = `子智能体 · ${task.objective || '未命名任务'}`;
      item.status = labels[task.status] ?? '未知';
      item.detail = investigationFailureDetail(task);
      item.input = jsonText({
        reason: task.reason,
        expected: task.expected,
        expert: task.expert,
        targets: task.targets
      });
      item.output = investigationOutput(task);
      item.updatedAt = event.created_at;
      continue;
    }
    if (event.type === 'investigation.progress') {
      currentGroup = null;
      const ref = String(payload.task_ref ?? '');
      const task = investigations.get(ref);
      if (!task) continue;
      const eventType = String(payload.event_type ?? '');
      const detail = objectValue(payload.detail);
      const actions = task.actions ?? (task.actions = []);
      if (eventType === 'assistant.progress') {
        const text = String(detail.text ?? '').trim();
        if (text) {
          actions.push({
            id: event.id,
            kind: 'analysis',
            text,
            createdAt: event.created_at,
            updatedAt: event.created_at
          });
        }
        task.updatedAt = event.created_at;
        continue;
      }
      const lifecycle = eventLifecycle(eventType);
      if (!lifecycle.startsWith('tool.')) continue;
      const tool = String(detail.tool ?? '').trim();
      if (!tool) continue;
      const key = String(detail.call_id ?? detail.call_sequence ?? event.id);
      const taskActions = investigationActions.get(ref) ?? new Map();
      investigationActions.set(ref, taskActions);
      let action = taskActions.get(key);
      if (!action) {
        action = {
          id: event.id,
          kind: 'action',
          tool,
          label: eventType.startsWith('knowledge.')
            ? '检索知识'
            : actionLabel(tool),
          status: '等待执行',
          duration: '—',
          input:
            detail.arguments === undefined
              ? undefined
              : jsonText(detail.arguments),
          output: '等待工具执行结果…',
          createdAt: event.created_at,
          updatedAt: event.created_at
        };
        taskActions.set(key, action);
        actions.push(action);
      }
      action.updatedAt = event.created_at;
      if (detail.arguments !== undefined)
        action.input = jsonText(detail.arguments);
      if (lifecycle === 'tool.requested') {
        action.status = '等待执行';
      } else if (lifecycle === 'tool.started') {
        action.status = '执行中';
      } else if (
        lifecycle === 'tool.completed' ||
        lifecycle === 'tool.failed'
      ) {
        const duration = diagnosisMilliseconds(
          detail.duration_ms,
          Math.max(
            0,
            new Date(event.created_at).getTime() -
              new Date(action.createdAt ?? event.created_at).getTime()
          )
        );
        action.status = lifecycle === 'tool.completed' ? '已完成' : '失败';
        action.duration = diagnosisDurationMilliseconds(duration);
        action.output =
          detail.output === undefined
            ? jsonText(detail.error ? { error: detail.error } : {})
            : jsonText(detail.output);
      }
      task.updatedAt = event.created_at;
      continue;
    }
    const lifecycle = eventLifecycle(event.type);
    if (!lifecycle.startsWith('tool.')) continue;
    const knowledgeEvent = event.type.startsWith('knowledge.');
    if (currentKnowledgeActivity !== knowledgeEvent) currentGroup = null;
    currentKnowledgeActivity = knowledgeEvent;
    const tool = toolName(event);
    if (!tool) continue;
    const key = [
      iteration,
      lifecycle === event.type ? 'tool' : 'knowledge',
      tool,
      toolKey(event)
    ].join(':');
    const previous = calls.get(key);
    if (
      !previous &&
      draftStart &&
      (!iteration || iteration === draftStart.payload?.iteration)
    )
      commitExplanation(event);
    const group = previous?.group ?? ensureGroup(event);
    const actions = group.actions ?? (group.actions = []);
    let action = previous?.action;
    if (!action) {
      action = {
        id: event.id,
        kind: 'action',
        tool,
        label: event.type.startsWith('knowledge.')
          ? '检索知识'
          : actionLabel(tool),
        status: '等待执行',
        duration: '—',
        elapsed: '—',
        iteration,
        input:
          payload.arguments === undefined
            ? undefined
            : jsonText(payload.arguments),
        output: '等待工具执行结果…',
        createdAt: event.created_at,
        updatedAt: event.created_at
      };
      actions.push(action);
      calls.set(key, { group, action });
    }
    action.updatedAt = event.created_at;
    if (payload.arguments !== undefined)
      action.input = jsonText(payload.arguments);
    if (lifecycle === 'tool.requested') {
      toolRequested.set(key, event.created_at);
      action.status = '等待执行';
    } else if (lifecycle === 'tool.started') {
      toolStarted.set(key, event.created_at);
      action.status = '执行中';
    } else if (lifecycle === 'tool.completed' || lifecycle === 'tool.failed') {
      const started =
        toolStarted.get(key) ?? toolRequested.get(key) ?? event.created_at;
      const inferredDuration = Math.max(
        0,
        new Date(event.created_at).getTime() - new Date(started).getTime()
      );
      const duration = diagnosisMilliseconds(
        payload.duration_ms,
        inferredDuration
      );
      const elapsedFallback = startedAt
        ? Math.max(
            0,
            new Date(event.created_at).getTime() - new Date(startedAt).getTime()
          )
        : 0;
      action.status =
        lifecycle === 'tool.completed' ? '已完成' : '失败，正在重新评估';
      action.duration = diagnosisDurationMilliseconds(duration);
      action.elapsed = diagnosisDurationMilliseconds(
        diagnosisMilliseconds(payload.elapsed_ms, elapsedFallback)
      );
      action.output =
        payload.output === undefined
          ? jsonText(payload.error ? { error: payload.error } : {})
          : jsonText(payload.output);
    }
    group.tool = actions.length === 1 ? tool : undefined;
    group.status = actions.some((item) => item.status === '失败，正在重新评估')
      ? '失败'
      : actions.every(
            (item) =>
              item.status === '已完成' || item.status === '失败，正在重新评估'
          )
        ? '已完成'
        : '执行中';
    group.duration = diagnosisDurationMilliseconds(
      Math.max(
        0,
        new Date(event.created_at).getTime() -
          new Date(group.createdAt ?? event.created_at).getTime()
      )
    );
    group.elapsed = diagnosisDurationMilliseconds(
      startedAt
        ? Math.max(
            0,
            new Date(event.created_at).getTime() - new Date(startedAt).getTime()
          )
        : 0
    );
    group.updatedAt = event.created_at;
  }
  // A terminal session can be observed before the final tool lifecycle event
  // reaches the client. Do not leave stale requested actions labelled as
  // "等待执行" next to an already persisted answer.
  const terminal = diagnosisRunIsTerminal(snapshot, events, executionIndex);
  if (!terminal) return { timeline: items, answer, interruption };
  const timeline = items.flatMap((item) => {
    if (
      item.kind === 'analysis' ||
      item.kind === 'investigation' ||
      item.tool === 'context.compacted'
    )
      return [item];
    const actions = (item.actions ?? []).filter(
      (action) => action.status !== '等待执行' && action.status !== '执行中'
    );
    if (!actions.length) return [];
    return [
      {
        ...item,
        actions,
        tool: actions.length === 1 ? actions[0].tool : undefined,
        status: actions.some((action) => action.status === '失败，正在重新评估')
          ? '失败'
          : '已完成'
      }
    ];
  });
  return { timeline, answer, interruption };
}

export function diagnosisAssistantTimeline(
  snapshot: DiagnosisSnapshot | null,
  answerID: string
): DiagnosisLiveTimelineItem[] {
  return diagnosisAnswerView(snapshot, '', answerID).timeline;
}
