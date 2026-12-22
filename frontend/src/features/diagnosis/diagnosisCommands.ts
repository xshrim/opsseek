import type {
  DiagnosisMessage,
  DiagnosisSession,
  DiagnosisSnapshot,
  DiagnosisAttachment
} from '../../lib/api';

type DiagnosisSessionActions = {
  addDiagnosisTarget: (
    sessionID: string,
    resourceID: string
  ) => Promise<unknown>;
  removeDiagnosisTarget: (
    sessionID: string,
    resourceID: string
  ) => Promise<void>;
  replaceDiagnosisTargets: (
    sessionID: string,
    resourceIDs: string[]
  ) => Promise<unknown>;
  askDiagnosis: (
    sessionID: string,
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
  deleteDiagnosis: (sessionID: string) => Promise<void>;
  deleteDiagnosisSessions: (sessionIDs: string[]) => Promise<unknown>;
  submit: <T>(
    operation: () => Promise<T>
  ) => Promise<{ result: T; stopRequested: boolean }>;
  startDiagnosis: (body: {
    scope_id: string;
    application_id?: string;
    application_ids?: string[];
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
    sessionID: string,
    collaboration: number
  ) => Promise<DiagnosisSession>;
  refresh: (sessionID?: string) => Promise<void>;
  open: (sessionID: string) => void;
  followQuestion: (sessionID: string, questionID: string) => Promise<void>;
  close: () => void;
  stop: () => Promise<void>;
};

export type DiagnosisCommandState = {
  scopeID: string;
  applicationID: string;
  applicationIDs: string[];
  sessions: DiagnosisSession[];
  selectedSessionID: string;
  snapshot: DiagnosisSnapshot | null;
  composerText: string;
  skillID: string;
  expertID: string;
  expertGroupID: string;
  links: string[];
  attachments: DiagnosisAttachment[];
  targetIDs: string[];
  providerID: string;
  modelName: string;
  collaboration: number;
  collaborationExplicit: boolean;
  generating: boolean;
  stopRequested: boolean;
  submissionPending: boolean;
  interruptedReason: string;
  hiddenMessageIDs: string[];
  editingMessageID: string;
  editDraft: string;
  queuedEditMessageID?: string;
};

export type DiagnosisCommandOptions = {
  session: DiagnosisSessionActions;
  getState: () => DiagnosisCommandState;
  updateState: (patch: Partial<DiagnosisCommandState>) => void;
  runAction: (operation: () => Promise<void>) => Promise<void>;
  openDiagnosis: (sessionID: string) => Promise<unknown>;
  refreshDiagnosis: (sessionID?: string) => Promise<void>;
  scrollToQuestion: (messageID?: string, content?: string) => Promise<void>;
  confirm: (message: string) => boolean;
  prompt: (message: string, initialValue: string) => string | null;
  onError: (message: string) => void;
  resetStreamState: () => void;
};

export function diagnosisMessageIDsReplacedByEdit(
  messages: DiagnosisMessage[],
  originalID: string
) {
  const index = messages.findIndex((message) => message.id === originalID);
  if (index < 0) return [];
  const ids = [originalID];
  for (const message of messages.slice(index + 1)) {
    if (message.role === 'user') break;
    if (message.role === 'assistant') ids.push(message.id);
  }
  return ids;
}

export function createDiagnosisCommands(options: DiagnosisCommandOptions) {
  let targetReplaceQueue: Promise<void> = Promise.resolve();
  let latestTargetReplace = 0;

  async function updateQueuedMessage(
    sessionID: string,
    messageID: string,
    content: string
  ) {
    if (!options.session.updateDiagnosisQueuedMessage)
      throw new Error('queued message editing is unavailable');
    return options.session.updateDiagnosisQueuedMessage(
      sessionID,
      messageID,
      content
    );
  }

  async function guideQueuedMessageRequest(
    sessionID: string,
    messageID: string
  ) {
    if (!options.session.guideDiagnosisQueuedMessage)
      throw new Error('queued message guidance is unavailable');
    return options.session.guideDiagnosisQueuedMessage(sessionID, messageID);
  }

  async function deleteQueuedMessageRequest(
    sessionID: string,
    messageID: string
  ) {
    if (!options.session.deleteDiagnosisQueuedMessage)
      throw new Error('queued message deletion is unavailable');
    return options.session.deleteDiagnosisQueuedMessage(sessionID, messageID);
  }

  async function startDiagnosis(question: string) {
    const state = options.getState();
    if (!state.scopeID) {
      options.onError('请先选择一个可用级别。');
      return;
    }
    const content = question.trim();
    if (!content) return;
    await options.runAction(async () => {
      const { result: session, stopRequested } = await options.session.submit(
        () =>
          options.session.startDiagnosis({
            scope_id: state.scopeID,
            application_id: state.applicationID || undefined,
            application_ids: state.applicationIDs,
            question: content,
            target_resource_ids: state.targetIDs,
            provider_id: state.providerID || undefined,
            model_name: state.modelName || undefined,
            skill_id: state.skillID || undefined,
            expert_id: state.expertID || undefined,
            expert_group_id: state.expertGroupID || undefined,
            links: state.links,
            attachments: state.attachments,
            collaboration: state.collaborationExplicit
              ? state.collaboration
              : undefined
          })
      );
      options.updateState({
        sessions: [session, ...options.getState().sessions],
        targetIDs: [],
        interruptedReason: ''
      });
      await options.openDiagnosis(session.id);
      await options.scrollToQuestion('', content);
      if (stopRequested) {
        options.updateState({ stopRequested: false });
        await options.session.stop();
      }
    });
  }

  async function setCollaboration(value: number) {
    const state = options.getState();
    if (!Number.isInteger(value) || value < 1 || value > 5) return;
    if (!state.selectedSessionID) {
      options.updateState({
        collaboration: value,
        collaborationExplicit: true
      });
      return;
    }
    try {
      const session = await options.session.setDiagnosisCollaboration(
        state.selectedSessionID,
        value
      );
      options.updateState({
        collaboration: session.collaboration,
        collaborationExplicit: true,
        sessions: state.sessions.map((item) =>
          item.id === session.id ? session : item
        ),
        snapshot:
          state.snapshot?.session.id === session.id
            ? { ...state.snapshot, session }
            : state.snapshot
      });
    } catch (error) {
      options.onError(
        error instanceof Error ? error.message : '协同度保存失败'
      );
    }
  }

  async function sendDiagnosisFollowup(question: string, forceGuide = false) {
    const state = options.getState();
    const content = question.trim();
    if (!state.selectedSessionID || !content) return;
    const activeExecution =
      state.generating ||
      Boolean(state.snapshot?.runs.some((run) => run.status === 'running'));
    await options.runAction(async () => {
      const ask = () =>
        options.session.askDiagnosis(state.selectedSessionID, {
          content,
          skill_id: state.skillID || undefined,
          expert_id: state.expertID || undefined,
          expert_group_id: state.expertGroupID || undefined,
          links: state.links,
          attachments: state.attachments
        });
      let created: DiagnosisMessage;
      let stopRequested = false;
      if (activeExecution) {
        created = await ask();
      } else {
        const submitted = await options.session.submit(ask);
        created = submitted.result;
        stopRequested = submitted.stopRequested;
      }
      const current = options.getState();
      if (current.selectedSessionID !== state.selectedSessionID) return;
      const guide = forceGuide && Boolean(created.guidance_for);
      const snapshot = current.snapshot;
      if (
        snapshot &&
        !snapshot.runs.some((run) => run.question_message_id === created.id)
      ) {
        const field =
          created.guidance_for && !guide ? 'queued_messages' : 'messages';
        options.updateState({
          interruptedReason: '',
          generating: true,
          snapshot: {
            ...snapshot,
            [field]: [...(snapshot[field] ?? []), created]
          }
        });
      }
      if (guide) {
        await guideQueuedMessageRequest(state.selectedSessionID, created.id);
      }
      if (activeExecution && !guide) {
        await options.session.refresh(state.selectedSessionID);
      } else {
        await options.session.followQuestion(
          state.selectedSessionID,
          created.id
        );
      }
      if (options.getState().selectedSessionID !== state.selectedSessionID)
        return;
      if (!created.guidance_for || guide)
        await options.scrollToQuestion(created.id, content);
      if (
        stopRequested &&
        options.getState().selectedSessionID === state.selectedSessionID
      ) {
        options.updateState({ stopRequested: false });
        await options.session.stop();
      }
    });
  }

  async function submitDiagnosisMessage(
    composerText: string,
    setComposerText: (value: string) => void,
    forceGuide = false
  ) {
    const state = options.getState();
    const content =
      composerText.trim() ||
      (state.links.length || state.attachments.length
        ? '请分析提供的附件和链接。'
        : '');
    if (!content) return;
    if (!state.selectedSessionID) {
      await startDiagnosis(content);
    } else if (state.queuedEditMessageID) {
      const messageID = state.queuedEditMessageID;
      await options.runAction(async () => {
        await updateQueuedMessage(state.selectedSessionID, messageID, content);
        if (forceGuide) {
          await guideQueuedMessageRequest(state.selectedSessionID, messageID);
          await options.session.followQuestion(
            state.selectedSessionID,
            messageID
          );
        } else {
          await options.refreshDiagnosis(state.selectedSessionID);
        }
      });
      options.updateState({ queuedEditMessageID: '' });
    } else {
      await sendDiagnosisFollowup(content, forceGuide);
    }
    setComposerText('');
    options.updateState({
      skillID: '',
      expertID: '',
      expertGroupID: '',
      links: [],
      attachments: []
    });
  }

  function beginQueuedMessageEdit(message: DiagnosisMessage) {
    options.updateState({
      queuedEditMessageID: message.id,
      composerText: message.content
    });
  }

  async function deleteQueuedMessage(messageID: string) {
    const state = options.getState();
    if (!state.selectedSessionID) return;
    await options.runAction(async () => {
      await deleteQueuedMessageRequest(state.selectedSessionID, messageID);
      await options.refreshDiagnosis(state.selectedSessionID);
    });
  }

  async function guideQueuedMessage(messageID: string) {
    const state = options.getState();
    if (!state.selectedSessionID) return;
    await options.runAction(async () => {
      await guideQueuedMessageRequest(state.selectedSessionID, messageID);
      await options.session.followQuestion(state.selectedSessionID, messageID);
    });
  }

  function toggleDiagnosisContext(resourceID: string) {
    const state = options.getState();
    if (state.targetIDs.includes(resourceID)) {
      options.updateState({
        targetIDs: state.targetIDs.filter((id) => id !== resourceID)
      });
      if (state.selectedSessionID) {
        void options.runAction(async () => {
          await options.session.removeDiagnosisTarget(
            state.selectedSessionID,
            resourceID
          );
          await options.refreshDiagnosis();
        });
      }
      return;
    }
    if (state.targetIDs.length >= 20) {
      options.onError('一次诊断最多加载 20 个上下文资源。');
      return;
    }
    options.updateState({ targetIDs: [...state.targetIDs, resourceID] });
    if (state.selectedSessionID) {
      void options.runAction(async () => {
        await options.session.addDiagnosisTarget(
          state.selectedSessionID,
          resourceID
        );
        await options.refreshDiagnosis();
      });
    }
  }

  async function replaceDiagnosisTargets(resourceIDs: string[]) {
    const state = options.getState();
    const nextIDs = [
      ...new Set(resourceIDs.map((id) => id.trim()).filter(Boolean))
    ];
    if (nextIDs.length > 20) {
      options.onError('一次诊断最多加载 20 个上下文资源。');
      return;
    }
    // Update the local selection before queueing the request. This keeps a
    // second group click based on the user's latest choice instead of the
    // previous server snapshot.
    options.updateState({ targetIDs: nextIDs });
    if (!state.selectedSessionID) {
      return;
    }
    const sessionID = state.selectedSessionID;
    const requestID = ++latestTargetReplace;
    const operation = targetReplaceQueue
      .catch(() => {})
      .then(async () => {
        let committed = false;
        await options.runAction(async () => {
          await options.session.replaceDiagnosisTargets(sessionID, nextIDs);
          committed = true;
        });
        // Only the last queued request should refresh the page. Earlier
        // snapshots can otherwise briefly overwrite a newer optimistic choice.
        if (requestID !== latestTargetReplace) return;
        if (committed) options.updateState({ targetIDs: nextIDs });
        await options.refreshDiagnosis(sessionID);
      });
    targetReplaceQueue = operation.catch(() => {});
    await operation;
  }

  function newDiagnosisSession() {
    options.session.close();
    options.resetStreamState();
    options.updateState({
      selectedSessionID: '',
      snapshot: null,
      collaboration: 2,
      collaborationExplicit: false,
      composerText: '',
      skillID: '',
      expertID: '',
      expertGroupID: '',
      links: [],
      attachments: [],
      targetIDs: [],
      interruptedReason: '',
      generating: false,
      stopRequested: false,
      submissionPending: false,
      editingMessageID: '',
      editDraft: '',
      queuedEditMessageID: ''
    });
  }

  async function clearDiagnosisHistory() {
    const sessions = options.getState().sessions;
    await options.runAction(async () => {
      await options.session.deleteDiagnosisSessions(
        sessions.map((item) => item.id)
      );
      newDiagnosisSession();
      options.updateState({ sessions: [] });
    });
  }

  function renameDiagnosisSession(session: DiagnosisSession) {
    const title = options.prompt(
      '重命名诊断会话',
      session.title || '未命名诊断'
    );
    if (!title?.trim()) return;
    const nextTitle = title.trim();
    const state = options.getState();
    options.updateState({
      sessions: state.sessions.map((item) =>
        item.id === session.id ? { ...item, title: nextTitle } : item
      ),
      snapshot:
        state.snapshot?.session.id === session.id
          ? {
              ...state.snapshot,
              session: { ...state.snapshot.session, title: nextTitle }
            }
          : state.snapshot
    });
  }

  async function deleteDiagnosisSession(session: DiagnosisSession) {
    if (!options.confirm(`删除“${session.title || '未命名诊断'}”的列表记录？`))
      return;
    await options.runAction(async () => {
      await options.session.deleteDiagnosis(session.id);
      options.updateState({
        sessions: options
          .getState()
          .sessions.filter((item) => item.id !== session.id)
      });
      if (options.getState().selectedSessionID === session.id)
        newDiagnosisSession();
    });
  }

  function beginDiagnosisEdit(message: DiagnosisMessage) {
    options.updateState({
      editingMessageID: message.id,
      editDraft: message.content
    });
  }

  async function saveDiagnosisEdit() {
    const state = options.getState();
    const content = state.editDraft.trim();
    if (!content || !state.selectedSessionID || !state.snapshot) return;
    const originalID = state.editingMessageID;
    await options.runAction(async () => {
      const { result: created, stopRequested } = await options.session.submit(
        () => options.session.askDiagnosis(state.selectedSessionID, { content })
      );
      const current = options.getState();
      if (
        current.selectedSessionID !== state.selectedSessionID ||
        !current.snapshot
      )
        return;
      const replacedMessageIDs = diagnosisMessageIDsReplacedByEdit(
        current.snapshot.messages,
        originalID
      );
      const visibleMessages = current.snapshot.messages.filter(
        (message) => !replacedMessageIDs.includes(message.id)
      );
      options.updateState({
        hiddenMessageIDs: [
          ...new Set([...current.hiddenMessageIDs, ...replacedMessageIDs])
        ],
        snapshot: {
          ...current.snapshot,
          messages: [...visibleMessages, created]
        },
        editingMessageID: '',
        editDraft: '',
        interruptedReason: '',
        generating: true
      });
      await options.session.followQuestion(state.selectedSessionID, created.id);
      if (options.getState().selectedSessionID !== state.selectedSessionID)
        return;
      await options.scrollToQuestion(created.id, content);
      if (
        stopRequested &&
        options.getState().selectedSessionID === state.selectedSessionID
      ) {
        options.updateState({ stopRequested: false });
        await options.session.stop();
      }
    });
  }

  return {
    beginDiagnosisEdit,
    beginQueuedMessageEdit,
    clearDiagnosisHistory,
    deleteDiagnosisSession,
    deleteQueuedMessage,
    guideQueuedMessage,
    newDiagnosisSession,
    renameDiagnosisSession,
    saveDiagnosisEdit,
    sendDiagnosisFollowup,
    startDiagnosis,
    setCollaboration,
    submitDiagnosisMessage,
    toggleDiagnosisContext,
    replaceDiagnosisTargets
  };
}
