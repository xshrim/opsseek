import type {
  DiagnosisMessage,
  DiagnosisSession,
  DiagnosisSnapshot,
  DiagnosisTarget,
  DiagnosisAttachment
} from '../../lib/api';
import {
  appendDiagnosisEvent,
  endsDiagnosisStream,
  mergeDiagnosisSnapshot,
  openDiagnosisEventStream,
  reduceDiagnosisStreamEvent,
  prependDiagnosisHistory,
  type DiagnosisEventStream,
  type DiagnosisStreamState
} from './diagnosisSession';

type DiagnosisSessionAPI = {
  diagnosisSessions: (scopeID: string) => Promise<DiagnosisSession[]>;
  diagnosisSession: (id: string, before?: number) => Promise<DiagnosisSnapshot>;
  diagnosisEventsURL: (
    id: string,
    after?: number,
    runID?: string,
    attempt?: number
  ) => string | URL;
  cancelDiagnosis: (id: string) => Promise<void>;
  startDiagnosis: (body: {
    scope_id: string;
    title?: string;
    question: string;
    target_resource_ids: string[];
    provider_id?: string;
    model_name?: string;
    skill_id?: string;
    skill_version_id?: string;
    expert_id?: string;
    expert_version_id?: string;
    expert_group_id?: string;
    expert_group_version_id?: string;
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
    body: {
      content: string;
      skill_id?: string;
      skill_version_id?: string;
      expert_id?: string;
      expert_version_id?: string;
      expert_group_id?: string;
      expert_group_version_id?: string;
      links?: string[];
      attachments?: DiagnosisAttachment[];
    }
  ) => Promise<DiagnosisMessage>;
  updateDiagnosisQueuedMessage?: (
    sessionID: string,
    messageID: string,
    content: string
  ) => Promise<DiagnosisMessage>;
  deleteDiagnosisQueuedMessage?: (
    sessionID: string,
    messageID: string
  ) => Promise<void>;
  guideDiagnosisQueuedMessage?: (
    sessionID: string,
    messageID: string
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
    resourceIDs: string[]
  ) => Promise<DiagnosisTarget[]>;
  deleteDiagnosis: (id: string) => Promise<void>;
};

export type DiagnosisSessionControllerOptions = {
  api: DiagnosisSessionAPI;
  getSelectedDiagnosisId: () => string;
  getSnapshot: () => DiagnosisSnapshot | null;
  setSnapshot: (snapshot: DiagnosisSnapshot) => void;
  getHiddenMessageIds: () => string[];
  resetStreamState: () => void;
  setSubmissionPending: (pending: boolean) => void;
  isSubmissionPending: () => boolean;
  getStopRequested: () => boolean;
  setStopRequested: (requested: boolean) => void;
  getStreamState: () => DiagnosisStreamState;
  setStreamState: (state: DiagnosisStreamState) => void;
  updateSession: (session: DiagnosisSession) => void;
  onError: (error: unknown, fallback: string) => void;
  isDiagnosisRunning: (status: string) => boolean;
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
  let retryTimer: ReturnType<typeof setTimeout> | undefined;
  let chainTimer: ReturnType<typeof setTimeout> | undefined;

  function close() {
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
    eventCursor = Math.max(
      0,
      ...(snapshot.events ?? []).map((event) => Number(event.id) || 0)
    );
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
    const activeRun = snapshot.runs.find((run) => run.status === 'running');
    if (activeRun && options.isDiagnosisRunning(snapshot.session.status)) {
      streamRunID = activeRun.id;
      streamAttempt = activeRun.attempt ?? 0;
      eventCursor = 0;
      options.setStreamState({
        text: '',
        turnBase: '',
        startedAt: 0,
        generating: true,
        answerCompleted: false,
        interruptedReason: '',
        liveProcessExpanded: false
      });
    } else {
      streamRunID = '';
      streamAttempt = 0;
      options.setStreamState({
        text: '',
        turnBase: '',
        startedAt: 0,
        generating: options.isDiagnosisRunning(snapshot.session.status),
        answerCompleted: false,
        interruptedReason: '',
        liveProcessExpanded: false
      });
      syncCursor(snapshot);
    }
    if (
      options.isDiagnosisRunning(snapshot.session.status) ||
      chainPending(snapshot)
    )
      open(snapshot.session.id, streamRunID, streamAttempt);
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
    if (
      !streamRunID &&
      eventRunID &&
      eventAttempt > 0 &&
      options.isDiagnosisRunning(options.getSnapshot()?.session.status ?? '')
    ) {
      streamRunID = eventRunID;
      streamAttempt = eventAttempt;
      options.setStreamState({
        text: '',
        turnBase: '',
        startedAt: 0,
        generating: true,
        answerCompleted: false,
        interruptedReason: '',
        liveProcessExpanded: false
      });
    }
    if (eventType === 'report.ready' && !terminal) {
      watchChain(sessionID);
      void reconnect(sessionID, generation);
    }
    const snapshot = options.getSnapshot();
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
    const queueChanged =
      eventType === 'message.created' ||
      eventType === 'message.updated' ||
      eventType === 'message.deleted' ||
      eventType === 'diagnosis.guided';
    if (!transition.refresh && !terminal && !queueChanged) return;

    if (terminal) {
      void reconnect(sessionID, generation);
      return;
    }
    void refresh(sessionID);
  }

  async function reconnect(sessionID: string, current: number, attempt = 0) {
    const ok = await refreshState(sessionID);
    if (
      current !== generation ||
      sessionID !== options.getSelectedDiagnosisId()
    )
      return;
    if (!ok) {
      if (attempt < 4) {
        clearTimeout(retryTimer);
        retryTimer = setTimeout(
          () => void reconnect(sessionID, current, attempt + 1),
          500 * 2 ** attempt
        );
      } else {
        options.onError(
          new Error('请重新打开会话以同步最新结果。'),
          '诊断状态同步失败'
        );
      }
      return;
    }
    const snapshot = options.getSnapshot();
    if (snapshot) resume(snapshot);
  }

  function open(sessionID: string, runID = '', attempt = 0) {
    close();
    const current = generation;
    const snapshot = options.getSnapshot();
    if (snapshot && chainPending(snapshot)) watchChain(sessionID);
    eventStream = openDiagnosisEventStream(
      sessionID,
      eventCursor,
      (id, after) => options.api.diagnosisEventsURL(id, after, runID, attempt),
      (event) => {
        if (current === generation) handleEvent(sessionID, event);
      },
      (error) => {
        if (
          current !== generation ||
          sessionID !== options.getSelectedDiagnosisId()
        )
          return;
        options.onError(error, '诊断实时连接失败，请检查 API 服务和网络配置。');
        void reconnect(sessionID, current);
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

  async function refreshState(sessionID = options.getSelectedDiagnosisId()) {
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
      const merged = mergeDiagnosisSnapshot(
        snapshot,
        options.getSnapshot(),
        options.getHiddenMessageIds()
      );
      const current = options.getSnapshot();
      // Only an explicit history request widens the live window.
      options.setSnapshot(
        historySession === sessionID && current?.session.id === sessionID
          ? prependDiagnosisHistory(
              merged.snapshot,
              current,
              options.getHiddenMessageIds()
            )
          : merged.snapshot
      );
      const state = options.getStreamState();
      const active = options.isDiagnosisRunning(merged.snapshot.session.status);
      options.setStreamState({
        ...state,
        generating: active && !state.answerCompleted && !state.interruptedReason
      });
      options.updateSession(merged.snapshot.session);
      if (!active && !chainPending(merged.snapshot)) close();
      return true;
    } catch (error) {
      if (
        currentRefreshToken !== refreshToken ||
        sessionID !== options.getSelectedDiagnosisId()
      )
        return false;
      options.onError(error, '诊断状态刷新失败');
      const status = Number((error as { status?: number })?.status);
      if ([401, 403, 404].includes(status)) {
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
      options.setSnapshot(
        prependDiagnosisHistory(current, older, options.getHiddenMessageIds())
      );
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

  function updateDiagnosisQueuedMessage(
    sessionID: string,
    messageID: string,
    content: string
  ) {
    return (
      options.api.updateDiagnosisQueuedMessage?.(
        sessionID,
        messageID,
        content
      ) ?? Promise.reject(new Error('queued message editing is unavailable'))
    );
  }

  function deleteDiagnosisQueuedMessage(sessionID: string, messageID: string) {
    return (
      options.api.deleteDiagnosisQueuedMessage?.(sessionID, messageID) ??
      Promise.reject(new Error('queued message deletion is unavailable'))
    );
  }

  function guideDiagnosisQueuedMessage(sessionID: string, messageID: string) {
    return (
      options.api.guideDiagnosisQueuedMessage?.(sessionID, messageID) ??
      Promise.reject(new Error('queued message guidance is unavailable'))
    );
  }

  function addDiagnosisTarget(sessionID: string, resourceID: string) {
    return options.api.addDiagnosisTarget(sessionID, resourceID);
  }

  function removeDiagnosisTarget(sessionID: string, resourceID: string) {
    return (
      options.api.removeDiagnosisTarget?.(sessionID, resourceID) ??
      Promise.resolve()
    );
  }

  function replaceDiagnosisTargets(sessionID: string, resourceIDs: string[]) {
    return options.api.replaceDiagnosisTargets(sessionID, resourceIDs);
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
    close,
    deleteDiagnosis,
    deleteDiagnosisSessions,
    loadSessions,
    loadOlder,
    loadSnapshot,
    open,
    followQuestion,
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
