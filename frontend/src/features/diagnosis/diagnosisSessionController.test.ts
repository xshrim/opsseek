import { afterEach, describe, expect, it, vi } from 'vitest';
import type {
  DiagnosisMessage,
  DiagnosisSession,
  DiagnosisSnapshot
} from '../../lib/api';
import { diagnosisHasPersistedNewAnswer } from './diagnosisPresentation';
import { createDiagnosisSessionController } from './diagnosisSessionController';

class ControllerEventSource {
  static current: ControllerEventSource | null = null;
  onmessage: ((event: MessageEvent) => void) | null = null;
  onerror: (() => void) | null = null;
  listeners = new Map<string, (event: MessageEvent) => void>();
  close = vi.fn();

  constructor(_url: string | URL) {
    ControllerEventSource.current = this;
  }

  addEventListener(type: string, listener: EventListener) {
    this.listeners.set(type, listener as (event: MessageEvent) => void);
  }

  emit(type: string, id: number, payload: Record<string, unknown>) {
    const event = {
      type,
      lastEventId: String(id),
      data: JSON.stringify(payload)
    } as MessageEvent;
    (this.listeners.get(type) ?? this.onmessage)?.(event);
  }

  emitError() {
    this.onerror?.();
  }
}

function message(
  id: string,
  role: DiagnosisMessage['role'],
  content: string
): DiagnosisMessage {
  return {
    id,
    session_id: 'session-1',
    role,
    content,
    created_at: `2026-01-01T00:00:${id.slice(-1).padStart(2, '0')}Z`
  };
}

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

function createHarness(
  remote: DiagnosisSnapshot,
  getSelectedDiagnosisId: () => string = () => 'session-1'
) {
  let current = snapshot();
  let streamState = {
    text: '',
    pendingParagraph: false,
    startedAt: 0,
    generating: true,
    answerCompleted: false,
    liveProcessExpanded: true,
    interruptedReason: ''
  };
  const updatedSessions: DiagnosisSession[] = [];
  const api = {
    diagnosisSessions: vi.fn(async () => []),
    diagnosisSession: vi.fn(async (_id: string) => remote),
    diagnosisEventsURL: vi.fn(() => '/events'),
    updateDiagnosisQueuedMessage: vi.fn(),
    deleteDiagnosisQueuedMessage: vi.fn(),
    guideDiagnosisQueuedMessage: vi.fn(),
    reorderDiagnosisQueuedMessages: vi.fn(),
    cancelDiagnosis: vi.fn(async () => {}),
    startDiagnosis: vi.fn(),
    setDiagnosisCollaboration: vi.fn(),
    setDiagnosisSharing: vi.fn(),
    askDiagnosis: vi.fn(),
    addDiagnosisTarget: vi.fn(),
    replaceDiagnosisTargets: vi.fn(),
    deleteDiagnosis: vi.fn()
  };
  const onError = vi.fn();
  const onConnectionChange = vi.fn();
  const controller = createDiagnosisSessionController({
    onConnectionChange,
    api,
    getSelectedDiagnosisId,
    getSnapshot: () => current,
    setSnapshot: (value) => (current = value),
    resetStreamState: () => {},
    setSubmissionPending: () => {},
    isSubmissionPending: () => false,
    getStopRequested: () => false,
    setStopRequested: () => {},
    getStreamState: () => streamState,
    setStreamState: (value) => (streamState = value),
    updateSession: (value) => updatedSessions.push(value),
    onError
  });
  return {
    onError,
    onConnectionChange,
    controller,
    api,
    getSnapshot: () => current,
    getStreamState: () => streamState,
    updatedSessions
  };
}

describe('diagnosis session controller lifecycle', () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    ControllerEventSource.current = null;
  });

  it('retains requested history across refreshes and uses the server cursor', async () => {
    const page = (n: number) =>
      snapshot({
        before_sequence: n > 1 ? n : undefined,
        runs: [
          {
            id: 'r' + n,
            sequence: n,
            session_id: 'session-1',
            status: 'succeeded',
            question_message_id: 'q' + n
          }
        ],
        messages: [message('q' + n, 'user', '问题' + n)]
      });
    const h = createHarness(page(2));
    await h.controller.refresh();
    h.api.diagnosisSession.mockResolvedValueOnce(page(1));
    await h.controller.loadOlder();
    expect(h.api.diagnosisSession).toHaveBeenCalledWith('session-1', 2);
    await h.controller.refresh();
    expect(h.getSnapshot().messages.map((m) => m.id)).toEqual(['q1', 'q2']);
    expect(h.getSnapshot().before_sequence).toBeUndefined();
  });
  it('replays the active answer when a follow-up is queued', async () => {
    vi.stubGlobal('EventSource', ControllerEventSource);
    const h = createHarness(
      snapshot({
        runs: [
          {
            id: 'a',
            sequence: 1,
            status: 'running',
            attempt: 1,
            session_id: 'session-1',
            question_message_id: 'q1'
          },
          {
            id: 'b',
            sequence: 2,
            status: 'queued',
            session_id: 'session-1',
            question_message_id: 'q2'
          }
        ],
        events: [
          {
            id: 5,
            session_id: 'session-1',
            created_at: '',
            type: 'assistant.delta',
            payload: { run_id: 'a', attempt: 1, text: '回答中' }
          }
        ]
      })
    );
    await h.controller.followQuestion('session-1', 'q2');
    expect(h.getStreamState().text).toBe('回答中');
    expect(h.api.diagnosisEventsURL).toHaveBeenCalledWith('session-1', 5);
    ControllerEventSource.current?.emit('assistant.delta', 5, {
      run_id: 'a',
      attempt: 1,
      text: '回答中'
    });
    expect(h.getStreamState().text).toBe('回答中');
  });
  it('restores only the active attempt and replaces a draft with the canonical answer', () => {
    vi.stubGlobal('EventSource', ControllerEventSource);
    const remote = snapshot({
      runs: [
        {
          id: 'r',
          session_id: 'session-1',
          sequence: 1,
          status: 'running',
          attempt: 2
        }
      ],
      events: [1, 2].map((attempt) => ({
        id: attempt,
        session_id: 'session-1',
        type: 'assistant.delta',
        payload: {
          run_id: 'r',
          attempt,
          text: attempt === 1 ? '废弃' : '前半句'
        },
        created_at: ''
      }))
    });
    const h = createHarness(remote);
    h.controller.resume(remote);
    expect(h.getStreamState().text).toBe('前半句');
    expect(h.api.diagnosisEventsURL).toHaveBeenLastCalledWith('session-1', 2);
    ControllerEventSource.current?.emit('assistant.delta', 1, {
      run_id: 'r',
      attempt: 1,
      text: '旧轮次'
    });
    ControllerEventSource.current?.emit('assistant.delta', 2, {
      run_id: 'r',
      attempt: 2,
      text: '前半句'
    });
    ControllerEventSource.current?.emit('assistant.delta', 3, {
      run_id: 'r',
      attempt: 2,
      text: '尾'
    });
    expect(h.getStreamState().text).toBe('前半句尾');
    h.controller.resume(remote);
    expect(h.getStreamState().text).toBe('前半句尾');
    expect(h.api.diagnosisEventsURL).toHaveBeenLastCalledWith('session-1', 3);
    ControllerEventSource.current?.emit('assistant.completed', 4, {
      run_id: 'r',
      attempt: 2,
      text: '前半句后半句'
    });
    expect(h.getStreamState().text).toBe('前半句后半句');
  });
  it('restores a long answer at the snapshot cursor and ignores duplicate events', () => {
    vi.stubGlobal('EventSource', ControllerEventSource);
    const remote = snapshot({
      runs: [
        {
          id: 'active',
          session_id: 'session-1',
          sequence: 2,
          status: 'running',
          attempt: 1
        }
      ],
      events: Array.from({ length: 5000 }, (_, index) => ({
        id: index + 100,
        session_id: 'session-1',
        type: 'assistant.delta',
        payload: { run_id: 'active', attempt: 1, text: 'x' },
        created_at: ''
      }))
    });
    const h = createHarness(remote);
    h.controller.resume(remote);
    const stream = ControllerEventSource.current;
    expect(h.api.diagnosisEventsURL).toHaveBeenCalledWith('session-1', 5099);
    for (let id = 1; id <= 5001; id++) {
      stream?.emit('assistant.delta', id, {
        run_id: id === 1 ? 'previous' : 'active',
        attempt: 1,
        text: 'x'
      });
    }
    expect(h.getStreamState().text).toHaveLength(5000);
    expect(h.getStreamState().text).toBe('x'.repeat(5000));
  });
  it('retries synchronization when the terminal snapshot is temporarily unavailable', async () => {
    vi.useFakeTimers();
    vi.stubGlobal('EventSource', ControllerEventSource);
    const h = createHarness(
      snapshot({ session: { ...snapshot().session, status: 'succeeded' } })
    );
    h.api.diagnosisSession.mockRejectedValueOnce(new Error('offline'));
    h.controller.open('session-1');
    ControllerEventSource.current?.emit('report.ready', 5, {});
    await vi.advanceTimersByTimeAsync(550);
    expect(h.api.diagnosisSession).toHaveBeenCalledTimes(2);
    expect(h.getSnapshot().session.status).toBe('succeeded');
  });
  it('resumes the active session after cancellation fails', async () => {
    vi.stubGlobal('EventSource', ControllerEventSource);
    const h = createHarness(snapshot());
    h.api.cancelDiagnosis.mockRejectedValueOnce(new Error('offline'));
    h.controller.open('session-1');
    const first = ControllerEventSource.current;
    await h.controller.stop();
    expect(ControllerEventSource.current).not.toBe(first);
    expect(h.getStreamState().generating).toBe(true);
  });
  it('uses the answer id after the fiftieth turn and keeps an outstanding follow-up visible', () => {
    const runs = Array.from({ length: 50 }, (_, i) => ({
      id: 'r' + i,
      session_id: 'session-1',
      sequence: i + 2,
      question_message_id: 'q' + i,
      answer_message_id: 'a' + i,
      status: 'succeeded' as const
    }));
    const remote = snapshot({
      runs,
      messages: runs.flatMap((r) => [
        message(r.question_message_id, 'user', '问题'),
        message(r.answer_message_id, 'assistant', '回答')
      ])
    });
    expect(diagnosisHasPersistedNewAnswer(remote)).toBe(true);
    remote.runs.push({
      id: 'next',
      session_id: 'session-1',
      sequence: 52,
      status: 'queued'
    });
    expect(diagnosisHasPersistedNewAnswer(remote)).toBe(false);
  });
  it('ignores a session snapshot that resolves after the user switched sessions', async () => {
    let selectedSessionID = 'session-1';
    const harness = createHarness(snapshot(), () => selectedSessionID);
    let resolveFirst!: (value: DiagnosisSnapshot) => void;
    let resolveSecond!: (value: DiagnosisSnapshot) => void;
    harness.api.diagnosisSession.mockImplementation(
      (id: string) =>
        new Promise<DiagnosisSnapshot>((resolve) => {
          if (id === 'session-1') resolveFirst = resolve;
          else resolveSecond = resolve;
        })
    );

    const firstLoad = harness.controller.loadSnapshot('session-1');
    selectedSessionID = 'session-2';
    const secondLoad = harness.controller.loadSnapshot('session-2');
    const secondSnapshot = snapshot({
      session: { ...snapshot().session, id: 'session-2', title: '新会话' }
    });
    resolveSecond(secondSnapshot);

    await expect(secondLoad).resolves.toBe(secondSnapshot);
    resolveFirst(snapshot());
    await expect(firstLoad).resolves.toBeNull();
  });

  it('reconciles a durable report terminal event and stops generation', async () => {
    vi.stubGlobal('EventSource', ControllerEventSource);
    const remote = snapshot({
      session: { ...snapshot().session, status: 'succeeded' },
      messages: [
        message('q1', 'user', '检查状态'),
        message('a1', 'assistant', '已完成')
      ],
      runs: [
        {
          id: 'run-1',
          session_id: 'session-1',
          sequence: 1,
          question_message_id: 'q1',
          status: 'succeeded',
          started_at: ''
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
          type: 'assistant.completed',
          payload: { run_id: 'run-1', attempt: 1, text: '已完成' },
          created_at: ''
        },
        {
          id: 3,
          session_id: 'session-1',
          type: 'report.ready',
          payload: {},
          created_at: ''
        }
      ]
    });
    const harness = createHarness(remote);
    harness.controller.syncCursor(
      snapshot({ events: remote.events?.slice(0, 1) })
    );
    harness.controller.open('session-1');
    ControllerEventSource.current?.emit('report.ready', 3, {});
    await vi.waitFor(() =>
      expect(harness.getStreamState().generating).toBe(false)
    );
    expect(harness.getSnapshot().session.status).toBe('succeeded');
    expect(harness.updatedSessions.at(-1)?.status).toBe('succeeded');
    expect(ControllerEventSource.current?.close).toHaveBeenCalled();
  });

  it('backs off consecutive SSE failures even when snapshots succeed and cancels on close', async () => {
    vi.useFakeTimers();
    vi.stubGlobal('EventSource', ControllerEventSource);
    const h = createHarness(snapshot());
    h.controller.open('session-1');
    ControllerEventSource.current?.emitError();
    await vi.advanceTimersByTimeAsync(0);
    ControllerEventSource.current?.emitError();
    await vi.advanceTimersByTimeAsync(499);
    expect(h.api.diagnosisSession).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(1);
    expect(h.api.diagnosisSession).toHaveBeenCalledTimes(2);
    ControllerEventSource.current?.emitError();
    h.controller.close();
    await vi.advanceTimersByTimeAsync(2000);
    expect(h.api.diagnosisSession).toHaveBeenCalledTimes(2);
  });

  it('recovers after a longer outage without duplicating the draft or repeating errors', async () => {
    vi.useFakeTimers();
    vi.stubGlobal('EventSource', ControllerEventSource);
    const remote = snapshot({
      runs: [
        {
          id: 'a',
          session_id: 'session-1',
          status: 'running',
          attempt: 1,
          sequence: 1
        }
      ],
      events: [
        {
          id: 1,
          session_id: 'session-1',
          type: 'assistant.delta',
          payload: { run_id: 'a', attempt: 1, text: '已检查' },
          created_at: ''
        }
      ]
    });
    const h = createHarness(remote);
    for (let i = 0; i < 5; i++)
      h.api.diagnosisSession.mockRejectedValueOnce(new Error('offline'));
    h.controller.resume(remote);
    const first = ControllerEventSource.current;
    first?.emitError();
    await vi.advanceTimersByTimeAsync(15500);
    expect(ControllerEventSource.current).not.toBe(first);
    expect(h.api.diagnosisEventsURL).toHaveBeenLastCalledWith('session-1', 1);
    ControllerEventSource.current?.emit('assistant.delta', 1, {
      run_id: 'a',
      attempt: 1,
      text: '已检查'
    });
    ControllerEventSource.current?.emit('assistant.delta', 2, {
      run_id: 'a',
      attempt: 1,
      text: '服务'
    });
    expect(h.getStreamState().text).toBe('已检查服务');
    expect(h.onError).toHaveBeenCalledTimes(1);
    h.controller.close();
  });

  it('recovers after exhausting snapshot retries without stopping the remote run', async () => {
    vi.useFakeTimers();
    vi.stubGlobal('EventSource', ControllerEventSource);
    const remote = snapshot({
      runs: [
        {
          id: 'a',
          session_id: 'session-1',
          status: 'running',
          attempt: 1,
          sequence: 1
        }
      ]
    });
    const h = createHarness(remote);
    h.controller.resume(remote);
    for (let i = 0; i < 9; i++)
      h.api.diagnosisSession.mockRejectedValueOnce(new Error('offline'));
    ControllerEventSource.current?.emitError();
    await vi.advanceTimersByTimeAsync(120000);
    expect(h.onConnectionChange).toHaveBeenLastCalledWith('disconnected');
    expect(h.getStreamState().generating).toBe(false);
    expect(h.api.cancelDiagnosis).not.toHaveBeenCalled();
    h.controller.retryConnection();
    await vi.advanceTimersByTimeAsync(1);
    expect(h.getStreamState().generating).toBe(true);
    expect(h.onConnectionChange).toHaveBeenLastCalledWith('connected');
    h.controller.close();
    h.controller.retryConnection();
    expect(h.api.diagnosisSession).toHaveBeenCalledTimes(10);
  });

  it('stops recovery immediately if session access is revoked', async () => {
    vi.useFakeTimers();
    vi.stubGlobal('EventSource', ControllerEventSource);
    const h = createHarness(snapshot());
    h.api.diagnosisSession.mockRejectedValueOnce({ status: 403 });
    h.controller.open('session-1');
    ControllerEventSource.current?.emitError();
    await vi.advanceTimersByTimeAsync(120000);
    expect(h.api.diagnosisSession).toHaveBeenCalledTimes(1);
    expect(h.getStreamState().generating).toBe(false);
    expect(h.getStreamState().interruptedReason).toContain('无权访问');
  });

  it('refreshes before reopening a failed event stream', async () => {
    vi.stubGlobal('EventSource', ControllerEventSource);
    const harness = createHarness(snapshot());
    harness.controller.open('session-1');
    const first = ControllerEventSource.current;
    first?.emitError();

    await vi.waitFor(() =>
      expect(harness.api.diagnosisSession).toHaveBeenCalledWith('session-1')
    );
    await vi.waitFor(() =>
      expect(ControllerEventSource.current).not.toBe(first)
    );
  });

  it('recovers the saved partial answer if the stream drops before the failure event', async () => {
    vi.stubGlobal('EventSource', ControllerEventSource);
    const run = {
      id: 'a',
      session_id: 'session-1',
      sequence: 1,
      question_message_id: 'q1',
      attempt: 1
    };
    const partial = {
      ...message('m1', 'assistant', '已检查服务。\n\n发现连接超时。'),
      partial: true
    };
    const remote = snapshot({
      session: {
        ...snapshot().session,
        status: 'failed',
        error_code: 'provider',
        error_message: '模型连接中断'
      },
      messages: [message('q1', 'user', '检查服务'), partial],
      runs: [{ ...run, status: 'failed', answer_message_id: partial.id }]
    });
    const h = createHarness(remote);
    h.controller.resume(snapshot({ runs: [{ ...run, status: 'running' }] }));
    const stream = ControllerEventSource.current;
    stream?.emit('assistant.delta', 1, {
      run_id: run.id,
      attempt: run.attempt,
      text: '已检查服务。'
    });
    expect(h.getStreamState().text).toBe('已检查服务。');
    stream?.emitError();
    await vi.waitFor(() =>
      expect(h.getSnapshot().session.status).toBe('failed')
    );
    expect(h.getSnapshot().messages).toEqual(remote.messages);
    expect(h.getSnapshot().session.error_message).toBe('模型连接中断');
    expect(h.getStreamState()).toMatchObject({ text: '', generating: false });
    expect(ControllerEventSource.current).toBe(stream);
    expect(stream?.close).toHaveBeenCalled();
  });

  it('reopens after a manual stop to receive the cancellation event', async () => {
    vi.stubGlobal('EventSource', ControllerEventSource);
    const harness = createHarness(snapshot());
    harness.controller.open('session-1');
    const firstStream = ControllerEventSource.current;

    await harness.controller.stop();

    expect(harness.api.cancelDiagnosis).toHaveBeenCalledWith('session-1');
    expect(ControllerEventSource.current).not.toBe(firstStream);
    expect(harness.getStreamState().interruptedReason).toBe(
      '用户手动停止了当前回答。'
    );
  });

  it('reopens the stream when an old terminal event races with a queued follow-up', async () => {
    vi.stubGlobal('EventSource', ControllerEventSource);
    const remote = snapshot({
      session: { ...snapshot().session, status: 'queued' },
      messages: [
        message('q1', 'user', '旧问题'),
        message('a1', 'assistant', '旧回答'),
        message('q2', 'user', '追问')
      ],
      runs: [
        {
          id: 'run-1',
          session_id: 'session-1',
          sequence: 1,
          question_message_id: 'q1',
          status: 'succeeded',
          started_at: ''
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
          type: 'diagnosis.failed',
          payload: { message: '旧轮次失败' },
          created_at: ''
        }
      ]
    });
    const harness = createHarness(remote);
    const initial = snapshot({
      messages: remote.messages,
      runs: remote.runs,
      events: remote.events?.slice(0, 1)
    });
    harness.controller.syncCursor(initial);
    harness.controller.open('session-1');
    const firstStream = ControllerEventSource.current;
    firstStream?.emit('diagnosis.failed', 2, { message: '旧轮次失败' });
    await vi.waitFor(() =>
      expect(harness.getStreamState().generating).toBe(true)
    );
    await vi.waitFor(() =>
      expect(ControllerEventSource.current).not.toBe(firstStream)
    );
    expect(harness.getStreamState().interruptedReason).toBe('');
  });

  it.each(['cancelled', 'failed'] as const)(
    'does not reopen a %s session with an unanswered message',
    async (status) => {
      vi.stubGlobal('EventSource', ControllerEventSource);
      const remote = snapshot({
        session: { ...snapshot().session, status },
        messages: [message('q', 'user', '问题')],
        runs: []
      });
      const harness = createHarness(remote);
      harness.controller.open('session-1');
      const stream = ControllerEventSource.current;
      stream?.emit('diagnosis.' + status, 1, {});
      await vi.waitFor(() =>
        expect(harness.updatedSessions.at(-1)?.status).toBe(status)
      );
      expect(harness.getStreamState().generating).toBe(false);
      expect(ControllerEventSource.current).toBe(stream);
      expect(stream?.close).toHaveBeenCalled();
    }
  );
  it('hands off a pending report exactly once and keeps the next answer on late chain completion', async () => {
    vi.stubGlobal('EventSource', ControllerEventSource);
    const a = {
      id: 'a',
      sequence: 1,
      session_id: 'session-1',
      status: 'running' as const,
      attempt: 1
    };
    const b = { ...a, id: 'b', sequence: 2 };
    const next = snapshot({
      runs: [{ ...a, status: 'succeeded', causal_chain_status: 'queued' }, b],
      events: [
        {
          id: 3,
          session_id: 'session-1',
          type: 'assistant.delta',
          payload: { run_id: 'b', attempt: 1, text: 'B' },
          created_at: ''
        }
      ]
    });
    const h = createHarness(next);
    h.controller.resume(snapshot({ runs: [a] }));
    const stream = ControllerEventSource.current;
    stream?.emit('assistant.delta', 1, { run_id: 'a', attempt: 1, text: 'A' });
    stream?.emit('report.ready', 2, {
      run_id: 'a',
      attempt: 1,
      chain_pending: true
    });
    await vi.waitFor(() => expect(h.getStreamState().text).toBe('B'));
    expect(h.api.diagnosisSession).toHaveBeenCalledTimes(1);
    expect(h.getStreamState().generating).toBe(true);
    ControllerEventSource.current?.emit('causal_chain.ready', 4, {
      run_id: 'a',
      attempt: 1
    });
    await vi.waitFor(() =>
      expect(h.api.diagnosisEventsURL).toHaveBeenCalledTimes(3)
    );
    ControllerEventSource.current?.emit('assistant.delta', 5, {
      run_id: 'b',
      attempt: 1,
      text: '2'
    });
    expect(h.getStreamState().text).toBe('B2');
    h.controller.close();
  });
  it('drops superseded attempt output when a worker takes over', async () => {
    vi.stubGlobal('EventSource', ControllerEventSource);
    const run = {
      id: 'r',
      sequence: 1,
      session_id: 'session-1',
      status: 'running' as const,
      attempt: 1
    };
    const h = createHarness(snapshot({ runs: [{ ...run, attempt: 2 }] }));
    h.controller.resume(snapshot({ runs: [run] }));
    const stream = ControllerEventSource.current;
    stream?.emit('assistant.delta', 1, {
      run_id: 'r',
      attempt: 1,
      text: 'old'
    });
    stream?.emit('phase.changed', 2, {
      phase: 'planning',
      run_id: 'r',
      attempt: 2
    });
    stream?.emit('assistant.delta', 3, {
      run_id: 'r',
      attempt: 1,
      text: 'late'
    });
    stream?.emit('assistant.delta', 4, {
      run_id: 'r',
      attempt: 2,
      text: 'new'
    });
    await vi.waitFor(() => expect(h.updatedSessions.length).toBeGreaterThan(0));
    expect(h.getStreamState().text).toBe('new');
    expect(h.getSnapshot().events?.some((e) => e.payload?.attempt === 1)).toBe(
      false
    );
    h.controller.close();
  });
  it('retires a stopped draft once its partial answer is saved even with a paused queue', async () => {
    vi.stubGlobal('EventSource', ControllerEventSource);
    const run = {
      id: 'a',
      session_id: 'session-1',
      sequence: 1,
      question_message_id: 'q1',
      attempt: 1
    };
    const partial = { ...message('m1', 'assistant', 'partial'), partial: true };
    const next = message('q2', 'user', 'later');
    const remote = snapshot({
      session: { ...snapshot().session, status: 'cancelled' },
      messages: [message('q1', 'user', 'first'), partial],
      queued_messages: [next],
      runs: [
        { ...run, status: 'cancelled', answer_message_id: 'm1' },
        {
          ...run,
          id: 'b',
          sequence: 2,
          question_message_id: next.id,
          status: 'queued'
        }
      ]
    });
    const h = createHarness(remote);
    h.controller.resume(snapshot({ runs: [{ ...run, status: 'running' }] }));
    const stream = ControllerEventSource.current;
    stream?.emit('assistant.delta', 1, {
      run_id: 'a',
      attempt: 1,
      text: 'partial'
    });
    expect(h.getStreamState().text).toBe('partial');
    stream?.emit('diagnosis.cancelled', 2, { run_id: 'a', attempt: 1 });
    await vi.waitFor(() => expect(h.getStreamState().text).toBe(''));
    expect(
      h.getSnapshot().messages.filter((m) => m.role === 'assistant')
    ).toEqual([partial]);
    expect(h.getSnapshot().queued_messages).toEqual([next]);
  });
  it('keeps removed queue items out of expanded history', async () => {
    const first = {
      id: 'a',
      session_id: 'session-1',
      sequence: 1,
      question_message_id: 'q1',
      status: 'succeeded' as const
    };
    const removed = {
      ...first,
      id: 'b',
      sequence: 2,
      status: 'queued' as const,
      question_message_id: 'q2'
    };
    const h = createHarness(
      snapshot({
        before_sequence: 3,
        runs: [{ ...first, id: 'c', sequence: 3, question_message_id: 'q3' }]
      })
    );
    await h.controller.refresh();
    h.api.diagnosisSession.mockResolvedValueOnce(
      snapshot({
        runs: [first, removed],
        messages: [
          message('q1', 'user', 'keep'),
          message('q2', 'user', 'removed')
        ],
        events: [
          {
            id: 1,
            session_id: 'session-1',
            type: 'message.created',
            payload: { run_id: 'b' },
            created_at: ''
          }
        ]
      })
    );
    await h.controller.loadOlder();
    await h.controller.refresh();
    expect(h.getSnapshot().runs.map((r) => r.id)).toEqual(['a', 'c']);
    expect(h.getSnapshot().messages.map((m) => m.id)).toEqual(['q1']);
    expect(h.getSnapshot().events).toEqual([]);
  });
  it('receives a supplemental chain after the answer is committed', async () => {
    vi.stubGlobal('EventSource', ControllerEventSource);
    const remote = snapshot({
      session: { ...snapshot().session, status: 'succeeded' },
      runs: [
        {
          id: 'run-1',
          session_id: 'session-1',
          sequence: 1,
          status: 'succeeded',
          attempt: 1,
          causal_chain_status: 'queued'
        }
      ],
      events: []
    });
    const harness = createHarness(remote);
    const completed = snapshot({
      session: { ...remote.session, status: 'succeeded' },
      runs: [{ ...remote.runs[0], causal_chain_status: 'succeeded' }]
    });
    harness.api.diagnosisSession
      .mockResolvedValueOnce(remote)
      .mockResolvedValueOnce(completed);
    harness.controller.open('session-1');
    const initialStream = ControllerEventSource.current;
    initialStream?.emit('report.ready', 1, { chain_pending: true });
    await vi.waitFor(() => expect(harness.updatedSessions.length).toBe(1));
    await vi.waitFor(() =>
      expect(ControllerEventSource.current).not.toBe(initialStream)
    );
    const chainStream = ControllerEventSource.current;
    expect(chainStream?.close).not.toHaveBeenCalled();
    chainStream?.emit('causal_chain.ready', 2, {});
    await vi.waitFor(() => expect(chainStream?.close).toHaveBeenCalled());
    expect(harness.api.diagnosisSession).toHaveBeenCalledTimes(2);
  });
});
