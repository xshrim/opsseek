import type {
  DiagnosisMessage,
  DiagnosisMessageInput,
  DiagnosisSession,
  DiagnosisSnapshot,
  DiagnosisTarget,
  DiagnosisAttachment
} from '../../lib/api';
import {
  appendDiagnosisEvent,
  diagnosisActivity,
  endsDiagnosisStream,
  mergeDiagnosisSnapshot,
  openDiagnosisEventStream,
  reduceDiagnosisStreamEvent,
  restoreDiagnosisStream,
  prependDiagnosisHistory,
  type DiagnosisEventStream,
  type DiagnosisStreamState
} from './diagnosisSession';

type DiagnosisSessionAPI = {
  diagnosisSessions: (scopeID: string) => Promise<DiagnosisSession[]>;
  diagnosisSession: (id: string, before?: number) => Promise<DiagnosisSnapshot>;
  diagnosisEventsURL: (id: string, after?: number) => string | URL;
  cancelDiagnosis: (id: string) => Promise<void>;
  startDiagnosis: (body: {
    scope_id: string;
    title?: string;
    question: string;
    target_resource_ids: string[];
    provider_id?: string;
    model_name?: string;
    skill_id?: string;
    expert_id?: string;
    expert_group_id?: string;
    links?: string[];
    attachments?: DiagnosisAttachment[];
    scope_shared?: boolean;
    collaboration?: number;
  }) => Promise<DiagnosisSession>;
  setDiagnosisCollaboration: (
    id: string,
    collaboration: number
  ) => Promise<DiagnosisSession>;
  setDiagnosisSharing: (
    id: string,
    scopeShared: boolean
  ) => Promise<DiagnosisSession>;
  askDiagnosis: (
    id: string,
    body: DiagnosisMessageInput & { replace_message_id?: string }
  ) => Promise<DiagnosisMessage>;
  updateDiagnosisQueuedMessage: (
    sessionID: string,
    messageID: string,
    body: DiagnosisMessageInput
  ) => Promise<DiagnosisMessage>;
  deleteDiagnosisQueuedMessage: (
    sessionID: string,
    messageID: string
  ) => Promise<void>;
  guideDiagnosisQueuedMessage: (
    sessionID: string,
    messageID: string
  ) => Promise<void>;
  reorderDiagnosisQueuedMessages: (
    sessionID: string,
    messageIDs: string[]
  ) => Promise<void>;
  addDiagnosisTarget: (
    sessionID: string,
    resourceID: string
  ) => Promise<DiagnosisTarget>;
  removeDiagnosisTarget?: (
    sessionID: string,
    resourceID: string
  ) => Promise<void>;
  replaceDiagnosisTargets: (
    sessionID: string,
    resourceIDs: string[],
    applicationIDs: string[]
  ) => Promise<DiagnosisTarget[]>;
  deleteDiagnosis: (id: string) => Promise<void>;
};

export type DiagnosisConnection = 'connected' | 'reconnecting' | 'disconnected';
export type DiagnosisSessionControllerOptions = {
  onConnectionChange?: (state: DiagnosisConnection) => void;
  api: DiagnosisSessionAPI;
  getSelectedDiagnosisId: () => string;
  getSnapshot: () => DiagnosisSnapshot | null;
  setSnapshot: (snapshot: DiagnosisSnapshot) => void;
  resetStreamState: () => void;
  setSubmissionPending: (pending: boolean) => void;
  isSubmissionPending: () => boolean;
  getStopRequested: () => boolean;
  setStopRequested: (requested: boolean) => void;
  getStreamState: () => DiagnosisStreamState;
  setStreamState: (state: DiagnosisStreamState) => void;
  updateSession: (session: DiagnosisSession) => void;
  onError: (error: unknown, fallback: string) => void;
};

/**
 * Owns the asynchronous part of a diagnosis session while the diagnosis page
 * keeps the page-facing state. Keeping the callbacks narrow prevents the app
 * shell from knowing about SSE reconnection, event cursors, or refresh races.
 */
export function createDiagnosisSessionController(
  options: DiagnosisSessionControllerOptions
) {
  let eventStream: DiagnosisEventStream | null = null;
  let eventCursor = 0;
  let streamRunID = '';
  let streamAttempt = 0;

  let refreshToken = 0;
  let snapshotLoadToken = 0;
  let historySession = '';
  let stopping = false;
  let generation = 0;
  let streamFailures = 0;
  let retrySession = '';
  let retryTimer: ReturnType<typeof setTimeout> | undefined;
  let chainTimer: ReturnType<typeof setTimeout> | undefined;

  let connection: DiagnosisConnection = 'connected';
  function setConnection(next: DiagnosisConnection) {
    if (connection === next) return;
    connection = next;
    options.onConnectionChange?.(next);
  }

  function retryConnection() {
    const id = options.getSelectedDiagnosisId();
    if (!id || connection === 'connected') return;
    clearTimeout(retryTimer);
    streamFailures = 0;
    void reconnect(id, ++generation);
  }

  function close() {
    setConnection('connected');
    snapshotLoadToken++;
    refreshToken++;
    generation++;
    clearTimeout(retryTimer);
    clearTimeout(chainTimer);
    eventStream?.();
    eventStream = null;
  }

  function syncCursor(snapshot: DiagnosisSnapshot | null) {
    if (!snapshot) return;
    eventCursor = snapshot.events?.at(-1)?.id ?? 0;
  }

  function chainPending(snapshot: DiagnosisSnapshot) {
    return snapshot.runs.some(
      (run) =>
        run.causal_chain_status === 'queued' ||
        run.causal_chain_status === 'running'
    );
  }

  function watchChain(sessionID: string) {
    clearTimeout(chainTimer);
    const current = generation;
    chainTimer = setTimeout(() => {
      if (
        current !== generation ||
        sessionID !== options.getSelectedDiagnosisId()
      )
        return;
      void reconnect(sessionID, current);
    }, 30000);
  }

  function resume(snapshot: DiagnosisSnapshot) {
    const { run: activeRun, active } = diagnosisActivity(snapshot);
    if (activeRun) {
      if (
        eventStream &&
        streamRunID === activeRun.id &&
        streamAttempt === (activeRun.attempt ?? 0)
      ) {
        // Reconnect after the last consumed event without replaying the visible draft.
        open(snapshot.session.id);
        return;
      }
      streamRunID = activeRun.id;
      streamAttempt = activeRun.attempt ?? 0;
      options.setStreamState(restoreDiagnosisStream(snapshot));
      syncCursor(snapshot);
    } else {
      streamRunID = '';
      streamAttempt = 0;
      options.setStreamState({
        text: '',
        pendingParagraph: false,
        startedAt: 0,
        generating: active,
        answerCompleted: false,
        interruptedReason: '',
        liveProcessExpanded: false
      });
      syncCursor(snapshot);
    }
    if (active || chainPending(snapshot)) open(snapshot.session.id);
  }

  function handleEvent(sessionID: string, event: MessageEvent) {
    if (sessionID !== options.getSelectedDiagnosisId()) return;
    const eventID = Number(event.lastEventId) || 0;
    if (eventID > 0 && eventID <= eventCursor) return;
    if (eventID > 0) {
      eventCursor = Math.max(eventCursor, eventID);
    }
    let payload: Record<string, unknown> = {};
    try {
      payload = event.data ? JSON.parse(event.data) : {};
    } catch {
      payload = {};
    }
    const eventType = event.type || 'message';
    const terminal = endsDiagnosisStream(eventType, payload);
    const eventRunID = typeof payload.run_id === 'string' ? payload.run_id : '';
    const eventAttempt = Number(payload.attempt) || 0;
    const snapshot = options.getSnapshot();
    const knownRun = snapshot?.runs.find((r) => r.id === eventRunID);
    const stale =
      eventAttempt > 0 &&
      (eventAttempt < (knownRun?.attempt ?? 0) ||
        (eventRunID === streamRunID && eventAttempt < streamAttempt));
    if (stale) {
      if (terminal) void reconnect(sessionID, generation);
      return;
    }
    const starting =
      ((eventType === 'phase.changed' && payload.phase === 'planning') ||
        eventType === 'execution.started') &&
      !!eventRunID &&
      eventAttempt > 0 &&
      (eventRunID !== streamRunID || eventAttempt > streamAttempt);
    if (starting) {
      streamRunID = eventRunID;
      streamAttempt = eventAttempt;
      options.resetStreamState();
      options.setStreamState({
        ...options.getStreamState(),
        text: '',
        generating: true,
        startedAt: 0,
        pendingParagraph: false,
        answerCompleted: false,
        interruptedReason: '',
        liveProcessExpanded: false
      });
    }
    const nextSnapshot = appendDiagnosisEvent(
      snapshot,
      eventType,
      payload,
      eventCursor
    );
    if (nextSnapshot && nextSnapshot !== snapshot) {
      options.setSnapshot(nextSnapshot);
      if (nextSnapshot.session.status !== snapshot?.session.status)
        options.updateSession(nextSnapshot.session);
    }
    const currentRunEvent =
      streamRunID !== '' &&
      eventRunID === streamRunID &&
      eventAttempt === streamAttempt;
    const transition = currentRunEvent
      ? reduceDiagnosisStreamEvent(options.getStreamState(), eventType, payload)
      : { state: options.getStreamState(), refresh: false };
    if (currentRunEvent) options.setStreamState(transition.state);
    if (
      terminal ||
      eventType === 'report.ready' ||
      eventType === 'diagnosis.guided'
    ) {
      void reconnect(sessionID, generation);
      return;
    }
    if (
      starting ||
      transition.refresh ||
      [
        'message.created',
        'message.updated',
        'message.deleted',
        'messages.reordered',
        'target.added',
        'target.removed',
        'targets.replaced'
      ].includes(eventType)
    )
      void refresh(sessionID);
  }

  function retryDelay(attempt: number) {
    return Math.min(30_000, 500 * 2 ** Math.min(6, attempt));
  }

  async function reconnect(sessionID: string, current: number, attempt = 0) {
    if (
      current !== generation ||
      sessionID !== options.getSelectedDiagnosisId()
    )
      return;
    // Freeze this subscription before taking the snapshot that replaces it.
    eventStream?.();
    eventStream = null;
    clearTimeout(chainTimer);
    if (connection !== 'connected') setConnection('reconnecting');
    const ok = await refreshState(sessionID, true);
    if (
      current !== generation ||
      sessionID !== options.getSelectedDiagnosisId()
    )
      return;
    if (!ok) {
      setConnection('reconnecting');
      if (attempt < 8) {
        clearTimeout(retryTimer);
        retryTimer = setTimeout(
          () => void reconnect(sessionID, current, attempt + 1),
          retryDelay(attempt)
        );
      } else {
        setConnection('disconnected');
        options.setStreamState({
          ...options.getStreamState(),
          generating: false
        });
      }
      return;
    }
    const snapshot = options.getSnapshot();
    if (snapshot) resume(snapshot);
  }

  function open(sessionID: string) {
    close();
    if (retrySession !== sessionID) {
      streamFailures = 0;
      retrySession = sessionID;
    }
    const current = generation;
    const snapshot = options.getSnapshot();
    if (snapshot && chainPending(snapshot)) watchChain(sessionID);
    eventStream = openDiagnosisEventStream(
      sessionID,
      eventCursor,
      (id, after) => options.api.diagnosisEventsURL(id, after),
      (event) => {
        if (current !== generation) return;
        streamFailures = 0;
        handleEvent(sessionID, event);
      },
      (error) => {
        if (
          current !== generation ||
          sessionID !== options.getSelectedDiagnosisId()
        )
          return;
        eventStream = null;
        clearTimeout(chainTimer);
        setConnection('reconnecting');
        if (++streamFailures === 1) {
          options.onError(
            error,
            '诊断实时连接失败，请检查 API 服务和网络配置。'
          );
          void reconnect(sessionID, current);
          return;
        }
        const delay = retryDelay(streamFailures - 2);
        retryTimer = setTimeout(
          () => void reconnect(sessionID, current),
          delay
        );
      }
    );
  }

  async function followQuestion(sessionID: string, questionID: string) {
    const ok = await refreshState(sessionID);
    if (sessionID !== options.getSelectedDiagnosisId()) return;
    const snapshot = options.getSnapshot();
    if (
      ok &&
      snapshot?.runs.some((run) => run.question_message_id === questionID)
    ) {
      resume(snapshot);
    } else if (
      snapshot?.session.id === sessionID &&
      snapshot.messages.some((message) => message.id === questionID) &&
      !options.getStreamState().interruptedReason
    ) {
      // A local question can precede its snapshot. Resume at the last consumed event.
      open(sessionID);
    }
  }

  async function refreshState(
    sessionID = options.getSelectedDiagnosisId(),
    recovering = false
  ) {
    if (!sessionID || sessionID !== options.getSelectedDiagnosisId())
      return false;
    const currentRefreshToken = ++refreshToken;
    try {
      const snapshot = await options.api.diagnosisSession(sessionID);
      if (
        currentRefreshToken !== refreshToken ||
        sessionID !== options.getSelectedDiagnosisId()
      ) {
        return false;
      }
      const local = options.getSnapshot();
      const activeRun = snapshot.runs.find((r) => r.status === 'running');
      // A delayed page may still describe the queue before an observed start.
      if (
        eventStream &&
        streamRunID &&
        (snapshot.events?.at(-1)?.id ?? 0) < eventCursor &&
        (activeRun?.id !== streamRunID ||
          (activeRun.attempt ?? 0) < streamAttempt)
      )
        return false;
      const merged = mergeDiagnosisSnapshot(snapshot, local);
      const current = options.getSnapshot();
      // Only an explicit history request widens the live window.
      options.setSnapshot(
        historySession === sessionID && current?.session.id === sessionID
          ? prependDiagnosisHistory(merged.snapshot, current)
          : merged.snapshot
      );
      const state = options.getStreamState();
      const { active } = diagnosisActivity(merged.snapshot);
      options.setStreamState({
        ...state,
        generating: active && !state.answerCompleted && !state.interruptedReason
      });
      options.updateSession(merged.snapshot.session);
      if (!active && !chainPending(merged.snapshot)) {
        close();
        if (
          merged.snapshot.runs.some(
            (r) => r.id === streamRunID && r.answer_message_id
          )
        )
          options.setStreamState({
            ...options.getStreamState(),
            text: '',
            pendingParagraph: false
          });
      }
      return true;
    } catch (error) {
      if (
        currentRefreshToken !== refreshToken ||
        sessionID !== options.getSelectedDiagnosisId()
      )
        return false;
      const status = Number((error as { status?: number })?.status);
      const terminal = [401, 403, 404].includes(status);
      if (!recovering || terminal) options.onError(error, '诊断状态刷新失败');
      if (terminal) {
        close();
        options.setStreamState({
          ...options.getStreamState(),
          generating: false,
          interruptedReason:
            status === 401
              ? '登录状态已失效，请重新登录。'
              : '会话已删除或无权访问。'
        });
      }
      return false;
    }
  }

  async function refresh(
    sessionID = options.getSelectedDiagnosisId()
  ): Promise<void> {
    await refreshState(sessionID);
  }

  async function stop() {
    const state = options.getStreamState();
    if (
      (!state.generating &&
        options.getSnapshot()?.session.status !== 'queued') ||
      stopping
    )
      return;
    const interruptedState = {
      ...state,
      generating: false,
      interruptedReason: '用户手动停止了当前回答。'
    };
    if (options.isSubmissionPending()) {
      options.setStopRequested(true);
      options.setStreamState(interruptedState);
      return;
    }
    const sessionID = options.getSelectedDiagnosisId();
    if (!sessionID) {
      options.setStopRequested(true);
      options.setStreamState(interruptedState);
      return;
    }
    stopping = true;
    close();
    options.setStreamState(interruptedState);
    try {
      await options.api.cancelDiagnosis(sessionID);
      if (sessionID === options.getSelectedDiagnosisId()) open(sessionID);
    } catch (error) {
      if (sessionID !== options.getSelectedDiagnosisId()) return;
      options.onError(error, '停止请求失败，正在重新同步后台执行状态。');
      options.setStreamState(state);
      await reconnect(sessionID, generation);
    } finally {
      stopping = false;
    }
  }

  function prepareSubmission() {
    options.resetStreamState();
    options.setStopRequested(false);
    options.setSubmissionPending(true);
    options.setStreamState({
      ...options.getStreamState(),
      generating: true
    });
  }

  async function submit<T>(operation: () => Promise<T>) {
    const selected = options.getSelectedDiagnosisId();
    prepareSubmission();
    try {
      const result = await operation();
      if (selected !== options.getSelectedDiagnosisId())
        return { result, stopRequested: false };
      options.setSubmissionPending(false);
      return {
        result,
        stopRequested: options.getStopRequested()
      };
    } catch (error) {
      if (selected !== options.getSelectedDiagnosisId()) throw error;
      options.setSubmissionPending(false);
      options.setStreamState({
        ...options.getStreamState(),
        generating: false
      });
      throw error;
    }
  }

  function startDiagnosis(
    body: Parameters<DiagnosisSessionAPI['startDiagnosis']>[0]
  ) {
    return options.api.startDiagnosis(body);
  }

  function setDiagnosisCollaboration(sessionID: string, collaboration: number) {
    return options.api.setDiagnosisCollaboration(sessionID, collaboration);
  }

  function setDiagnosisSharing(sessionID: string, scopeShared: boolean) {
    return options.api.setDiagnosisSharing(sessionID, scopeShared);
  }

  function loadSessions(scopeID: string) {
    return options.api.diagnosisSessions(scopeID);
  }

  async function loadSnapshot(sessionID: string) {
    historySession = '';
    const token = ++snapshotLoadToken;
    const snapshot = await options.api.diagnosisSession(sessionID);
    if (
      token !== snapshotLoadToken ||
      sessionID !== options.getSelectedDiagnosisId()
    ) {
      return null;
    }
    options.updateSession(snapshot.session);
    return snapshot;
  }

  async function loadOlder() {
    const snapshot = options.getSnapshot();
    const before = snapshot?.before_sequence;
    if (!snapshot || !before) return;
    const token = snapshotLoadToken;
    const sessionID = snapshot.session.id;
    try {
      const older = await options.api.diagnosisSession(sessionID, before);
      const current = options.getSnapshot();
      if (
        sessionID !== options.getSelectedDiagnosisId() ||
        token !== snapshotLoadToken ||
        current?.session.id !== sessionID ||
        current.before_sequence !== before
      )
        return;
      historySession = sessionID;
      options.setSnapshot(prependDiagnosisHistory(current, older));
    } catch (error) {
      if (sessionID === options.getSelectedDiagnosisId())
        options.onError(error, '较早的诊断记录加载失败');
    }
  }

  function askDiagnosis(
    sessionID: string,
    body: Parameters<DiagnosisSessionAPI['askDiagnosis']>[1]
  ) {
    return options.api.askDiagnosis(sessionID, body);
  }

  const {
    updateDiagnosisQueuedMessage,
    deleteDiagnosisQueuedMessage,
    guideDiagnosisQueuedMessage,
    reorderDiagnosisQueuedMessages
  } = options.api;
  function addDiagnosisTarget(sessionID: string, resourceID: string) {
    return options.api.addDiagnosisTarget(sessionID, resourceID);
  }

  function removeDiagnosisTarget(sessionID: string, resourceID: string) {
    return (
      options.api.removeDiagnosisTarget?.(sessionID, resourceID) ??
      Promise.resolve()
    );
  }

  function replaceDiagnosisTargets(
    sessionID: string,
    resourceIDs: string[],
    applicationIDs: string[]
  ) {
    return options.api.replaceDiagnosisTargets(
      sessionID,
      resourceIDs,
      applicationIDs
    );
  }

  function deleteDiagnosis(sessionID: string) {
    return options.api.deleteDiagnosis(sessionID);
  }

  function deleteDiagnosisSessions(sessionIDs: string[]) {
    return Promise.all(
      sessionIDs.map((sessionID) => deleteDiagnosis(sessionID))
    );
  }

  return {
    addDiagnosisTarget,
    removeDiagnosisTarget,
    replaceDiagnosisTargets,
    askDiagnosis,
    updateDiagnosisQueuedMessage,
    deleteDiagnosisQueuedMessage,
    guideDiagnosisQueuedMessage,
    reorderDiagnosisQueuedMessages,
    close,
    deleteDiagnosis,
    deleteDiagnosisSessions,
    loadSessions,
    loadOlder,
    loadSnapshot,
    open,
    followQuestion,
    retryConnection,
    resume,
    refresh,
    stop,
    submit,
    startDiagnosis,
    setDiagnosisCollaboration,
    setDiagnosisSharing,
    syncCursor
  };
}
