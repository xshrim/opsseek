import {
  activeDiagnosisCausalChain,
  diagnosisStreamingClipboardText
} from './diagnosisPresentation';
import { currentDiagnosisRun } from './diagnosisSession';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { DiagnosisSnapshot } from '../../lib/api';
import {
  appendDiagnosisEvent,
  diagnosisInterruptionReason,
  mergeDiagnosisSnapshot,
  openDiagnosisEventStream,
  reduceDiagnosisStreamEvent,
  type DiagnosisStreamState
} from './diagnosisSession';
import {
  diagnosisAssistantTimeline,
  diagnosisLiveTimeline
} from './diagnosisTimelines';

class FakeEventSource {
  static current: FakeEventSource | null = null;
  onmessage: ((event: MessageEvent) => void) | null = null;
  onerror: (() => void) | null = null;
  listeners = new Map<string, (event: MessageEvent) => void>();
  close = vi.fn();

  constructor(_url: string | URL) {
    FakeEventSource.current = this;
  }

  addEventListener(type: string, listener: EventListener) {
    this.listeners.set(type, listener as (event: MessageEvent) => void);
  }

  emit(type: string) {
    this.listeners.get(type)?.({ type } as MessageEvent);
  }
}

const state: DiagnosisStreamState = {
  text: '',
  pendingParagraph: false,
  startedAt: 0,
  generating: false,
  answerCompleted: false,
  liveProcessExpanded: true,
  interruptedReason: ''
};

function snapshot(
  overrides: Partial<DiagnosisSnapshot> = {}
): DiagnosisSnapshot {
  return {
    session: {
      id: 'session-1',
      scope_id: 'scope-1',
      status: 'analyzing',
      title: '诊断',
      error_code: '',
      error_message: '',
      started_at: '',
      created_at: '',
      updated_at: ''
    },
    targets: [],
    messages: [],
    evidence: [],
    runs: [],
    causal_chains: [],
    events: [],
    ...overrides
  };
}

describe('diagnosis session event handling', () => {
  it('labels live and replayed resource loads without guessing from another call', () => {
    const run = { id: 'r', session_id: 'session-1', sequence: 1, attempt: 1 };
    let current = snapshot({ runs: [{ ...run, status: 'running' }] });
    const call = { run_id: run.id, attempt: 1, tool: 'load_resource_context' };
    const resource = { name: '订单库', kind: 'PostgreSQL' };
    const args = { targets: ['target_1'] };
    current = appendDiagnosisEvent(
      current,
      'tool.requested',
      {
        ...call,
        call_id: 'live',
        arguments: args,
        resource: { ...resource, target: 'target_1' }
      },
      1
    )!;
    const expected = {
      purpose: '加载订单库（PostgreSQL）',
      input: expect.stringMatching(/target_1[\s\S]*订单库[\s\S]*PostgreSQL/)
    };
    expect(diagnosisLiveTimeline(current).at(-1)?.actions?.[0]).toMatchObject(
      expected
    );
    current = appendDiagnosisEvent(
      current,
      'tool.requested',
      { ...call, call_id: 'old', arguments: args },
      2
    )!;
    expect(
      diagnosisLiveTimeline(current).at(-1)?.actions?.[0]?.input
    ).toBeDefined();
    current = appendDiagnosisEvent(
      current,
      'tool.completed',
      { ...call, call_id: 'old', output: { ...args, resource } },
      3
    )!;
    expect(diagnosisLiveTimeline(current).at(-1)?.actions?.[0]).toMatchObject(
      expected
    );
  });

  it('groups only adjacent preloads in each agent and preserves the order when copied', () => {
    const run = { id: 'r', session_id: 'session-1', sequence: 1, attempt: 1 };
    let current = snapshot({ runs: [{ ...run, status: 'running' }] });
    let cursor = 0;
    function emit(type: string, detail: Record<string, unknown>) {
      current = appendDiagnosisEvent(
        current,
        type,
        { run_id: run.id, attempt: 1, ...detail },
        ++cursor
      )!;
    }
    const activated = 'execution.skill.activated';
    emit('execution.started', {});
    emit(activated, { name: '库', duration_us: 1300 });
    expect(diagnosisLiveTimeline(current)[0].label).toBe('加载技能 库');
    emit(activated, { name: '主机', duration_us: 1300 });
    emit('execution.skill.skipped', {
      id: 'cpu',
      reason: 'duplicate context skill'
    });
    emit(activated, { name: '按需一', activation: 'on_demand' });
    emit(activated, { name: '按需二', activation: 'on_demand' });
    emit('assistant.progress', { text: '检查日志' });
    emit(activated, { name: '日志', activation: 'on_demand' });
    emit('investigation.updated', { task_ref: 'child', status: 'running' });
    for (const name of ['网络', '路由'])
      emit('investigation.progress', {
        task_ref: 'child',
        event_type: activated,
        detail: { name }
      });
    emit('investigation.updated', { task_ref: 'child', status: 'succeeded' });
    const live = diagnosisLiveTimeline(current);
    expect(live).toMatchObject([
      {
        label: '加载技能',
        status: '部分跳过',
        duration: '3ms',
        actions: [
          { label: '加载技能 库' },
          { label: '加载技能 主机' },
          { label: '加载技能 cpu', status: '已跳过' }
        ]
      },
      { label: '加载技能 按需一' },
      { label: '加载技能 按需二' },
      { text: '检查日志' },
      { label: '加载技能 日志' },
      {
        kind: 'investigation',
        actions: [
          {
            label: '加载技能',
            actions: [{ label: '加载技能 网络' }, { label: '加载技能 路由' }]
          }
        ]
      }
    ]);
    current.runs = [
      { ...run, status: 'succeeded', answer_message_id: 'answer' }
    ];
    expect(diagnosisAssistantTimeline(current, 'answer')).toEqual(live);
    const copied = diagnosisStreamingClipboardText(
      '完成',
      current,
      true,
      'answer'
    );
    expect(copied).toMatch(
      /加载技能 · 3 个动作.*主机.*按需一.*检查日志.*加载技能 · 2 个动作.*路由.*完成/s
    );
    expect(copied).not.toContain('调用工具');
  });

  it('tracks skill reads once across live events, saved answers and child agents', () => {
    const run = { id: 'r', session_id: 'session-1', sequence: 1, attempt: 1 };
    let current = snapshot({ runs: [{ ...run, status: 'running' }] });
    let cursor = 0;
    function emit(type: string, detail: Record<string, unknown>) {
      current = appendDiagnosisEvent(
        current,
        type,
        { run_id: run.id, attempt: 1, ...detail },
        ++cursor
      )!;
    }
    emit('execution.started', {});
    emit('execution.skill.activated', {
      name: '数据库排查',
      source: 'expert',
      duration_us: 2300
    });
    emit('tool.completed', { tool: 'query' });
    const call = { tool: 'read_builtin_skill', call_id: 'c', iteration: 1 };
    emit('tool.requested', {
      ...call,
      arguments: { id: 'locks', reason: '检查锁竞争' }
    });
    emit('tool.started', call);
    expect(diagnosisLiveTimeline(current).at(-1)).toMatchObject({
      label: '加载技能 locks',
      purpose: '检查锁竞争',
      status: '执行中'
    });
    emit('investigation.updated', { task_ref: 'child', status: 'running' });
    emit('investigation.progress', {
      task_ref: 'child',
      event_type: 'execution.skill.activated',
      detail: { id: 'locks', name: '子任务排查', activation: 'on_demand' }
    });
    emit('execution.skill.activated', {
      id: 'locks',
      name: '锁分析',
      activation: 'on_demand',
      duration_us: 15400,
      content_sha256: 'hidden-hash'
    });
    emit('tool.completed', {
      ...call,
      output: { id: 'locks', instructions: 'hidden-body' }
    });
    emit('knowledge.completed', { tool: 'search' });
    emit('execution.skill.skipped', {
      id: 'cpu',
      reason: 'duplicate context skill'
    });
    emit('tool.failed', { ...call, call_id: 'failed', error: '不可用' });
    emit('investigation.updated', { task_ref: 'child', status: 'succeeded' });
    const live = diagnosisLiveTimeline(current);
    expect(live).toMatchObject([
      { label: '加载技能 数据库排查', duration: '2ms' },
      { label: '调用工具' },
      {
        label: '加载技能 锁分析',
        duration: '15ms',
        status: '已完成',
        purpose: '检查锁竞争'
      },
      { kind: 'investigation', actions: [{ label: '加载技能 子任务排查' }] },
      { label: '知识检索' },
      {
        label: '加载技能 cpu',
        status: '已跳过',
        purpose: '上下文中已包含该技能',
        duration: '—'
      },
      { status: '已失败', output: expect.stringContaining('不可用') }
    ]);
    expect(JSON.stringify(live)).not.toMatch(/hidden-|read_builtin_skill/);
    current.runs = [
      { ...run, status: 'succeeded', answer_message_id: 'answer' }
    ];
    expect(diagnosisAssistantTimeline(current, 'answer')).toEqual(live);
  });

  it('deduplicates progress within a tool round but keeps subsequent rounds', () => {
    const text = '还没找到超时请求，我再看下一页日志。';
    const events = [
      'execution.started',
      'assistant.progress',
      'assistant.progress',
      'model.resumed',
      'assistant.progress'
    ].map((type, index) => ({
      id: index + 1,
      session_id: 'session-1',
      type,
      payload: { kind: 'tool_decision', text, iteration: index < 4 ? 1 : 2 },
      created_at: '2026-01-01T00:00:00Z'
    }));
    const timeline = diagnosisLiveTimeline(snapshot({ events }));
    expect(timeline.map((item) => item.iteration)).toEqual([1, 2]);
  });

  it('keeps investigation task updates in one ongoing diagnosis timeline', () => {
    const current = snapshot({
      events: [
        {
          id: 1,
          session_id: 'session-1',
          type: 'execution.started',
          payload: {},
          created_at: '2026-01-01T00:00:00Z'
        },
        {
          id: 2,
          session_id: 'session-1',
          type: 'investigation.updated',
          payload: {
            task_ref: 'investigation_1',
            objective: '检查订单实例',
            status: 'running',
            result: {
              facts: [],
              inferences: [],
              unchecked: [],
              suggestions: []
            }
          },
          created_at: '2026-01-01T00:00:01Z'
        },
        {
          id: 3,
          session_id: 'session-1',
          type: 'investigation.updated',
          payload: {
            task_ref: 'investigation_1',
            objective: '检查订单实例',
            status: 'succeeded',
            result: {
              facts: ['实例健康'],
              inferences: [],
              unchecked: [],
              suggestions: []
            }
          },
          created_at: '2026-01-01T00:00:02Z'
        }
      ]
    });
    const timeline = diagnosisLiveTimeline(current);
    expect(timeline).toHaveLength(1);
    expect(timeline[0].kind).toBe('investigation');
    expect(timeline[0].status).toBe('已完成');
    expect(timeline[0].output).toContain('实例健康');
  });

  it('does not render an empty result before an investigation completes', () => {
    const timeline = diagnosisLiveTimeline(
      snapshot({
        events: [
          {
            id: 1,
            session_id: 'session-1',
            type: 'execution.started',
            payload: {},
            created_at: '2026-01-01T00:00:00Z'
          },
          {
            id: 2,
            session_id: 'session-1',
            type: 'investigation.updated',
            payload: {
              task_ref: 'investigation_1',
              objective: '检查订单实例',
              status: 'running',
              result: {
                facts: null,
                inferences: null,
                unchecked: null,
                suggestions: null
              }
            },
            created_at: '2026-01-01T00:00:01Z'
          }
        ]
      })
    );
    expect(timeline[0].output).toBe(
      '子智能体正在调查，完成后将显示证据和结论。'
    );
  });

  it('nests an investigation tool trace under its child agent', () => {
    const timeline = diagnosisLiveTimeline(
      snapshot({
        events: [
          {
            id: 1,
            session_id: 'session-1',
            type: 'execution.started',
            payload: {},
            created_at: '2026-01-01T00:00:00Z'
          },
          {
            id: 2,
            session_id: 'session-1',
            type: 'investigation.updated',
            payload: {
              task_ref: 'investigation_1',
              objective: '检查订单实例',
              status: 'running',
              result: {
                facts: [],
                inferences: [],
                unchecked: [],
                suggestions: []
              }
            },
            created_at: '2026-01-01T00:00:01Z'
          },
          {
            id: 3,
            session_id: 'session-1',
            type: 'investigation.progress',
            payload: {
              task_ref: 'investigation_1',
              event_type: 'assistant.progress',
              detail: { text: '先核验实例状态。' }
            },
            created_at: '2026-01-01T00:00:02Z'
          },
          {
            id: 4,
            session_id: 'session-1',
            type: 'investigation.progress',
            payload: {
              task_ref: 'investigation_1',
              event_type: 'tool.requested',
              detail: {
                tool: 'repository_tree',
                call_id: 'call-1',
                arguments: { path: 'backend' }
              }
            },
            created_at: '2026-01-01T00:00:03Z'
          },
          {
            id: 5,
            session_id: 'session-1',
            type: 'investigation.progress',
            payload: {
              task_ref: 'investigation_1',
              event_type: 'tool.completed',
              detail: {
                tool: 'repository_tree',
                call_id: 'call-1',
                duration_ms: 18,
                output: { entries: 3 }
              }
            },
            created_at: '2026-01-01T00:00:04Z'
          }
        ]
      })
    );
    expect(timeline[0].actions).toMatchObject([
      { kind: 'analysis', text: '先核验实例状态。' },
      {
        kind: 'action',
        tool: 'repository_tree',
        status: '已完成',
        input: expect.stringContaining('backend'),
        output: expect.stringContaining('entries')
      }
    ]);
  });

  it('keeps investigation failures separate from tool calls', () => {
    const timeline = diagnosisLiveTimeline(
      snapshot({
        events: [
          {
            id: 1,
            session_id: 'session-1',
            type: 'execution.started',
            payload: {},
            created_at: '2026-01-01T00:00:00Z'
          },
          {
            id: 2,
            session_id: 'session-1',
            type: 'investigation.updated',
            payload: {
              task_ref: 'investigation_1',
              objective: '检查订单实例',
              status: 'failed',
              result: {
                facts: [],
                inferences: [],
                unchecked: ['jsonschema validation failed: facts item'],
                suggestions: []
              }
            },
            created_at: '2026-01-01T00:00:01Z'
          }
        ]
      })
    );
    expect(timeline[0]).toMatchObject({
      kind: 'investigation',
      status: '已失败',
      detail: '调查报告格式不符合要求'
    });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    FakeEventSource.current = null;
  });

  it('subscribes to knowledge progress as named SSE events', () => {
    vi.stubGlobal('EventSource', FakeEventSource);
    const receive = vi.fn();
    const close = openDiagnosisEventStream('s', 0, () => '/events', receive);
    for (const type of [
      'knowledge.requested',
      'knowledge.started',
      'knowledge.completed',
      'knowledge.failed'
    ]) {
      FakeEventSource.current?.emit(type);
      expect(receive).toHaveBeenLastCalledWith({ type });
    }
    close();
  });

  it('does not report normal terminal stream closure as an error', () => {
    const onError = vi.fn();
    vi.stubGlobal('EventSource', FakeEventSource);
    const close = openDiagnosisEventStream(
      'session-1',
      0,
      () => '/events',
      () => {},
      onError
    );
    FakeEventSource.current?.emit('report.ready');
    FakeEventSource.current?.onerror?.();
    expect(onError).not.toHaveBeenCalled();
    close();
    expect(FakeEventSource.current?.close).toHaveBeenCalledOnce();
  });

  it('shows persisted interruption details only for interrupted sessions', () => {
    expect(
      diagnosisInterruptionReason('cancelled', 'provider timed out', '')
    ).toBe('provider timed out');
    expect(
      diagnosisInterruptionReason('failed', 'output limit reached', '')
    ).toBe('output limit reached');
    expect(diagnosisInterruptionReason('analyzing', 'stale failure', '')).toBe(
      ''
    );
    expect(diagnosisInterruptionReason('analyzing', '', 'user stopped')).toBe(
      'user stopped'
    );
  });

  it('reports an unexpected stream error once', () => {
    const onError = vi.fn();
    vi.stubGlobal('EventSource', FakeEventSource);
    openDiagnosisEventStream(
      'session-1',
      0,
      () => '/events',
      () => {},
      onError
    );
    FakeEventSource.current?.onerror?.();
    FakeEventSource.current?.onerror?.();
    expect(onError).toHaveBeenCalledOnce();
  });

  it('deduplicates SSE events and keeps causal data in snapshots', () => {
    const causal = {
      id: 'chain-1'
    } as DiagnosisSnapshot['causal_chains'][number];
    const current = snapshot({ causal_chains: [causal] });
    const next = appendDiagnosisEvent(
      current,
      'phase.changed',
      { phase: 'collecting' },
      2
    );
    expect(next?.events).toHaveLength(1);
    expect(appendDiagnosisEvent(next, 'phase.changed', {}, 2)).toBe(next);
    expect(next?.causal_chains).toEqual([causal]);
  });

  it('merges local live events and deduplicates committed messages', () => {
    const local = snapshot({
      messages: [
        {
          id: 'hidden',
          session_id: 'session-1',
          role: 'user',
          content: 'old',
          created_at: ''
        }
      ],
      events: [
        {
          id: 4,
          session_id: 'session-1',
          type: 'report.ready',
          payload: {},
          created_at: ''
        }
      ]
    });
    const remote = snapshot({
      session: { ...local.session, status: 'succeeded' },
      messages: [
        {
          id: 'hidden',
          session_id: 'session-1',
          role: 'user',
          content: 'old',
          created_at: ''
        }
      ],
      events: [
        {
          id: 3,
          session_id: 'session-1',
          type: 'assistant.delta',
          payload: {},
          created_at: ''
        }
      ]
    });
    const merged = mergeDiagnosisSnapshot(remote, local);
    expect(merged.eventCursor).toBe(4);
    expect(merged.snapshot.events?.map((event) => event.id)).toEqual([3, 4]);
    expect(merged.snapshot.messages).toEqual(remote.messages);
  });

  it('keeps a locally appended follow-up when the refresh response is stale', () => {
    const local = snapshot({
      messages: [
        {
          id: 'question-1',
          session_id: 'session-1',
          role: 'user',
          content: 'first',
          created_at: '2026-01-01T00:00:00Z'
        },
        {
          id: 'question-2',
          session_id: 'session-1',
          role: 'user',
          content: 'follow-up',
          created_at: '2026-01-01T00:00:01Z'
        }
      ]
    });
    const remote = snapshot({
      session: { ...local.session, status: 'analyzing' },
      messages: local.messages.slice(0, 1)
    });
    const merged = mergeDiagnosisSnapshot(remote, local);
    expect(merged.snapshot.messages.map((message) => message.id)).toEqual([
      'question-1',
      'question-2'
    ]);
  });

  it('does not append expired snapshot history after the newest answer', () => {
    const old = snapshot({
      messages: [
        {
          id: 'q',
          session_id: 'session-1',
          role: 'user',
          content: 'old',
          created_at: ''
        }
      ]
    });
    const remote = snapshot({
      runs: [
        {
          id: 'r',
          session_id: 'session-1',
          sequence: 1,
          question_message_id: 'q',
          status: 'succeeded'
        }
      ]
    });
    expect(mergeDiagnosisSnapshot(remote, old).snapshot.messages).toEqual([]);
  });

  it('keeps the streamed draft through tool calls until the canonical answer arrives', () => {
    const started = reduceDiagnosisStreamEvent(state, 'model.started', {}, 100);
    const withCandidate = reduceDiagnosisStreamEvent(
      { ...started.state, text: '候选回答' },
      'assistant.progress',
      { kind: 'tool_decision' },
      110
    );
    let draft = withCandidate.state;
    expect(draft.text).toBe('候选回答');
    for (const event of [
      'tool.requested',
      'tool.started',
      'tool.completed',
      'model.resumed',
      'model.started'
    ]) {
      draft = reduceDiagnosisStreamEvent(draft, event, {}).state;
      expect(draft.text).toBe('候选回答');
    }
    draft = reduceDiagnosisStreamEvent(draft, 'assistant.delta', {
      text: '续'
    }).state;
    draft = reduceDiagnosisStreamEvent(draft, 'assistant.delta', {
      text: '写'
    }).state;
    expect(draft.text).toBe('候选回答\n\n续写');
    expect(
      reduceDiagnosisStreamEvent(withCandidate.state, 'context.compacted', {})
        .state.generating
    ).toBe(true);
    const completed = reduceDiagnosisStreamEvent(draft, 'assistant.completed', {
      text: '候选回答\n\n续写\n\n最终回答'
    });
    expect(completed.state.text).toBe('候选回答\n\n续写\n\n最终回答');
    expect(completed.state.answerCompleted).toBe(true);
    expect(completed.state.generating).toBe(false);
    expect(completed.refresh).toBe(false);

    const reportReady = reduceDiagnosisStreamEvent(
      completed.state,
      'report.ready',
      {}
    );
    expect(reportReady.refresh).toBe(true);
    expect(reportReady.state.generating).toBe(false);
    expect(reportReady.state.answerCompleted).toBe(true);

    const reportWhileGenerating = reduceDiagnosisStreamEvent(
      { ...state, generating: true },
      'report.ready',
      {}
    );
    expect(reportWhileGenerating.state.generating).toBe(false);
    expect(reportWhileGenerating.state.answerCompleted).toBe(false);

    const completedPhase = reduceDiagnosisStreamEvent(
      completed.state,
      'phase.changed',
      { phase: 'analyzing' }
    );
    expect(completedPhase.state.generating).toBe(false);
  });

  it('keeps the explanation once across a tool call and a corrected answer', () => {
    const first = '初步看是数据库超时，我会核对日志。';
    const correction = '日志显示超时的是缓存请求。';
    const transcript = first + '\n\n' + correction;
    const events = [
      { type: 'assistant.delta', payload: { iteration: 1, text: first } },
      {
        type: 'assistant.progress',
        payload: {
          iteration: 1,
          text: first,
          kind: 'tool_decision',
          in_answer: true
        }
      },
      { type: 'tool.requested', payload: { iteration: 1, tool: 'lookup' } },
      { type: 'model.resumed', payload: { iteration: 1 } },
      { type: 'assistant.delta', payload: { iteration: 2, text: correction } }
    ].map((event, i) => ({
      ...event,
      id: i + 1,
      session_id: 'session-1',
      created_at: ''
    }));
    const live = events.reduce(
      (s, e) => reduceDiagnosisStreamEvent(s, e.type, e.payload).state,
      state
    );
    expect(live.text).toBe(transcript);
    expect(
      diagnosisLiveTimeline(snapshot({ events })).some(
        (item) => item.kind === 'analysis' && item.text === first
      )
    ).toBe(false);
    expect(
      reduceDiagnosisStreamEvent(live, 'assistant.completed', {
        text: transcript
      }).state.text
    ).toBe(transcript);
    expect(
      reduceDiagnosisStreamEvent(live, 'assistant.completed', {
        text: correction
      }).state.text
    ).toBe(correction);
  });

  it('clears stale streamed text on lease recovery and unverified cancellation', () => {
    const stale = {
      ...state,
      text: '旧回答',
      pendingParagraph: true,
      startedAt: 1
    };
    const restarted = reduceDiagnosisStreamEvent(
      stale,
      'execution.started',
      {},
      99
    );
    expect(restarted.state).toMatchObject({
      text: '',
      pendingParagraph: false,
      startedAt: 99,
      generating: true
    });
    const stopped = reduceDiagnosisStreamEvent(stale, 'diagnosis.cancelled', {
      answer_unverified: true
    });
    expect(stopped.state).toMatchObject({
      text: '',
      pendingParagraph: false,
      generating: false
    });
  });

  it('keeps user cancellation distinct from ordinary failures', () => {
    const cancelled = reduceDiagnosisStreamEvent(
      state,
      'diagnosis.cancelled',
      {}
    );
    expect(cancelled.state.generating).toBe(false);
    expect(cancelled.state.answerCompleted).toBe(false);
    expect(cancelled.state.interruptedReason).toBe('回答被取消。');
    expect(cancelled.refresh).toBe(true);

    const restarted = reduceDiagnosisStreamEvent(
      cancelled.state,
      'execution.started',
      {}
    );
    expect(restarted.state.generating).toBe(true);
    expect(restarted.state.interruptedReason).toBe('');
  });

  it('keeps a partial answer visible when the diagnosis is interrupted', () => {
    const partial = reduceDiagnosisStreamEvent(
      { ...state, generating: true },
      'assistant.partial',
      { text: '已经生成的部分回答。' }
    );
    const interrupted = reduceDiagnosisStreamEvent(
      partial.state,
      'diagnosis.failed',
      { message: '模型连接中断' }
    );
    expect(interrupted.state.text).toBe('已经生成的部分回答。');
    expect(interrupted.state.interruptedReason).toBe('模型连接中断');
  });

  it('does not show the previous execution while a follow-up is queued', () => {
    const current = snapshot({
      messages: [
        {
          id: 'question-1',
          session_id: 'session-1',
          role: 'user',
          content: 'first question',
          created_at: ''
        },
        {
          id: 'question-2',
          session_id: 'session-1',
          role: 'user',
          content: 'follow-up question',
          created_at: ''
        }
      ],
      events: [
        {
          id: 1,
          session_id: 'session-1',
          type: 'execution.started',
          payload: {},
          created_at: ''
        },
        {
          id: 2,
          session_id: 'session-1',
          type: 'tool.requested',
          payload: { tool: 'old_tool', resource_id: 'r1', iteration: 1 },
          created_at: ''
        },
        {
          id: 3,
          session_id: 'session-1',
          type: 'message.created',
          payload: { message_id: 'question-2', role: 'user' },
          created_at: ''
        }
      ]
    });
    expect(diagnosisLiveTimeline(current)).toEqual([]);
  });

  it('keeps the previous tool execution available while a follow-up runs', () => {
    const current = snapshot({
      session: { ...snapshot().session, status: 'analyzing' },
      messages: [
        {
          id: 'question-1',
          session_id: 'session-1',
          role: 'user',
          content: 'first',
          created_at: '2026-01-01T00:00:00Z'
        },
        {
          id: 'answer-1',
          session_id: 'session-1',
          role: 'assistant',
          content: 'first answer',
          created_at: '2026-01-01T00:00:01Z'
        },
        {
          id: 'question-2',
          session_id: 'session-1',
          role: 'user',
          content: 'follow-up',
          created_at: '2026-01-01T00:00:02Z'
        }
      ],
      runs: [
        {
          id: 'r-old',
          sequence: 1,
          session_id: 'session-1',
          answer_message_id: 'answer-1',
          status: 'succeeded'
        }
      ],
      events: [
        {
          id: 1,
          session_id: 'session-1',
          type: 'execution.started',
          payload: { run_id: 'r-old' },
          created_at: '2026-01-01T00:00:00Z'
        },
        {
          id: 2,
          session_id: 'session-1',
          type: 'tool.requested',
          payload: {
            run_id: 'r-old',
            tool: 'old_tool',
            resource_id: 'r1',
            iteration: 1
          },
          created_at: '2026-01-01T00:00:00Z'
        },
        {
          id: 3,
          session_id: 'session-1',
          type: 'tool.completed',
          payload: {
            run_id: 'r-old',
            tool: 'old_tool',
            resource_id: 'r1',
            iteration: 1,
            output: { ok: true }
          },
          created_at: '2026-01-01T00:00:01Z'
        },
        {
          id: 4,
          session_id: 'session-1',
          type: 'assistant.completed',
          payload: { run_id: 'r-old', text: 'first answer' },
          created_at: '2026-01-01T00:00:01Z'
        },
        {
          id: 5,
          session_id: 'session-1',
          type: 'message.created',
          payload: { run_id: 'r-new', message_id: 'question-2', role: 'user' },
          created_at: '2026-01-01T00:00:02Z'
        },
        {
          id: 6,
          session_id: 'session-1',
          type: 'execution.started',
          payload: { run_id: 'r-new' },
          created_at: '2026-01-01T00:00:03Z'
        },
        {
          id: 7,
          session_id: 'session-1',
          type: 'tool.requested',
          payload: {
            run_id: 'r-new',
            tool: 'new_tool',
            resource_id: 'r1',
            iteration: 1
          },
          created_at: '2026-01-01T00:00:03Z'
        },
        {
          id: 8,
          session_id: 'session-1',
          type: 'tool.completed',
          payload: {
            run_id: 'r-new',
            tool: 'new_tool',
            resource_id: 'r1',
            iteration: 1,
            output: { ok: true }
          },
          created_at: '2026-01-01T00:00:04Z'
        }
      ]
    });
    const previous = diagnosisAssistantTimeline(current, 'answer-1');
    expect(
      previous.some((item) =>
        item.actions?.some((action) => action.tool === 'old_tool')
      )
    ).toBe(true);
    expect(
      previous.some((item) =>
        item.actions?.some((action) => action.tool === 'new_tool')
      )
    ).toBe(false);
    const currentAnswer = diagnosisAssistantTimeline(
      {
        ...current,
        runs: [
          ...current.runs,
          {
            id: 'r-new',
            session_id: 'session-1',
            sequence: 2,
            status: 'succeeded',
            answer_message_id: 'answer-2'
          }
        ],
        messages: [
          ...current.messages,
          {
            id: 'answer-2',
            session_id: 'session-1',
            role: 'assistant',
            content: 'follow-up answer',
            created_at: '2026-01-01T00:00:04Z'
          }
        ],
        session: { ...current.session, status: 'succeeded' }
      },
      'answer-2'
    );
    expect(
      currentAnswer.some((item) =>
        item.actions?.some((action) => action.tool === 'new_tool')
      )
    ).toBe(true);
  });

  it('binds a visible edited answer to its question-matching execution', () => {
    const current = snapshot({
      messages: [
        {
          id: 'question-0',
          session_id: 'session-1',
          role: 'user',
          content: 'kept question',
          created_at: '2026-01-01T00:00:01Z'
        },
        {
          id: 'answer-0',
          session_id: 'session-1',
          role: 'assistant',
          content: 'kept',
          created_at: '2026-01-01T00:00:02Z'
        },
        {
          id: 'question-new',
          session_id: 'session-1',
          role: 'user',
          content: 'new',
          created_at: '2026-01-01T00:00:10Z'
        },
        {
          id: 'answer-new',
          session_id: 'session-1',
          role: 'assistant',
          content: 'new answer',
          created_at: '2026-01-01T00:00:12Z'
        }
      ],
      runs: [
        {
          id: 'run-0',
          session_id: 'session-1',
          sequence: 1,
          question_message_id: 'question-0',
          status: 'succeeded',
          started_at: '2026-01-01T00:00:00Z'
        },
        {
          id: 'run-hidden',
          session_id: 'session-1',
          sequence: 2,
          question_message_id: 'question-hidden',
          status: 'succeeded',
          started_at: '2026-01-01T00:00:03Z'
        },
        {
          id: 'run-new',
          session_id: 'session-1',
          sequence: 3,
          question_message_id: 'question-new',
          answer_message_id: 'answer-new',
          attempt: 2,
          status: 'succeeded',
          started_at: '2026-01-01T00:00:11Z'
        }
      ],
      events: [
        {
          id: 1,
          session_id: 'session-1',
          type: 'execution.started',
          payload: {},
          created_at: '2026-01-01T00:00:00Z'
        },
        {
          id: 2,
          session_id: 'session-1',
          type: 'tool.requested',
          payload: { tool: 'old_tool', resource_id: 'r1' },
          created_at: '2026-01-01T00:00:01Z'
        },
        {
          id: 3,
          session_id: 'session-1',
          type: 'execution.started',
          payload: {},
          created_at: '2026-01-01T00:00:03Z'
        },
        {
          id: 4,
          session_id: 'session-1',
          type: 'tool.requested',
          payload: {
            run_id: 'run-new',
            attempt: 1,
            tool: 'hidden_tool',
            resource_id: 'r1'
          },
          created_at: '2026-01-01T00:00:04Z'
        },
        {
          id: 5,
          session_id: 'session-1',
          type: 'execution.started',
          payload: { run_id: 'run-new', attempt: 2 },
          created_at: '2026-01-01T00:00:11Z'
        },
        {
          id: 6,
          session_id: 'session-1',
          type: 'tool.requested',
          payload: {
            run_id: 'run-new',
            attempt: 2,
            tool: 'new_tool',
            resource_id: 'r1'
          },
          created_at: '2026-01-01T00:00:12Z'
        },
        {
          id: 7,
          session_id: 'session-1',
          type: 'tool.completed',
          payload: {
            run_id: 'run-new',
            attempt: 2,
            tool: 'new_tool',
            resource_id: 'r1',
            output: { ok: true }
          },
          created_at: '2026-01-01T00:00:13Z'
        }
      ]
    });
    const timeline = diagnosisAssistantTimeline(current, 'answer-new');
    expect(
      timeline.some((item) =>
        item.actions?.some((action) => action.tool === 'new_tool')
      )
    ).toBe(true);
    expect(
      timeline.some((item) =>
        item.actions?.some((action) => action.tool === 'hidden_tool')
      )
    ).toBe(false);
  });
});

it('retains paged evidence beyond the run window and invalidates it after replacement', () => {
  const evidence = Array.from({ length: 52 }, (_, i) => ({
    id: String(i),
    run_id: i === 51 ? 'older' : 'active',
    created_at: ''
  })) as DiagnosisSnapshot['evidence'];
  const runs = [
    {
      id: 'active',
      session_id: 'session-1',
      sequence: 52,
      attempt: 1,
      status: 'running' as const
    }
  ];
  const local = snapshot({
    runs,
    evidence,
    evidence_next: 'second',
    history_revision: 0
  });
  const remote = snapshot({
    runs,
    evidence: evidence.slice(0, 50),
    evidence_next: 'first',
    history_revision: 0
  });
  const merged = mergeDiagnosisSnapshot(remote, local).snapshot;
  expect(merged.evidence.length).toBe(52);
  expect(merged.evidence_next).toBe('second');
  const replaced = mergeDiagnosisSnapshot(
    { ...remote, history_revision: 1 },
    local
  ).snapshot;
  expect(replaced.evidence.length).toBe(50);
  expect(replaced.evidence_next).toBe('first');
});

it('keeps the latest executed turn when a chain finishes out of order or a question is queued', () => {
  const data = snapshot({
    runs: [
      { id: 'a', sequence: 1, status: 'succeeded' },
      { id: 'b', sequence: 2, status: 'succeeded' },
      { id: 'c', sequence: 3, status: 'queued' }
    ] as DiagnosisSnapshot['runs'],
    causal_chains: [
      { run_id: 'a', status: 'complete' },
      { run_id: 'b', status: 'partial' }
    ] as DiagnosisSnapshot['causal_chains']
  });
  expect(currentDiagnosisRun(data)?.id).toBe('b');
  expect(activeDiagnosisCausalChain(data)?.run_id).toBe('b');
  data.runs[2].status = 'running';
  expect(activeDiagnosisCausalChain(data)).toBeNull();
});
