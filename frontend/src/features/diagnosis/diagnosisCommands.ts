import { diagnosisActivity } from './diagnosisSession';
import type {
  DiagnosisMessage,
  DiagnosisSession,
  DiagnosisSnapshot,
  DiagnosisAttachment
} from '../../lib/api';

type DiagnosisSessionActions = {
  replaceDiagnosisTargets: (
    sessionID: string,
    resourceIDs: string[],
    applicationIDs: string[]
  ) => Promise<unknown>;
  askDiagnosis: (
    sessionID: string,
    body: {
      content: string;
      guide?: boolean;
      replace_message_id?: string;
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
  updateDiagnosisQueuedMessage: (
    sessionID: string,
    messageID: string,
    content: string,
    guide: boolean
  ) => Promise<DiagnosisMessage>;
  deleteDiagnosisQueuedMessage: (
    sessionID: string,
    messageID: string
  ) => Promise<void>;
  guideDiagnosisQueuedMessage: (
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
  editingMessageID: string;
  editDraft: string;
  queuedEditMessageID?: string;
};

export type DiagnosisCommandOptions = {
  session: DiagnosisSessionActions;
  getState: () => DiagnosisCommandState;
  updateState: (patch: Partial<DiagnosisCommandState>) => void;
  runAction: (operation: () => Promise<void>) => Promise<boolean | void>;
  openDiagnosis: (sessionID: string) => Promise<unknown>;
  refreshDiagnosis: (sessionID?: string) => Promise<void>;
  scrollToQuestion: (messageID?: string, content?: string) => Promise<void>;
  confirm: (message: string) => boolean;
  prompt: (message: string, initialValue: string) => string | null;
  onError: (message: string) => void;
  resetStreamState: () => void;
  validateModel: () => string;
  focusModel: () => void;
};

export function createDiagnosisCommands(options: DiagnosisCommandOptions) {
  type Selection = Pick<DiagnosisCommandState, 'applicationIDs' | 'targetIDs'>;
  const pending = new Map<
    string,
    { saved: Selection; done: Promise<boolean> }
  >();

  function ensureModelAvailable() {
    const message = options.validateModel();
    if (!message) return true;
    options.onError(message);
    options.focusModel();
    return false;
  }

  async function selectionReady(sessionID: string) {
    while (pending.has(sessionID)) {
      const ok = await pending.get(sessionID)!.done;
      if (!ok && !pending.has(sessionID)) return false;
    }
    return options.getState().selectedSessionID === sessionID;
  }

  async function startDiagnosis(question: string) {
    const state = options.getState();
    if (!state.scopeID) {
      options.onError('请先选择一个可用级别。');
      return;
    }
    const content = question.trim();
    if (!content) return;
    return options.runAction(async () => {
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
    const { active, paused } = diagnosisActivity(state.snapshot);
    const activeExecution =
      paused || active || (!state.snapshot && state.generating);
    return options.runAction(async () => {
      const ask = () =>
        options.session.askDiagnosis(state.selectedSessionID, {
          content,
          guide: forceGuide,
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
          generating: !paused || guide || !created.guidance_for,
          snapshot: {
            ...snapshot,
            [field]: [...(snapshot[field] ?? []), created]
          }
        });
      }
      if (created.guidance_for && !guide) {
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
    if (!ensureModelAvailable()) return;
    const state = options.getState();
    const content =
      composerText.trim() ||
      (state.links.length || state.attachments.length
        ? '请分析提供的附件和链接。'
        : '');
    if (!content) return;
    if (
      state.selectedSessionID &&
      !(await selectionReady(state.selectedSessionID))
    )
      return;
    let succeeded: boolean | void;
    if (!state.selectedSessionID) {
      succeeded = await startDiagnosis(content);
    } else if (state.queuedEditMessageID) {
      const messageID = state.queuedEditMessageID;
      succeeded = await options.runAction(async () => {
        await options.session.updateDiagnosisQueuedMessage(
          state.selectedSessionID,
          messageID,
          content,
          forceGuide
        );
        if (forceGuide) {
          await options.session.followQuestion(
            state.selectedSessionID,
            messageID
          );
        } else {
          await options.refreshDiagnosis(state.selectedSessionID);
        }
      });
    } else {
      succeeded = await sendDiagnosisFollowup(content, forceGuide);
    }
    if (succeeded === false) return;
    if (state.queuedEditMessageID)
      options.updateState({ queuedEditMessageID: '' });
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
      await options.session.deleteDiagnosisQueuedMessage(
        state.selectedSessionID,
        messageID
      );
      await options.refreshDiagnosis(state.selectedSessionID);
    });
  }

  async function guideQueuedMessage(messageID: string) {
    const state = options.getState();
    if (
      !state.selectedSessionID ||
      !(await selectionReady(state.selectedSessionID))
    )
      return;
    if (!ensureModelAvailable()) return;
    await options.runAction(async () => {
      await options.session.guideDiagnosisQueuedMessage(
        state.selectedSessionID,
        messageID
      );
      await options.session.followQuestion(state.selectedSessionID, messageID);
    });
  }

  function toggleDiagnosisContext(resourceID: string) {
    const { targetIDs } = options.getState();
    return replaceDiagnosisTargets(
      targetIDs.includes(resourceID)
        ? targetIDs.filter((id) => id !== resourceID)
        : [...targetIDs, resourceID]
    );
  }

  async function replaceDiagnosisTargets(
    resourceIDs: string[],
    applications?: string[]
  ) {
    const state = options.getState();
    const selection = {
      targetIDs: [...new Set(resourceIDs)],
      applicationIDs: applications ?? state.applicationIDs
    };
    if (
      selection.targetIDs.length > 20 ||
      selection.applicationIDs.length > 20
    ) {
      options.onError('一次诊断最多选择 20 个应用和 20 个资源。');
      return;
    }
    options.updateState(selection);
    const id = state.selectedSessionID;
    if (!id) return;
    const queue = pending.get(id) ?? {
      saved: {
        applicationIDs: state.applicationIDs,
        targetIDs: state.targetIDs
      },
      done: Promise.resolve(true)
    };
    const done = queue.done.then(async () => {
      try {
        await options.session.replaceDiagnosisTargets(
          id,
          selection.targetIDs,
          selection.applicationIDs
        );
        queue.saved = selection;
        return true;
      } catch (error) {
        if (
          queue.done === done &&
          options.getState().selectedSessionID === id
        ) {
          options.updateState(queue.saved);
          options.onError(
            error instanceof Error ? error.message : '诊断上下文保存失败'
          );
        }
        return false;
      } finally {
        if (queue.done === done) pending.delete(id);
      }
    });
    queue.done = done;
    pending.set(id, queue);
    if (
      (await done) &&
      queue.done === done &&
      options.getState().selectedSessionID === id
    )
      await options.refreshDiagnosis(id);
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
      applicationIDs: [],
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
    if (!ensureModelAvailable()) return;
    if (!(await selectionReady(state.selectedSessionID))) return;
    const originalID = state.editingMessageID;
    if (!diagnosisActivity(state.snapshot).canEdit || state.submissionPending) {
      options.onError('请在当前回答和队列完成后编辑历史问题。');
      return;
    }
    if (
      !options.confirm(
        '将从这条问题重新回答，后续对话将从当前会话移除。继续吗？'
      )
    )
      return;
    await options.runAction(async () => {
      const { result: created, stopRequested } = await options.session.submit(
        () =>
          options.session.askDiagnosis(state.selectedSessionID, {
            content,
            replace_message_id: originalID
          })
      );
      const current = options.getState();
      if (
        current.selectedSessionID !== state.selectedSessionID ||
        !current.snapshot
      )
        return;
      await options.openDiagnosis(state.selectedSessionID);
      options.updateState({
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
    startDiagnosis,
    setCollaboration,
    submitDiagnosisMessage,
    toggleDiagnosisContext,
    replaceDiagnosisTargets
  };
}
