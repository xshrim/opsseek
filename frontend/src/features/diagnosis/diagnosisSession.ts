import type { DiagnosisEvent, DiagnosisSnapshot } from '../../lib/api';

export function isDiagnosisRunning(status: string) {
  return ['queued', 'planning', 'collecting', 'analyzing'].includes(status);
}
export function currentDiagnosisRun(snapshot: DiagnosisSnapshot | null) {
  const runs = snapshot?.runs ?? [];
  for (let i = runs.length - 1; i >= 0; i--) {
    if (runs[i].status !== 'queued') return runs[i];
  }
  return undefined;
}

export function diagnosisActivity(snapshot: DiagnosisSnapshot | null) {
  const status = snapshot?.session.status ?? '';
  const paused =
    status === 'cancelled' && Boolean(snapshot?.queued_messages?.length);
  const run = currentDiagnosisRun(snapshot);
  const active = isDiagnosisRunning(status);
  return {
    active,
    paused,
    run: active && run?.status === 'running' ? run : undefined,
    canEdit: !active && !paused && !snapshot?.queued_messages?.length
  };
}

export function diagnosisInterruptionReason(
  status: string | undefined,
  persistedReason: string | undefined,
  liveReason: string
) {
  const live = liveReason.trim();
  if (live) return describeInterruption(live);
  return status === 'failed' || status === 'cancelled'
    ? describeInterruption((persistedReason ?? '').trim())
    : '';
}

function describeInterruption(reason: string) {
  return /provider response idle timeout/i.test(reason)
    ? '模型响应超时，未生成最终回答。'
    : reason;
}

export const diagnosisEventTypes = [
  'session.created',
  'phase.changed',
  'execution.started',
  'execution.skill.activated',
  'execution.skill.skipped',
  'execution.completed',
  'execution.cancelled',
  'execution.failed',
  'model.started',
  'model.resumed',
  'assistant.progress',
  'assistant.delta',
  'assistant.partial',
  'assistant.completed',
  'context.compacted',
  'tool.requested',
  'tool.started',
  'tool.completed',
  'tool.failed',
  'knowledge.requested',
  'knowledge.started',
  'knowledge.completed',
  'knowledge.failed',
  'investigation.updated',
  'investigation.progress',
  'evidence.collected',
  'report.ready',
  'causal_chain.ready',
  'causal_chain.failed',
  'diagnosis.succeeded',
  'diagnosis.failed',
  'diagnosis.cancelled',
  'message.created',
  'message.updated',
  'message.deleted',
  'diagnosis.guided',
  'messages.reordered',
  'target.removed',
  'targets.replaced',
  'target.added'
] as const;

export type DiagnosisEventStream = () => void;

export function endsDiagnosisStream(
  type: string,
  payload: Record<string, unknown>
) {
  return (
    (type === 'report.ready' && payload.chain_pending !== true) ||
    [
      'diagnosis.failed',
      'diagnosis.succeeded',
      'diagnosis.cancelled',
      'causal_chain.ready',
      'causal_chain.failed'
    ].includes(type)
  );
}

export function openDiagnosisEventStream(
  sessionID: string,
  after: number,
  eventsURL: (sessionID: string, after?: number) => string | URL,
  onEvent: (event: MessageEvent) => void,
  onError: (error: Error) => void = () => {}
): DiagnosisEventStream {
  const stream = new EventSource(eventsURL(sessionID, after));
  let reportedError = false;
  let closed = false;
  let terminalSeen = false;
  const stop = () => {
    if (closed) return;
    closed = true;
    stream.close();
  };
  const dispatch = (event: MessageEvent) => {
    if (closed) return;
    let payload = {};
    if (event.type === 'report.ready') {
      try {
        payload = JSON.parse(event.data) || {};
      } catch {
        /* invalid terminal payload */
      }
    }
    terminalSeen = endsDiagnosisStream(event.type, payload);
    onEvent(event);
    if (terminalSeen) stop();
  };
  stream.onmessage = dispatch;
  for (const type of diagnosisEventTypes) {
    stream.addEventListener(type, (event) => dispatch(event as MessageEvent));
  }
  stream.onerror = () => {
    // Native EventSource reconnects with the last received event id.
    if (!closed && !terminalSeen && !reportedError) {
      reportedError = true;
      onError(new Error('诊断实时连接暂时不可用，正在重试。'));
    }
  };
  return () => {
    stop();
  };
}

export function currentDiagnosisEvents(snapshot: DiagnosisSnapshot) {
  const attempts = new Map(
    (snapshot.runs ?? []).map((run) => [run.id, run.attempt])
  );
  return (snapshot.events ?? []).filter(({ payload }) => {
    const attempt = attempts.get(String(payload?.run_id));
    return (
      attempt === undefined ||
      payload?.attempt == null ||
      Number(payload.attempt) === attempt
    );
  });
}

export function appendDiagnosisEvent(
  snapshot: DiagnosisSnapshot | null,
  type: string,
  payload: Record<string, unknown>,
  id: number,
  createdAt = new Date().toISOString()
) {
  if (!snapshot || !id) return snapshot;
  const current = snapshot.events ?? [];
  const ordered = id > (current.at(-1)?.id ?? 0);
  if (!ordered && current.some((item) => item.id === id)) return snapshot;
  const item: DiagnosisEvent = {
    id,
    session_id: snapshot.session.id,
    type,
    payload,
    created_at: createdAt
  };
  const run = snapshot.runs.find((item) => item.id === payload.run_id);
  const attempt = Number(payload.attempt);
  if (attempt && attempt < (run?.attempt ?? 0)) return snapshot;
  const retry = run && attempt > (run.attempt ?? 0);
  const retained = retry
    ? current.filter((e) => e.payload?.run_id !== run.id || !e.payload.attempt)
    : current;
  const phase = type === 'phase.changed' ? payload.phase : undefined;
  const session =
    phase === 'planning' || phase === 'collecting' || phase === 'analyzing'
      ? ({
          ...snapshot.session,
          status: phase
        } satisfies DiagnosisSnapshot['session'])
      : snapshot.session;
  const runs =
    phase === 'planning' || type === 'execution.started'
      ? snapshot.runs.map((run) =>
          run.id === payload.run_id
            ? {
                ...run,
                status: 'running' as const,
                attempt: attempt || run.attempt
              }
            : run
        )
      : snapshot.runs;
  return {
    ...snapshot,
    session,
    runs,
    evidence: retry
      ? snapshot.evidence.filter((e) => e.run_id !== run.id)
      : snapshot.evidence,
    events: ordered
      ? [...retained, item]
      : [...retained, item].sort((a, b) => a.id - b.id)
  };
}

export function mergeDiagnosisSnapshot(
  snapshot: DiagnosisSnapshot,
  localSnapshot: DiagnosisSnapshot | null
) {
  if (
    localSnapshot?.session.id !== snapshot.session.id ||
    localSnapshot.history_revision !== snapshot.history_revision
  )
    localSnapshot = null;
  const localEvents = localSnapshot?.events ?? [];
  const remote = currentDiagnosisEvents(snapshot);
  const cursor = remote.at(-1)?.id ?? 0;
  const runs = new Map(snapshot.runs.map((run) => [run.id, run]));
  const events = [
    ...remote,
    ...localEvents.filter((event) => {
      if (event.id <= cursor) return false;
      const id = event.payload?.run_id;
      if (!id) return true;
      const run = runs.get(String(id));
      return (
        !!run &&
        (!event.payload?.attempt || run.attempt === event.payload.attempt)
      );
    })
  ];
  const latestPhase = events
    .slice(remote.length)
    .reverse()
    .find(
      (e) =>
        e.type === 'phase.changed' &&
        e.payload?.run_id &&
        runs.get(String(e.payload.run_id))?.status === 'running'
    )?.payload?.phase;
  const mergedMessages = new Map(
    snapshot.messages.map((message) => [message.id, message])
  );
  const mergedQueuedMessages = new Map(
    (snapshot.queued_messages ?? []).map((message) => [message.id, message])
  );
  const mergedEvidence = new Map(
    snapshot.evidence.map((item) => [item.id, item])
  );
  let evidenceNext = snapshot.evidence_next;
  if (localSnapshot) {
    // A page of evidence can include turns outside the current conversation page.
    const overlap = localSnapshot.evidence.some((item) =>
      mergedEvidence.has(item.id)
    );
    const previous = new Map(localSnapshot.runs.map((run) => [run.id, run]));
    for (const item of localSnapshot.evidence) {
      const run = runs.get(item.run_id ?? '');
      if (
        (!run || previous.get(run.id)?.attempt === run.attempt) &&
        !mergedEvidence.has(item.id)
      )
        mergedEvidence.set(item.id, item);
    }
    if (overlap && mergedEvidence.size > snapshot.evidence.length)
      evidenceNext = localSnapshot.evidence_next;
    // Preserve only optimistic questions. Older turns that have left the
    // server window must never reappear below the newest answer.
    const committed = new Set(
      [...snapshot.runs, ...localSnapshot.runs].map(
        (run) => run.question_message_id
      )
    );
    for (const message of localSnapshot.messages) {
      if (
        message.role === 'user' &&
        !committed.has(message.id) &&
        !mergedQueuedMessages.has(message.id) &&
        !mergedMessages.has(message.id)
      )
        mergedMessages.set(message.id, message);
    }
  }
  return {
    snapshot: {
      ...snapshot,
      session:
        latestPhase === 'planning' ||
        latestPhase === 'collecting' ||
        latestPhase === 'analyzing'
          ? {
              ...snapshot.session,
              status: latestPhase as DiagnosisSnapshot['session']['status']
            }
          : snapshot.session,
      evidence_next: evidenceNext,
      events,
      evidence: [...mergedEvidence.values()].sort(
        (left, right) =>
          Date.parse(right.created_at) - Date.parse(left.created_at) ||
          right.id.localeCompare(left.id)
      ),
      messages: [...mergedMessages.values()],
      queued_messages: [...mergedQueuedMessages.values()]
    },
    eventCursor: events.at(-1)?.id ?? 0
  };
}

export type DiagnosisStreamState = {
  text: string;
  pendingParagraph: boolean;
  startedAt: number;
  generating: boolean;
  answerCompleted: boolean;
  liveProcessExpanded: boolean;
  interruptedReason: string;
};

export type DiagnosisStreamTransition = {
  state: DiagnosisStreamState;
  refresh: boolean;
};

function diagnosisFailureReason(
  eventType: string,
  payload: Record<string, unknown>
) {
  const reason = String(
    payload.error ?? payload.message ?? payload.error_message ?? ''
  ).trim();
  const timedOut =
    /(?:context\s+)?deadline exceeded/i.test(reason) ||
    String(payload.error_code ?? payload.code ?? '').toLowerCase() ===
      'timeout';
  const tokenBudget =
    String(payload.error_code ?? payload.code ?? '').toLowerCase() ===
      'token_budget' || /token budget exceeded/i.test(reason);
  if (/provider response idle timeout/i.test(reason))
    return describeInterruption(reason);
  if (timedOut)
    return payload.answer_unverified === true
      ? '诊断执行超时，请查看已采集的证据和待核实项。'
      : '诊断执行超时，已保留已生成内容。';
  if (tokenBudget)
    return reason || '模型累计上下文预算已用尽，已保留已生成内容。';
  return (
    reason ||
    (eventType === 'execution.cancelled' || eventType === 'diagnosis.cancelled'
      ? '回答被取消。'
      : '回答生成失败。')
  );
}

export function reduceDiagnosisStreamEvent(
  previous: DiagnosisStreamState,
  eventType: string,
  payload: Record<string, unknown>,
  now = Date.now()
): DiagnosisStreamTransition {
  const state = { ...previous };
  let refresh = false;
  const ensureStarted = () => {
    state.startedAt ||= now;
  };

  if (eventType === 'model.started') {
    ensureStarted();
    state.generating = true;
    state.interruptedReason = '';
  } else if (eventType === 'assistant.delta') {
    const text = String(payload.text ?? '');
    if (text) {
      if (state.pendingParagraph && state.text && !state.text.endsWith('\n\n'))
        state.text += state.text.endsWith('\n') ? '\n' : '\n\n';
      state.pendingParagraph = false;
      state.text += text;
      ensureStarted();
    }
    state.generating = true;
  } else if (eventType === 'assistant.progress') {
    state.generating = true;
    ensureStarted();
  } else if (eventType === 'model.resumed') {
    // Keep the streamed draft visible until the canonical answer arrives.
    state.pendingParagraph = true;
    state.generating = true;
  } else if (eventType === 'assistant.completed') {
    const finalText = String(payload.text ?? '');
    if (finalText) state.text = finalText;
    state.answerCompleted = true;
    state.interruptedReason = '';
    state.liveProcessExpanded = false;
    // The model has finished the visible answer. Report persistence and
    // causal-chain compilation may continue, but that is not answer generation
    // and must not leave the composer showing "正在思考".
    state.generating = false;
  } else if (eventType === 'assistant.partial') {
    const partialText = String(payload.text ?? '');
    if (partialText) {
      state.text = partialText;
      ensureStarted();
    }
    state.generating = false;
    state.answerCompleted = false;
  } else if (eventType === 'context.compacted') {
    state.generating = true;
  } else if (
    eventType === 'execution.started' ||
    eventType.startsWith('knowledge.') ||
    eventType === 'tool.requested' ||
    eventType === 'tool.started' ||
    eventType === 'tool.completed' ||
    eventType === 'tool.failed' ||
    eventType === 'investigation.updated' ||
    eventType === 'investigation.progress' ||
    eventType === 'phase.changed'
  ) {
    if (eventType === 'execution.started') {
      state.text = '';
      state.pendingParagraph = false;
      state.startedAt = now;
      state.answerCompleted = false;
      state.interruptedReason = '';
    }
    if (!state.answerCompleted) state.generating = true;
    ensureStarted();
  } else if (
    eventType === 'execution.failed' ||
    eventType === 'execution.cancelled' ||
    eventType === 'diagnosis.failed' ||
    eventType === 'diagnosis.cancelled'
  ) {
    if (payload.answer_unverified === true) {
      state.text = '';
      state.pendingParagraph = false;
    }
    state.interruptedReason = diagnosisFailureReason(eventType, payload);
    state.generating = false;
    state.answerCompleted = false;
    // The diagnosis marker follows the Engine events in the same commit.
    refresh = eventType.startsWith('diagnosis.');
  } else if (
    eventType === 'causal_chain.ready' ||
    eventType === 'causal_chain.failed'
  ) {
    refresh = true;
  } else if (eventType === 'report.ready') {
    // report.ready is the durable terminal marker. If the completion event
    // was lost or reordered, the composer must still leave the thinking state.
    state.generating = false;
    refresh = true;
  }

  return { state, refresh };
}

// Rebuild only the active attempt, before using the snapshot's SSE cursor.
export function restoreDiagnosisStream(
  snapshot: DiagnosisSnapshot
): DiagnosisStreamState {
  let state: DiagnosisStreamState = {
    text: '',
    pendingParagraph: false,
    startedAt: 0,
    generating: true,
    answerCompleted: false,
    interruptedReason: '',
    liveProcessExpanded: false
  };
  if (snapshot.session.status === 'queued') return state;
  const active = snapshot.runs.find((run) => run.status === 'running');
  for (const event of snapshot.events ?? []) {
    const payload = event.payload ?? {};
    if (
      active &&
      (payload.run_id !== active.id || payload.attempt !== active.attempt)
    )
      continue;
    state = reduceDiagnosisStreamEvent(
      state,
      event.type,
      payload,
      Date.parse(event.created_at) || Date.now()
    ).state;
  }
  return state;
}

export function prependDiagnosisHistory(
  current: DiagnosisSnapshot,
  older: DiagnosisSnapshot
): DiagnosisSnapshot {
  const unique = <T extends { id: string | number }>(items: T[]) => [
    ...new Map(items.map((item) => [item.id, item])).values()
  ];
  if (
    !current.before_sequence ||
    current.session.id !== older.session.id ||
    current.history_revision !== older.history_revision
  )
    return current;
  const boundary = current.before_sequence;
  const history = older.runs.filter(
    (run) =>
      run.sequence < boundary &&
      run.status !== 'running' &&
      run.status !== 'queued' &&
      !current.runs.some((r) => r.id === run.id)
  );
  const historyIDs = new Set(history.map((run) => run.id));
  const runs = unique([...history, ...current.runs]).sort(
    (a, b) => a.sequence - b.sequence
  );
  const sequence = new Map<string, number>();
  for (const run of runs) {
    if (run.question_message_id)
      sequence.set(run.question_message_id, 2 * run.sequence);
    if (run.answer_message_id)
      sequence.set(run.answer_message_id, 2 * run.sequence + 1);
  }
  return {
    ...current,
    before_sequence: older.before_sequence,
    runs,
    messages: unique([
      ...older.messages.filter((m) => sequence.has(m.id)),
      ...current.messages
    ]).sort(
      (a, b) =>
        (sequence.get(a.id) ?? Infinity) - (sequence.get(b.id) ?? Infinity)
    ),
    evidence: current.evidence,
    causal_chains: unique([
      ...current.causal_chains,
      ...older.causal_chains.filter((item) => historyIDs.has(item.run_id))
    ]),
    events: unique([
      ...currentDiagnosisEvents(older).filter((event) =>
        historyIDs.has(String(event.payload?.run_id))
      ),
      ...(current.events ?? [])
    ]).sort((a, b) => a.id - b.id)
  };
}
