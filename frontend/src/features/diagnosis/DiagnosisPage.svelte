<script lang="ts">
  import { executionStatusColor } from '../../lib/executionStatus';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import { onDestroy, onMount, tick } from 'svelte';
  import {
    Bot,
    ChevronLeft,
    ChevronRight,
    Copy,
    FilePenLine,
    Link2,
    MessageSquarePlus,
    Paperclip,
    Pencil,
    Plus,
    Send,
    Share2,
    GitBranch,
    Network,
    Sparkles,
    Square,
    Stethoscope,
    Trash2,
    UserRound,
    UsersRound,
    Workflow,
    Wrench
  } from 'lucide-svelte';
  import type {
    ProviderAvailability,
    DiagnosisEvidence,
    DiagnosisMessage,
    DiagnosisSession,
    DiagnosisSnapshot,
    Application,
    Resource,
    DiagnosisCapabilityOption,
    DiagnosisAttachment,
    Project,
    Team
  } from '../../lib/api';
  import { api } from '../../lib/api';
  import { providerModelSelection } from '../../lib/workspace';
  import { renderDiagnosisMarkdown } from './diagnosisMarkdown';
  import { createDiagnosisSessionController } from './diagnosisSessionController';
  import {
    diagnosisInterruptionReason,
    isDiagnosisRunning,
    diagnosisActivity
  } from './diagnosisSession';
  import {
    createDiagnosisCommands,
    type DiagnosisCommandState
  } from './diagnosisCommands';
  import DiagnosisContextPanel from './DiagnosisContextPanel.svelte';
  import SearchInput from '../../components/SearchInput.svelte';
  import DiagnosisConversationMessages from './DiagnosisConversationMessages.svelte';
  import DiagnosisGuidanceQueue from './DiagnosisGuidanceQueue.svelte';
  import DiagnosisSessionHistory from './DiagnosisSessionHistory.svelte';
  import {
    diagnosisActionLabel,
    diagnosisApplicationRuntimeLabel,
    diagnosisCausalEvidenceIDs,
    diagnosisCausalNodes,
    diagnosisHasRunningActions,
    diagnosisStatusLabel
  } from './diagnosisUtils';
  import { diagnosisEvidenceTimeline } from './diagnosisTimelines';
  import {
    diagnosisEvidenceSourceTools as getDiagnosisEvidenceSourceTools,
    diagnosisEvidenceSummary as getDiagnosisEvidenceSummary,
    diagnosisCitationSources,
    diagnosisHasPersistedNewAnswer,
    diagnosisResourceName as getDiagnosisResourceName,
    activeDiagnosisCausalChain,
    decodeDiagnosisCode,
    diagnosisMessageClipboardText,
    diagnosisStreamingClipboardText,
    isLastDiagnosisUser as getIsLastDiagnosisUser,
    shouldShowEmptyDiagnosisAnswer
  } from './diagnosisPresentation';
  import {
    installDiagnosisDocumentListeners,
    startDiagnosisPanelResize,
    copyDiagnosisText
  } from './diagnosisInteraction';

  type LiveTimelineItem = {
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
    actions?: LiveTimelineItem[];
  };
  type DiagnosisLoadedContextItem = {
    id: string;
    name: string;
    kind: 'application' | 'resource';
    tooltip: string;
  };
  type Provider = ProviderAvailability;

  let diagnosisHistoryCollapsed = false;
  let diagnosisContextCollapsed = false;
  let diagnosisHistoryWidth = 232;
  let diagnosisContextWidth = 275;
  let diagnosisSessions: DiagnosisSession[] = [];
  let selectedDiagnosisId = '';
  let diagnosisSessionSearch = '';
  export let formatDate: (value: string) => string;
  export let scopeId = '';
  export let applicationId = '';
  export let runAction: (
    operation: () => Promise<void>
  ) => Promise<boolean | void>;
  export let describeError: (error: unknown, fallback: string) => string;
  export let onError: (message: string) => void;
  let diagnosisSnapshot: DiagnosisSnapshot | null = null;
  let diagnosisEvidenceLoading = false;
  export let scopeLabel = '当前级别';
  export let resources: Resource[] = [];
  export let contextResources: Resource[] = [];
  export let projectId = '';
  export let applicationProjects: Project[] = [];
  export let applicationTeams: Team[] = [];
  export let activeScopeType = '';
  export let platformScopeId = '';
  export let resourceInActiveWorkspace: (resource: Resource) => boolean;
  let diagnosisTargetIds: string[] = [];
  let diagnosisApplicationIds: string[] = [];
  let diagnosisApplications: Application[] = [];
  let diagnosisApplicationCandidates: Application[] = [];
  let diagnosisLoadedContextItems: DiagnosisLoadedContextItem[] = [];
  let diagnosisCollaboration = 2;
  let diagnosisCollaborationExplicit = false;
  let diagnosisGenerating = false;
  export let busy = false;
  let diagnosisMessageListElement: HTMLDivElement | null = null;
  let diagnosisAnswerCompleted = false;
  let diagnosisStreamingText = '';
  let diagnosisInterruptedReason = '';
  let diagnosisEditingMessageId = '';
  let diagnosisEditDraft = '';
  let draftRevision = 0;
  let diagnosisQueuedEditMessageId = '';
  let diagnosisProcessExpanded: Record<string, boolean> = {};
  let diagnosisActionExpanded: Record<string, boolean> = {};
  let diagnosisLiveProcessExpanded = false;
  let diagnosisStreamingStartedAt = 0;
  let diagnosisComposerText = '';
  let diagnosisComposerMenu: 'skill' | 'expert' | '' = '';
  let diagnosisComposerMenuSearch = '';
  let diagnosisComposerTokenStart = -1;
  let diagnosisComposerTextarea: HTMLTextAreaElement | null = null;
  let diagnosisComposerMenuElement: HTMLDivElement | null = null;
  let diagnosisComposerMenuAnchorElement: HTMLElement | null = null;
  let diagnosisComposerMenuPosition = '';
  let diagnosisCollaborationMenuOpen = false;
  let diagnosisCollaborationMenuPosition = '';
  let diagnosisCollaborationPicker: HTMLDivElement | null = null;
  let diagnosisComposerFileInput: HTMLInputElement | null = null;
  let diagnosisComposerSkillID = '';
  let diagnosisComposerExpertID = '';
  let diagnosisComposerExpertGroupID = '';
  let diagnosisComposerLinks: string[] = [];
  let diagnosisComposerAttachments: DiagnosisAttachment[] = [];
  let diagnosisAvailableProviders: Provider[] = [];
  let diagnosisModelsLoading = false;
  let selectedProviderId = '';
  let llmModelName = '';
  let selectedDiagnosisModel: Provider['models'][number] | undefined;
  let diagnosisModelPickerElement: HTMLDivElement | null = null;
  let diagnosisModelValidationMessage = '';
  let diagnosisModelValid = false;
  let diagnosisAvailableModelCount = 0;
  let diagnosisSessionModelUnavailable = false;
  export let onNotice: (message: string) => void;
  let skills: DiagnosisCapabilityOption[] = [];
  let experts: DiagnosisCapabilityOption[] = [];
  let expertGroups: DiagnosisCapabilityOption[] = [];
  export let currentUserId = '';
  export let canManageProvider = false;
  export let onOpenModels: () => void = () => {};

  const diagnosisCollaborationOptions = [
    { value: 1, label: '严格串行', icon: UserRound },
    { value: 2, label: '谨慎协同', icon: UsersRound },
    { value: 3, label: '适度协同', icon: GitBranch },
    { value: 4, label: '积极协同', icon: Network },
    { value: 5, label: '并行优先', icon: Workflow }
  ];

  $: selectedCollaboration =
    diagnosisCollaborationOptions.find(
      (option) => option.value === diagnosisCollaboration
    ) ?? diagnosisCollaborationOptions[1];

  $: modelPickerWidth = `${Math.min(
    480,
    Math.max(
      293,
      Math.ceil(
        Math.max(
          ...modelGroups.flatMap((group) => [
            group.label.length,
            ...group.options.map((option) => option.label.length)
          ]),
          0
        ) *
          8 +
          112
      ) *
        (4 / 3)
    )
  )}px`;

  function menuPositionAbove(rect: DOMRect, width = 280) {
    const left = Math.max(
      8,
      Math.min(rect.left, window.innerWidth - width - 8)
    );
    return `left:${left}px;bottom:${Math.max(8, window.innerHeight - rect.top + 6)}px`;
  }

  function positionComposerMenuAtCaret() {
    const textarea = diagnosisComposerTextarea;
    if (!textarea) return;
    const rect = textarea.getBoundingClientRect();
    const computed = getComputedStyle(textarea);
    const mirror = document.createElement('div');
    Object.assign(mirror.style, {
      position: 'fixed',
      left: `${rect.left}px`,
      top: `${rect.top}px`,
      visibility: 'hidden',
      width: `${textarea.clientWidth}px`,
      height: 'auto',
      boxSizing: computed.boxSizing,
      padding: computed.padding,
      border: computed.border,
      font: computed.font,
      letterSpacing: computed.letterSpacing,
      lineHeight: computed.lineHeight,
      textIndent: computed.textIndent,
      whiteSpace: 'pre-wrap',
      overflowWrap: 'break-word',
      wordBreak: computed.wordBreak,
      tabSize: computed.tabSize
    });
    const cursor = textarea.selectionStart;
    mirror.append(document.createTextNode(textarea.value.slice(0, cursor)));
    const marker = document.createElement('span');
    marker.textContent = '\u200b';
    mirror.append(marker);
    document.body.append(mirror);
    const caretRect = marker.getBoundingClientRect();
    const caretTop = caretRect.top - textarea.scrollTop;
    mirror.remove();
    diagnosisComposerMenuPosition = menuPositionAbove(
      new DOMRect(caretRect.left, caretTop, 0, caretRect.height)
    );
  }

  function toggleComposerMenu(kind: 'skill' | 'expert', event: MouseEvent) {
    diagnosisComposerMenu = diagnosisComposerMenu === kind ? '' : kind;
    diagnosisComposerMenuSearch = '';
    diagnosisComposerTokenStart =
      diagnosisComposerTextarea?.selectionStart ?? diagnosisComposerText.length;
    diagnosisComposerMenuAnchorElement = event.currentTarget as HTMLElement;
    if (diagnosisComposerMenu) {
      diagnosisComposerMenuPosition = menuPositionAbove(
        diagnosisComposerMenuAnchorElement.getBoundingClientRect()
      );
    }
  }

  let diagnosisContextTab: 'context' | 'evidence' = 'context';
  export let resourceIcon: (kind: string) => string;
  export let resourceSchemaName: (kind: string) => string;
  export let scopeName: (id: string) => string;
  export let scopeType: (id: string) => string;

  let diagnosisLoadedScopeId = '';
  let diagnosisLoadedProjectId = '';
  let diagnosisLoadToken = 0;
  let diagnosisSessionSelectionToken = 0;
  let diagnosisTargets: Resource[] = [];
  let diagnosisStopRequested = false;
  let diagnosisSubmissionPending = false;
  let diagnosisPendingParagraph = false;
  let followingDiagnosisSession = '';
  let diagnosisAutoScrollEnabled = true;
  let diagnosisScrollListenerElement: HTMLDivElement | null = null;
  let diagnosisScrollListenerCleanup: (() => void) | null = null;
  let diagnosisProgrammaticScrollUntil = 0;
  let diagnosisQuestionAnchorPending = false;
  let diagnosisQuestionAnchorActive = false;

  function resetDiagnosisStreamState() {
    diagnosisAnswerCompleted = false;
    diagnosisLiveProcessExpanded = false;
    diagnosisStreamingText = '';
    diagnosisPendingParagraph = false;
    diagnosisStreamingStartedAt = 0;
    diagnosisQuestionAnchorActive = false;
    diagnosisAutoScrollEnabled = true;
  }

  const diagnosisSessionController = createDiagnosisSessionController({
    api,
    getSelectedDiagnosisId: () => selectedDiagnosisId,
    getSnapshot: () => diagnosisSnapshot,
    setSnapshot: (snapshot) => (diagnosisSnapshot = snapshot),
    resetStreamState: resetDiagnosisStreamState,
    setSubmissionPending: (pending) => (diagnosisSubmissionPending = pending),
    getStreamState: () => ({
      text: diagnosisStreamingText,
      pendingParagraph: diagnosisPendingParagraph,
      startedAt: diagnosisStreamingStartedAt,
      generating: diagnosisGenerating,
      answerCompleted: diagnosisAnswerCompleted,
      liveProcessExpanded: diagnosisLiveProcessExpanded,
      interruptedReason: diagnosisInterruptedReason
    }),
    setStreamState: (state) => {
      diagnosisStreamingText = state.text;
      diagnosisPendingParagraph = state.pendingParagraph;
      diagnosisStreamingStartedAt = state.startedAt;
      diagnosisGenerating = state.generating;
      diagnosisAnswerCompleted = state.answerCompleted;
      diagnosisLiveProcessExpanded = state.liveProcessExpanded;
      diagnosisInterruptedReason = state.interruptedReason;
    },
    updateSession: (session) => {
      diagnosisSessions = diagnosisSessions.map((item) =>
        item.id === session.id ? session : item
      );
    },
    onError: (error, fallback) => onError(describeError(error, fallback)),
    isSubmissionPending: () => diagnosisSubmissionPending,
    getStopRequested: () => diagnosisStopRequested,
    setStopRequested: (requested) => (diagnosisStopRequested = requested)
  });

  function getDiagnosisCommandState(): DiagnosisCommandState {
    return {
      scopeID: scopeId,
      selectionToken: diagnosisSessionSelectionToken,
      draftRevision,
      applicationID: applicationId,
      applicationIDs: diagnosisApplicationIds,
      sessions: diagnosisSessions,
      selectedSessionID: selectedDiagnosisId,
      snapshot: diagnosisSnapshot,
      composerText: diagnosisComposerText,
      skillID: diagnosisComposerSkillID,
      expertID: diagnosisComposerExpertID,
      expertGroupID: diagnosisComposerExpertGroupID,
      links: diagnosisComposerLinks,
      attachments: diagnosisComposerAttachments,
      targetIDs: diagnosisTargetIds,
      providerID: selectedProviderId,
      modelName: llmModelName,
      collaboration: diagnosisCollaboration,
      collaborationExplicit: diagnosisCollaborationExplicit,
      generating: diagnosisGenerating,
      stopRequested: diagnosisStopRequested,
      submissionPending: diagnosisSubmissionPending,
      interruptedReason: diagnosisInterruptedReason,
      editingMessageID: diagnosisEditingMessageId,
      editDraft: diagnosisEditDraft,
      queuedEditMessageID: diagnosisQueuedEditMessageId
    };
  }

  function updateDiagnosisCommandState(patch: Partial<DiagnosisCommandState>) {
    if (patch.sessions !== undefined) diagnosisSessions = patch.sessions;
    if (patch.selectedSessionID !== undefined)
      selectedDiagnosisId = patch.selectedSessionID;
    if ('snapshot' in patch) diagnosisSnapshot = patch.snapshot ?? null;
    if (patch.composerText !== undefined)
      diagnosisComposerText = patch.composerText;
    if (patch.skillID !== undefined) diagnosisComposerSkillID = patch.skillID;
    if (patch.expertID !== undefined)
      diagnosisComposerExpertID = patch.expertID;
    if (patch.expertGroupID !== undefined)
      diagnosisComposerExpertGroupID = patch.expertGroupID;
    if (patch.links !== undefined) diagnosisComposerLinks = patch.links;
    if (patch.attachments !== undefined)
      diagnosisComposerAttachments = patch.attachments;
    if (patch.applicationIDs !== undefined) {
      diagnosisApplicationIds = patch.applicationIDs;
      applicationId = patch.applicationIDs[0] ?? '';
    }
    if (patch.targetIDs !== undefined) diagnosisTargetIds = patch.targetIDs;
    if (patch.providerID !== undefined) selectedProviderId = patch.providerID;
    if (patch.modelName !== undefined) llmModelName = patch.modelName;
    if (patch.collaboration !== undefined)
      diagnosisCollaboration = patch.collaboration;
    if (patch.collaborationExplicit !== undefined)
      diagnosisCollaborationExplicit = patch.collaborationExplicit;
    if (patch.generating !== undefined) diagnosisGenerating = patch.generating;
    if (patch.stopRequested !== undefined)
      diagnosisStopRequested = patch.stopRequested;
    if (patch.submissionPending !== undefined)
      diagnosisSubmissionPending = patch.submissionPending;
    if (patch.interruptedReason !== undefined)
      diagnosisInterruptedReason = patch.interruptedReason;
    if (patch.editingMessageID !== undefined)
      diagnosisEditingMessageId = patch.editingMessageID;
    if (patch.editDraft !== undefined) diagnosisEditDraft = patch.editDraft;
    if (patch.queuedEditMessageID !== undefined)
      diagnosisQueuedEditMessageId = patch.queuedEditMessageID;
  }

  const diagnosisCommands = createDiagnosisCommands({
    session: diagnosisSessionController,
    getState: getDiagnosisCommandState,
    updateState: updateDiagnosisCommandState,
    runAction,
    openDiagnosis,
    refreshDiagnosis,
    scrollToQuestion: scrollDiagnosisQuestionIntoView,
    resetStreamState: resetDiagnosisStreamState,
    confirm: (message) => window.confirm(message),
    prompt: (message, initialValue) => window.prompt(message, initialValue),
    onError,
    validateModel: () => diagnosisModelValidationMessage,
    focusModel: focusDiagnosisModelPicker
  });

  async function loadDiagnosis(
    token = diagnosisLoadToken,
    selectionToken = diagnosisSessionSelectionToken
  ) {
    const targetScopeId = scopeId;
    if (!targetScopeId) return;
    skills = [];
    experts = [];
    expertGroups = [];
    void api
      .diagnosisOptions(targetScopeId)
      .then((items) => {
        if (token !== diagnosisLoadToken || targetScopeId !== scopeId) return;
        skills = items.skills ?? [];
        experts = items.experts ?? [];
        expertGroups = items.expert_groups ?? [];
      })
      .catch((error) => {
        if (token === diagnosisLoadToken && targetScopeId === scopeId)
          onError(describeError(error, '诊断技能和专家加载失败'));
      });
    diagnosisModelsLoading = true;
    try {
      const applications = await api.diagnosisApplications(targetScopeId);
      if (token !== diagnosisLoadToken || targetScopeId !== scopeId) return;
      diagnosisApplicationCandidates = applications.filter(
        (item) => item.status !== 'disabled'
      );
      if (
        applicationId &&
        !diagnosisApplicationCandidates.some(
          (item) => item.id === applicationId
        )
      )
        applicationId = '';
    } catch (error) {
      if (token !== diagnosisLoadToken || targetScopeId !== scopeId) return;
      diagnosisApplicationCandidates = [];
      onError(describeError(error, '可用应用加载失败'));
    }
    try {
      const providers = await api.availableProviders(
        targetScopeId,
        'diagnosis'
      );
      if (token !== diagnosisLoadToken || targetScopeId !== scopeId) return;
      diagnosisAvailableProviders = providers;
      const selectedProvider = diagnosisAvailableProviders.find(
        (item) => item.provider_id === selectedProviderId
      );
      const selectedModel = selectedProvider?.models.find(
        (item) => String(item.name ?? '') === String(llmModelName ?? '')
      );
      const firstModelProvider = diagnosisAvailableProviders.find(
        (item) => item.models.length > 0
      );
      if (!firstModelProvider) {
        selectedProviderId = '';
        llmModelName = '';
      } else if (!selectedModel) {
        selectedProviderId = firstModelProvider.provider_id;
        llmModelName = String(firstModelProvider.models[0].name ?? '');
      }
    } catch (error) {
      if (token !== diagnosisLoadToken || targetScopeId !== scopeId) return;
      diagnosisAvailableProviders = [];
      onError(describeError(error, '可用渠道加载失败'));
    } finally {
      if (token === diagnosisLoadToken && targetScopeId === scopeId)
        diagnosisModelsLoading = false;
    }
    await loadDiagnosisSessions(targetScopeId, token, selectionToken);
  }

  async function loadDiagnosisSessions(
    targetScopeId = scopeId,
    token = diagnosisLoadToken,
    selectionToken = diagnosisSessionSelectionToken
  ) {
    if (!targetScopeId) return;
    try {
      const sessions =
        await diagnosisSessionController.loadSessions(targetScopeId);
      if (token !== diagnosisLoadToken || targetScopeId !== scopeId) return;
      diagnosisSessions = sessions;
      if (
        !selectedDiagnosisId &&
        selectionToken === diagnosisSessionSelectionToken &&
        diagnosisSessions[0]
      )
        await openDiagnosis(diagnosisSessions[0].id);
    } catch (error) {
      if (token !== diagnosisLoadToken || targetScopeId !== scopeId) return;
      onError(describeError(error, '诊断会话历史加载失败'));
    }
  }

  let forking = false;
  async function forkAnswer(answerID: string) {
    const source = selectedDiagnosisId;
    if (forking || !source || diagnosisSnapshot?.session.id !== source) return;
    const token = diagnosisLoadToken;
    const selection = diagnosisSessionSelectionToken;
    forking = true;
    try {
      const branch = await api.forkDiagnosis(source, answerID);
      if (token !== diagnosisLoadToken) return;
      diagnosisSessions = [
        branch,
        ...diagnosisSessions.filter((item) => item.id !== branch.id)
      ];
      onNotice('已创建分叉会话。');
      if (
        selection !== diagnosisSessionSelectionToken ||
        selectedDiagnosisId !== source
      )
        return;
      diagnosisQueuedEditMessageId = '';
      await openDiagnosis(branch.id);
    } catch (error) {
      if (token === diagnosisLoadToken)
        onError(describeError(error, '分叉失败，请刷新会话后重试。'));
    } finally {
      forking = false;
    }
  }

  async function openDiagnosis(id: string) {
    diagnosisSessionSelectionToken++;
    diagnosisSessionController.close();
    diagnosisGenerating = false;
    if (selectedDiagnosisId !== id) {
      diagnosisSnapshot = null;
      diagnosisQueuedEditMessageId = '';
      diagnosisSubmissionPending = false;
      diagnosisStopRequested = false;
    }
    selectedDiagnosisId = id;
    diagnosisEditingMessageId = '';
    diagnosisEditDraft = '';
    diagnosisInterruptedReason = '';
    resetDiagnosisStreamState();
    try {
      const snapshot = await diagnosisSessionController.loadSnapshot(id);
      if (!snapshot || selectedDiagnosisId !== id) return;
      diagnosisSnapshot = snapshot;
      diagnosisCollaboration = diagnosisSnapshot.session.collaboration || 2;
      diagnosisCollaborationExplicit = false;
      diagnosisTargetIds = diagnosisSnapshot.targets.map(
        (target) => target.resource_id
      );
      diagnosisApplicationIds = diagnosisSnapshot.session.application_ids ?? [];
      if (diagnosisSnapshot.session.provider_id)
        selectedProviderId = diagnosisSnapshot.session.provider_id;
      if (diagnosisSnapshot.session.model_name)
        llmModelName = diagnosisSnapshot.session.model_name;
      applicationId = diagnosisApplicationIds[0] ?? '';
      diagnosisGenerating = isDiagnosisRunning(
        diagnosisSnapshot.session.status
      );
      diagnosisSessionController.resume(diagnosisSnapshot);
    } catch (error) {
      if (selectedDiagnosisId === id)
        onError(describeError(error, '诊断详情加载失败'));
    }
  }

  async function refreshDiagnosis(id = selectedDiagnosisId) {
    await diagnosisSessionController.refresh(id);
  }

  async function loadMoreDiagnosisEvidence() {
    const snapshot = diagnosisSnapshot;
    const cursor = snapshot?.evidence_next;
    if (!snapshot || !cursor || diagnosisEvidenceLoading) return;
    const sessionID = snapshot.session.id;
    const selection = diagnosisSessionSelectionToken;
    diagnosisEvidenceLoading = true;
    try {
      const page = await api.diagnosisEvidenceHistory(sessionID, cursor);
      if (
        selectedDiagnosisId !== sessionID ||
        diagnosisSnapshot?.session.id !== sessionID ||
        selection !== diagnosisSessionSelectionToken ||
        diagnosisSnapshot.evidence_next !== cursor ||
        diagnosisSnapshot.history_revision !== snapshot.history_revision ||
        snapshot.runs.some((run) =>
          diagnosisSnapshot?.runs.some(
            (current) =>
              current.id === run.id && current.attempt !== run.attempt
          )
        )
      )
        return;
      const existing = new Set(
        diagnosisSnapshot.evidence.map((item) => item.id)
      );
      diagnosisSnapshot = {
        ...diagnosisSnapshot,
        evidence: [
          ...diagnosisSnapshot.evidence,
          ...page.items.filter((item) => !existing.has(item.id))
        ],
        evidence_next: page.next ?? undefined
      };
    } catch (error) {
      if (selectedDiagnosisId === sessionID)
        onError(describeError(error, '诊断证据加载失败'));
    } finally {
      diagnosisEvidenceLoading = false;
    }
  }

  async function submitDiagnosisMessage(forceGuide = false) {
    if (modelSaving) {
      onError('正在保存模型，请稍后发送。');
      return;
    }
    diagnosisAutoScrollEnabled = true;
    diagnosisQuestionAnchorPending = true;
    try {
      await diagnosisCommands.submitDiagnosisMessage(
        diagnosisComposerText,
        (value) => (diagnosisComposerText = value),
        forceGuide
      );
    } finally {
      diagnosisQuestionAnchorPending = false;
    }
  }

  function updateDiagnosisComposer(
    value: string,
    element: HTMLTextAreaElement
  ) {
    draftRevision++;
    if (
      diagnosisComposerSkillID &&
      value.indexOf('/' + diagnosisComposerSkillID + '(') < 0 &&
      diagnosisComposerText.includes('/' + diagnosisComposerSkillID + '(')
    )
      diagnosisComposerSkillID = '';
    if (
      diagnosisComposerExpertID &&
      !value.includes('@' + diagnosisComposerExpertID + '(') &&
      diagnosisComposerText.includes('@' + diagnosisComposerExpertID + '(')
    )
      diagnosisComposerExpertID = '';
    if (
      diagnosisComposerExpertGroupID &&
      !value.includes('@group:' + diagnosisComposerExpertGroupID + '(') &&
      diagnosisComposerText.includes(
        '@group:' + diagnosisComposerExpertGroupID + '('
      )
    )
      diagnosisComposerExpertGroupID = '';
    diagnosisComposerText = value;
    const before = value.slice(0, element.selectionStart);
    const match = before.match(/(?:^|\s)([\/@])([^\s]*)$/);
    if (!match) {
      diagnosisComposerMenu = '';
      diagnosisComposerMenuSearch = '';
      diagnosisComposerTokenStart = -1;
      return;
    }
    diagnosisComposerMenu = match[1] === '/' ? 'skill' : 'expert';
    diagnosisComposerMenuSearch = match[2];
    diagnosisComposerMenuAnchorElement = null;
    diagnosisComposerTokenStart =
      before.length - match[0].length + (match[0].startsWith(' ') ? 1 : 0);
    requestAnimationFrame(positionComposerMenuAtCaret);
  }

  function chooseComposerItem(
    kind: 'skill' | 'expert' | 'expert-group',
    item: DiagnosisCapabilityOption
  ) {
    draftRevision++;
    const textarea = diagnosisComposerTextarea;
    const start = diagnosisComposerTokenStart;
    if (!textarea || start < 0) return;
    const skill = kind === 'skill' ? item : null;
    const expert = kind === 'expert' ? item : null;
    const expertGroup = kind === 'expert-group' ? item : null;
    const tokenValue = skill?.id ?? expert?.id ?? '';
    const tokenName = skill?.name ?? expert?.name ?? '';
    const groupTokenValue = expertGroup?.id ?? '';
    const groupTokenName = expertGroup?.name ?? '';
    const token =
      kind === 'skill'
        ? `/${tokenValue}(${tokenName})`
        : expertGroup
          ? `@group:${groupTokenValue}(${groupTokenName})`
          : `@${tokenValue}(${tokenName})`;
    const cursor = textarea.selectionStart;
    const selectedID =
      kind === 'skill'
        ? diagnosisComposerSkillID
        : kind === 'expert-group'
          ? diagnosisComposerExpertGroupID
          : diagnosisComposerExpertID;
    const previous =
      kind === 'skill'
        ? skills.find((candidate) => candidate.id === selectedID)
        : kind === 'expert-group'
          ? expertGroups.find((candidate) => candidate.id === selectedID)
          : experts.find((candidate) => candidate.id === selectedID);
    const previousToken =
      kind === 'skill'
        ? previous
          ? `/${previous.id}(${previous.name})`
          : ''
        : kind === 'expert-group'
          ? previous
            ? `@group:${previous.id}(${previous.name})`
            : ''
          : previous
            ? `@${previous.id}(${previous.name})`
            : '';
    const otherToken =
      kind === 'expert'
        ? (() => {
            const group = expertGroups.find(
              (candidate) => candidate.id === diagnosisComposerExpertGroupID
            );
            return group ? `@group:${group.id}(${group.name})` : '';
          })()
        : kind === 'expert-group'
          ? (() => {
              const profile = experts.find(
                (candidate) => candidate.id === diagnosisComposerExpertID
              );
              return profile ? `@${profile.id}(${profile.name})` : '';
            })()
          : '';
    const currentSelected = selectedID === item.id;
    let baseText = diagnosisComposerText;
    let insertion = Math.max(0, start >= 0 ? start : cursor);
    for (const tokenToRemove of [previousToken, otherToken].filter(Boolean)) {
      const previousIndex = baseText.indexOf(tokenToRemove);
      if (previousIndex >= 0) {
        baseText = `${baseText.slice(0, previousIndex)}${baseText.slice(previousIndex + tokenToRemove.length)}`;
        if (previousIndex < insertion) insertion -= tokenToRemove.length;
      }
    }
    if (start >= 0 && cursor >= start) {
      const query = baseText.slice(start, cursor);
      if (/^[/@#]/.test(query)) {
        baseText = `${baseText.slice(0, start)}${baseText.slice(cursor)}`;
        insertion = start;
      }
    }
    const nextText = baseText.replace(/\s{2,}/g, ' ').trimStart();
    if (currentSelected) {
      diagnosisComposerText = nextText;
      if (kind === 'skill') diagnosisComposerSkillID = '';
      else if (kind === 'expert-group') diagnosisComposerExpertGroupID = '';
      else diagnosisComposerExpertID = '';
    } else {
      const insertAt = Math.min(insertion, nextText.length);
      diagnosisComposerText = `${nextText.slice(0, insertAt)}${token} ${nextText.slice(insertAt)}`;
      if (kind === 'skill') diagnosisComposerSkillID = item.id;
      else if (kind === 'expert-group') {
        diagnosisComposerExpertGroupID = item.id;
        diagnosisComposerExpertID = '';
      } else {
        diagnosisComposerExpertID = item.id;
        diagnosisComposerExpertGroupID = '';
      }
      diagnosisComposerTokenStart = insertAt + token.length + 1;
    }
    diagnosisComposerMenu = '';
    diagnosisComposerMenuSearch = '';
    requestAnimationFrame(() => {
      if (!currentSelected) {
        textarea.focus();
        textarea.setSelectionRange(
          diagnosisComposerTokenStart,
          diagnosisComposerTokenStart
        );
      }
    });
  }

  function addDiagnosisLink() {
    const value = window.prompt('输入链接地址');
    if (!value?.trim()) return;
    if (!/^https?:\/\//i.test(value.trim())) {
      onError('链接地址必须以 http:// 或 https:// 开头。');
      return;
    }
    diagnosisComposerLinks = [...diagnosisComposerLinks, value.trim()];
  }

  async function addDiagnosisAttachment(event: Event) {
    const input = event.currentTarget as HTMLInputElement;
    const files = Array.from(input.files ?? []);
    input.value = '';
    const accepted = /\.(txt|log|json|ya?ml|md|csv|xml|sql|toml|ini|conf)$/i;
    const currentSize = diagnosisComposerAttachments.reduce(
      (sum, item) => sum + item.content.length,
      0
    );
    if (diagnosisComposerAttachments.length + files.length > 10) {
      onError('每条诊断消息最多添加 10 个附件。');
      return;
    }
    let usedBytes = currentSize;
    const additions: DiagnosisAttachment[] = [];
    for (const file of files) {
      if (!accepted.test(file.name)) {
        onError(`${file.name} 不是支持的文本、日志或配置文件。`);
        continue;
      }
      if (usedBytes + file.size > 128 * 1024) {
        onError('文本附件总大小不能超过 128 KiB。');
        break;
      }
      const content = await file.text();
      usedBytes += content.length;
      additions.push({ name: file.name, media_type: file.type, content });
    }
    diagnosisComposerAttachments = [
      ...diagnosisComposerAttachments,
      ...additions
    ];
  }

  function modelCapabilityTooltip() {
    const labels: Record<string, string> = {
      text: '文本',
      stream: '流式',
      tool_calling: '工具调用',
      reasoning: '推理',
      embedding: '向量',
      audio: '音频',
      vision: '视觉',
      structured_output: '结构化输出'
    };
    const provider = diagnosisAvailableProviders.find(
      (item) => item.provider_id === selectedProviderId
    );
    const model = provider?.models.find(
      (item) => String(item.name ?? '') === String(llmModelName ?? '')
    );
    const tags: string[] =
      model?.capabilities ?? selectedDiagnosisModel?.capabilities ?? [];
    return tags.length
      ? `模型能力：${tags.map((tag) => labels[tag] ?? tag).join('、')}`
      : '模型能力：未声明';
  }

  function handleDiagnosisComposerKeydown(event: KeyboardEvent) {
    if (event.key === 'Escape' && diagnosisComposerMenu) {
      event.preventDefault();
      diagnosisComposerMenu = '';
      diagnosisComposerMenuSearch = '';
      return;
    }
    if (event.key === 'Enter' && !event.shiftKey) {
      event.preventDefault();
      void submitDiagnosisMessage(event.ctrlKey);
    }
  }

  async function scrollDiagnosisQuestionIntoView(messageID = '', content = '') {
    diagnosisAutoScrollEnabled = true;
    diagnosisQuestionAnchorPending = true;
    try {
      await tick();
      if (typeof requestAnimationFrame === 'function')
        await new Promise<void>((resolve) =>
          requestAnimationFrame(() => resolve())
        );
      const list =
        diagnosisMessageListElement ??
        document.querySelector<HTMLDivElement>('.diagnosis-message-list-f');
      if (!list) return;
      const candidates = Array.from(
        list.querySelectorAll<HTMLElement>('[data-diagnosis-message-id]')
      );
      const target = [...candidates]
        .reverse()
        .find(
          (item) =>
            (messageID && item.dataset.diagnosisMessageId === messageID) ||
            Boolean(content && item.dataset.diagnosisMessageContent === content)
        );
      if (!target) return;
      list.style.removeProperty('padding-bottom');
      const listRect = list.getBoundingClientRect();
      const targetRect = target.getBoundingClientRect();
      const targetOffset = list.clientHeight / 6;
      const nextTop =
        list.scrollTop + targetRect.top - listRect.top - targetOffset;
      const maxScroll = Math.max(0, list.scrollHeight - list.clientHeight);
      if (nextTop > maxScroll)
        list.style.paddingBottom = `${Math.ceil(nextTop - maxScroll)}px`;
      const reachableMax = Math.max(0, list.scrollHeight - list.clientHeight);
      diagnosisProgrammaticScrollUntil = performance.now() + 50;
      list.scrollTo({
        top: Math.min(Math.max(0, nextTop), reachableMax),
        behavior: 'auto'
      });
      diagnosisQuestionAnchorActive = true;
    } finally {
      diagnosisQuestionAnchorPending = false;
    }
  }

  async function scrollDiagnosisAnswerToBottom(sessionID: string) {
    await tick();
    if (typeof requestAnimationFrame === 'function')
      await new Promise<void>((resolve) =>
        requestAnimationFrame(() => resolve())
      );
    const list =
      diagnosisMessageListElement ??
      document.querySelector<HTMLDivElement>('.diagnosis-message-list-f');
    if (
      !list ||
      selectedDiagnosisId !== sessionID ||
      diagnosisQuestionAnchorPending
    )
      return;
    if (!diagnosisGenerating) {
      diagnosisQuestionAnchorActive = false;
      list.style.removeProperty('padding-bottom');
    }
    if (!diagnosisAutoScrollEnabled) return;
    const streamingMessage = list.querySelector<HTMLElement>(
      '.diagnosis-streaming-message'
    );
    if (streamingMessage) {
      const listRect = list.getBoundingClientRect();
      const answerRect = streamingMessage.getBoundingClientRect();
      if (
        diagnosisQuestionAnchorActive &&
        answerRect.bottom <= listRect.bottom + 1
      )
        return;
      diagnosisQuestionAnchorActive = false;
      if (list.style.paddingBottom) list.style.removeProperty('padding-bottom');
    }
    diagnosisProgrammaticScrollUntil = performance.now() + 50;
    list.scrollTo({
      top: Math.max(0, list.scrollHeight - list.clientHeight),
      behavior: 'auto'
    });
  }

  function stopDiagnosisGeneration() {
    return diagnosisSessionController.stop();
  }

  let modelSaving = false;
  async function changeModel(provider: string, name: string) {
    if (modelSaving) return;
    const id = selectedDiagnosisId;
    if (!id) {
      selectDiagnosisModelProvider(provider);
      selectDiagnosisModel(name);
      return;
    }
    const selection = diagnosisSessionSelectionToken;
    modelSaving = true;
    try {
      const session = await api.setDiagnosisModel(id, provider, name);
      if (
        id !== selectedDiagnosisId ||
        selection !== diagnosisSessionSelectionToken
      )
        return;
      selectedProviderId = provider;
      llmModelName = name;
      if (diagnosisSnapshot?.session.id === id)
        diagnosisSnapshot = {
          ...diagnosisSnapshot,
          session: {
            ...diagnosisSnapshot.session,
            provider_id: session.provider_id,
            model_name: session.model_name
          }
        };
    } catch (error) {
      onError(describeError(error, '模型保存失败'));
    } finally {
      modelSaving = false;
    }
  }

  function selectDiagnosisModelProvider(providerID: string) {
    const selection = providerModelSelection(
      diagnosisAvailableProviders,
      providerID,
      llmModelName
    );
    selectedProviderId = selection.providerId;
    llmModelName = selection.modelName;
  }

  function selectDiagnosisModel(modelName: string) {
    const provider =
      diagnosisAvailableProviders.find(
        (item) => item.provider_id === selectedProviderId
      ) ?? diagnosisAvailableProviders[0];
    if (!provider) return;
    selectedProviderId = provider.provider_id;
    llmModelName = modelName;
  }

  function beginDiagnosisEdit(message: DiagnosisMessage) {
    diagnosisEditingMessageId = message.id;
    diagnosisEditDraft = message.content;
  }

  function saveDiagnosisEdit() {
    if (modelSaving) {
      onError('正在保存模型，请稍后发送。');
      return;
    }
    return diagnosisCommands.saveDiagnosisEdit();
  }

  function toggleDiagnosisContext(resourceID: string) {
    diagnosisCommands.toggleDiagnosisContext(resourceID);
  }

  function toggleDiagnosisApplication(application: Application) {
    const selected = diagnosisApplicationIds.includes(application.id);
    replaceDiagnosisApplications(
      selected
        ? diagnosisApplicationIds.filter((id) => id !== application.id)
        : [...diagnosisApplicationIds, application.id]
    );
  }

  function replaceDiagnosisApplications(nextIDs: string[]) {
    const previous = new Set(diagnosisApplicationIds);
    const next = new Set(nextIDs);
    const added = new Set<string>();
    const removed = new Set<string>();
    const retained = new Set<string>();
    for (const app of diagnosisApplications) {
      if (!next.has(app.id) && !previous.has(app.id)) continue;
      const group = !next.has(app.id)
        ? removed
        : previous.has(app.id)
          ? retained
          : added;
      for (const id of applicationResourceIDs(app)) group.add(id);
    }
    void diagnosisCommands.replaceDiagnosisTargets(
      [
        ...diagnosisTargetIds.filter(
          (id) => !removed.has(id) || retained.has(id)
        ),
        ...added
      ],
      nextIDs
    );
  }

  function applicationResourceIDs(application: Application) {
    return [...application.instances, ...application.dependencies]
      .map((item) => item.target_resource_id)
      .filter((id) => diagnosisTargets.some((resource) => resource.id === id));
  }

  function diagnosisApplicationProjectName(application: Application) {
    return (
      applicationProjects.find(
        (project) => project.id === application.project_id
      )?.name ?? '所属项目未知'
    );
  }

  function diagnosisApplicationScopeType(application: Application) {
    const project = applicationProjects.find(
      (item) => item.id === application.project_id
    );
    return project ? scopeType(project.scope.id) : 'project';
  }

  function clearDiagnosisHistory() {
    return diagnosisCommands.clearDiagnosisHistory();
  }

  function newDiagnosisSession() {
    diagnosisSessionSelectionToken++;
    diagnosisCommands.newDiagnosisSession();
    diagnosisApplicationIds = [];
    applicationId = '';
  }

  function renameDiagnosisSession(session: DiagnosisSession) {
    diagnosisCommands.renameDiagnosisSession(session);
  }

  function deleteDiagnosisSession(session: DiagnosisSession) {
    return diagnosisCommands.deleteDiagnosisSession(session);
  }

  async function toggleDiagnosisSharing(session: DiagnosisSession) {
    try {
      const updated = await diagnosisSessionController.setDiagnosisSharing(
        session.id,
        !session.scope_shared
      );
      diagnosisSessions = diagnosisSessions.map((item) =>
        item.id === updated.id
          ? { ...item, scope_shared: updated.scope_shared }
          : item
      );
      if (diagnosisSnapshot?.session.id === updated.id)
        diagnosisSnapshot = {
          ...diagnosisSnapshot,
          session: {
            ...diagnosisSnapshot.session,
            scope_shared: updated.scope_shared
          }
        };
      onNotice(
        updated.scope_shared
          ? '会话已按当前范围共享。'
          : '会话已设为仅自己可见。'
      );
    } catch (error) {
      onError(describeError(error, '会话共享设置失败'));
    }
  }

  $: if (
    scopeId !== diagnosisLoadedScopeId ||
    projectId !== diagnosisLoadedProjectId
  ) {
    diagnosisLoadToken++;
    diagnosisSessionSelectionToken++;
    diagnosisLoadedScopeId = scopeId;
    diagnosisLoadedProjectId = projectId;
    diagnosisSessionController.close();
    selectedDiagnosisId = '';
    diagnosisSnapshot = null;
    diagnosisSessions = [];
    diagnosisTargetIds = [];
    diagnosisApplicationCandidates = [];
    diagnosisAvailableProviders = [];
    diagnosisModelsLoading = Boolean(scopeId);
    diagnosisApplicationIds = [];
    resetDiagnosisStreamState();
    if (scopeId) void loadDiagnosis(diagnosisLoadToken);
  }
  $: diagnosisApplications = diagnosisApplicationCandidates;
  $: associatedDiagnosisResourceIDs = new Set(
    diagnosisApplications.flatMap((application) =>
      [...application.instances, ...application.dependencies].map(
        (item) => item.target_resource_id
      )
    )
  );
  $: diagnosisTargets = contextResources.filter((resource) => {
    if (activeScopeType === 'platform') return true;
    if (associatedDiagnosisResourceIDs.has(resource.id)) return true;
    if (activeScopeType === 'project')
      return resourceInActiveWorkspace(resource);
    return (
      resource.scope_id !== platformScopeId &&
      resourceInActiveWorkspace(resource)
    );
  });
  $: {
    const selectedApplications = diagnosisApplicationIds
      .map((id) =>
        diagnosisApplications.find((application) => application.id === id)
      )
      .filter((application): application is Application =>
        Boolean(application)
      );
    const displayedResourceIDs = new Set<string>();
    const items: DiagnosisLoadedContextItem[] = [];

    for (const application of selectedApplications) {
      items.push({
        id: `application:${application.id}`,
        name: application.name,
        kind: 'application',
        tooltip: `类型：${diagnosisApplicationRuntimeLabel(application.runtime_kind)}\n归属：项目 · ${diagnosisApplicationProjectName(application)}`
      });
      for (const resourceID of applicationResourceIDs(application)) {
        if (
          displayedResourceIDs.has(resourceID) ||
          !diagnosisTargetIds.includes(resourceID)
        )
          continue;
        const resource = diagnosisTargets.find(
          (item) => item.id === resourceID
        );
        if (!resource) continue;
        displayedResourceIDs.add(resourceID);
        items.push({
          id: `resource:${resource.id}`,
          name: resource.name,
          kind: 'resource',
          tooltip: `类型：${resourceSchemaName(resource.kind)}\n归属：${scopeName(resource.scope_id)}`
        });
      }
    }

    for (const resourceID of diagnosisTargetIds) {
      if (displayedResourceIDs.has(resourceID)) continue;
      const resource = diagnosisTargets.find((item) => item.id === resourceID);
      if (!resource) continue;
      displayedResourceIDs.add(resourceID);
      items.push({
        id: `resource:${resource.id}`,
        name: resource.name,
        kind: 'resource',
        tooltip: `类型：${resourceSchemaName(resource.kind)}\n归属：${scopeName(resource.scope_id)}`
      });
    }
    diagnosisLoadedContextItems = items;
  }
  $: if (!selectedDiagnosisId && !diagnosisSnapshot && applicationId) {
    const initialApplication = diagnosisApplications.find(
      (item) => item.id === applicationId
    );
    if (
      initialApplication &&
      !diagnosisApplicationIds.includes(initialApplication.id)
    ) {
      diagnosisApplicationIds = [initialApplication.id];
      diagnosisTargetIds = applicationResourceIDs(initialApplication);
    }
  }
  $: if (!llmModelName && selectedProviderId) {
    const available = diagnosisAvailableProviders.find(
      (item) => item.provider_id === selectedProviderId
    );
    llmModelName = String(available?.models[0]?.name ?? '');
  }
  $: {
    const provider = diagnosisAvailableProviders.find(
      (item) => item.provider_id === selectedProviderId
    );
    selectedDiagnosisModel = provider?.models.find(
      (item) => String(item.name ?? '') === String(llmModelName ?? '')
    );
  }
  function composerReferenceMatches(
    id: string,
    name: string,
    tags: string[],
    query: string
  ) {
    const parts = query
      .trim()
      .toLowerCase()
      .replace(/^[/@#]/, '')
      .split('(')
      .filter(Boolean);
    const searchable = [id, name, ...(tags ?? [])].join(' ').toLowerCase();
    return !parts.length || parts.some((part) => searchable.includes(part));
  }
  $: filteredComposerSkills = skills.filter((item) =>
    composerReferenceMatches(
      item.id,
      item.name,
      item.tags,
      diagnosisComposerMenuSearch
    )
  );
  $: filteredComposerExperts = experts.filter((item) =>
    composerReferenceMatches(
      item.id,
      item.name,
      item.tags,
      diagnosisComposerMenuSearch
    )
  );
  $: filteredComposerExpertGroups = expertGroups.filter((item) =>
    composerReferenceMatches(
      item.id,
      item.name,
      item.tags,
      diagnosisComposerMenuSearch
    )
  );
  function escapeComposerHTML(value: string) {
    return value.replace(
      /[&<>"']/g,
      (char) =>
        ({
          '&': '&amp;',
          '<': '&lt;',
          '>': '&gt;',
          '"': '&quot;',
          "'": '&#39;'
        })[char] ?? char
    );
  }
  $: composerMarkup = escapeComposerHTML(diagnosisComposerText)
    .replace(
      /(^|\s)(\/[^\s]+)/g,
      '$1<span class="composer-skill-token">$2</span>'
    )
    .replace(
      /(^|\s)(@[^\s]+)/g,
      '$1<span class="composer-expert-token">$2</span>'
    )
    .replace(/\n/g, '<br>');
  $: diagnosisContextUsage = {
    used: Math.max(
      1,
      Math.ceil(
        (diagnosisComposerText.length +
          (diagnosisSnapshot?.messages ?? []).reduce(
            (sum, message) => sum + message.content.length,
            0
          ) +
          diagnosisTargetIds.reduce((sum, id) => {
            const resource = diagnosisTargets.find((item) => item.id === id);
            return sum + JSON.stringify(resource?.config ?? {}).length + 160;
          }, 0) +
          diagnosisApplicationIds.length * 120 +
          (diagnosisSnapshot?.events ?? [])
            .filter((event) => /skill|expert|agent/i.test(event.type))
            .reduce(
              (sum, event) =>
                sum + JSON.stringify(event.payload ?? {}).length + 320,
              0
            )) /
          4
      )
    ),
    total: Number(selectedDiagnosisModel?.context_window_tokens ?? 128000)
  };
  $: {
    const list = diagnosisMessageListElement;
    if (list !== diagnosisScrollListenerElement) {
      diagnosisScrollListenerCleanup?.();
      diagnosisScrollListenerElement = list;
      if (list) {
        const onScroll = () => {
          if (performance.now() < diagnosisProgrammaticScrollUntil) return;
          const distanceFromBottom =
            list.scrollHeight - list.clientHeight - list.scrollTop;
          diagnosisAutoScrollEnabled = distanceFromBottom <= 8;
        };
        list.addEventListener('scroll', onScroll, { passive: true });
        diagnosisScrollListenerCleanup = () =>
          list.removeEventListener('scroll', onScroll);
      }
    }
  }

  onDestroy(() => {
    diagnosisLoadToken++;
    diagnosisSessionController.close();
    diagnosisScrollListenerCleanup?.();
  });
  $: {
    const finishing =
      followingDiagnosisSession &&
      followingDiagnosisSession === selectedDiagnosisId;
    followingDiagnosisSession = diagnosisGenerating ? selectedDiagnosisId : '';
    if (
      (diagnosisGenerating || finishing || diagnosisAnswerCompleted) &&
      !diagnosisQuestionAnchorPending &&
      (diagnosisSnapshot?.events?.length || diagnosisStreamingText || finishing)
    )
      void scrollDiagnosisAnswerToBottom(selectedDiagnosisId);
  }

  onMount(() => {
    const cleanupDocumentListeners = installDiagnosisDocumentListeners({
      copyCode: copyDiagnosisCode
    });
    const closeComposerMenuOnOutsideClick = (event: PointerEvent) => {
      const target = event.target;
      if (
        diagnosisComposerMenu &&
        target instanceof Node &&
        !diagnosisComposerMenuElement?.contains(target) &&
        !diagnosisComposerTextarea?.contains(target) &&
        !diagnosisComposerMenuAnchorElement?.contains(target)
      ) {
        diagnosisComposerMenu = '';
        diagnosisComposerMenuSearch = '';
      }
      if (
        diagnosisCollaborationMenuOpen &&
        target instanceof Node &&
        !diagnosisCollaborationPicker?.contains(target)
      ) {
        diagnosisCollaborationMenuOpen = false;
      }
    };
    document.addEventListener('pointerdown', closeComposerMenuOnOutsideClick);
    return () => {
      cleanupDocumentListeners();
      document.removeEventListener(
        'pointerdown',
        closeComposerMenuOnOutsideClick
      );
    };
  });

  const isLastDiagnosisUser = (index: number) =>
    getIsLastDiagnosisUser(diagnosisSnapshot, index);
  const diagnosisResourceName = (resourceID?: string) =>
    getDiagnosisResourceName(resources, diagnosisTargets, resourceID);
  const diagnosisEvidenceSummary = (evidence: DiagnosisEvidence) =>
    getDiagnosisEvidenceSummary(evidence);
  const diagnosisEvidenceSourceTools = (
    snapshot: DiagnosisSnapshot,
    evidence: DiagnosisEvidence
  ) => getDiagnosisEvidenceSourceTools(snapshot, evidence);
  const diagnosisShouldShowEmptyAnswer = () =>
    shouldShowEmptyDiagnosisAnswer(
      diagnosisSnapshot,
      diagnosisAnswerCompleted,
      diagnosisStreamingText,
      diagnosisGenerating
    );

  function copyDiagnosisMessage(
    message: DiagnosisMessage,
    processExpanded: boolean,
    onCopied: () => void
  ) {
    copyDiagnosisText(
      diagnosisMessageClipboardText(
        message,
        processExpanded,
        diagnosisSnapshot
      ),
      onCopied,
      onNotice
    );
  }

  function copyStreamingAnswer(onCopied: () => void) {
    copyDiagnosisText(
      diagnosisStreamingClipboardText(
        diagnosisStreamingText,
        diagnosisSnapshot,
        diagnosisLiveProcessExpanded
      ),
      onCopied,
      onNotice
    );
  }

  function copyDiagnosisCode(encoded: string): Promise<boolean> {
    return new Promise((resolve) => {
      copyDiagnosisText(
        decodeDiagnosisCode(encoded),
        () => resolve(true),
        (message) => {
          onNotice(message);
          resolve(false);
        }
      );
    });
  }

  const diagnosisActiveCausalChain = activeDiagnosisCausalChain;

  async function scrollToDiagnosisEvidence(id: string) {
    diagnosisContextTab = 'evidence';
    await tick();
    if (!document.getElementById(`evidence-${id}`) && diagnosisSnapshot) {
      try {
        const evidence = await api.diagnosisEvidence(
          diagnosisSnapshot.session.id,
          id
        );
        if (selectedDiagnosisId === diagnosisSnapshot.session.id) {
          diagnosisSnapshot = diagnosisSnapshot.evidence.some(
            (item) => item.id === evidence.id
          )
            ? diagnosisSnapshot
            : {
                ...diagnosisSnapshot,
                evidence: [...diagnosisSnapshot.evidence, evidence]
              };
        }
      } catch (error) {
        onError(describeError(error, '证据读取失败'));
        return;
      }
      await tick();
    }
    const target = document.getElementById(`evidence-${id}`);
    if (!target) return;
    const record = target.closest<HTMLDetailsElement>(
      'details.diagnosis-evidence-record'
    );
    if (record && !record.open) {
      record.open = true;
      record.dispatchEvent(new Event('toggle'));
    }
    if (target instanceof HTMLDetailsElement && !target.open) {
      target.open = true;
      target.dispatchEvent(new Event('toggle'));
    }
    target.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  }

  $: currentSession =
    diagnosisSnapshot?.session.id === selectedDiagnosisId
      ? diagnosisSnapshot.session
      : diagnosisSessions.find((session) => session.id === selectedDiagnosisId);
  function latestOutputType(snapshot: DiagnosisSnapshot | null) {
    const run = snapshot?.runs.find((item) => item.status === 'running');
    const events = snapshot?.events;
    if (!run || !events) return;
    for (let i = events.length - 1; i >= 0; i--) {
      const { type, payload } = events[i];
      if (payload?.run_id !== run.id || payload.attempt !== run.attempt)
        continue;
      if (
        /^(assistant\.delta|phase\.changed|model\.resumed|tool\.|investigation\.|knowledge\.)/.test(
          type
        )
      )
        return type;
    }
  }
  $: latestOutput = latestOutputType(diagnosisSnapshot);
  $: currentStatus =
    diagnosisGenerating &&
    !diagnosisAnswerCompleted &&
    diagnosisStreamingText.trim() &&
    (!latestOutput || latestOutput === 'assistant.delta')
      ? 'answering'
      : diagnosisGenerating && !isDiagnosisRunning(currentSession?.status ?? '')
        ? 'generating'
        : currentSession?.status;
  $: currentInterruption = diagnosisInterruptionReason(
    currentStatus,
    currentSession?.error_message,
    diagnosisInterruptedReason
  );

  function startDiagnosisResize(
    side: 'history' | 'context',
    event: PointerEvent
  ) {
    startDiagnosisPanelResize(
      side,
      event,
      () => ({
        history: diagnosisHistoryWidth,
        context: diagnosisContextWidth
      }),
      (resizingSide, width) => {
        if (resizingSide === 'history') diagnosisHistoryWidth = width;
        else diagnosisContextWidth = width;
      }
    );
  }

  $: modelGroups = diagnosisAvailableProviders.map((provider) => ({
    value: provider.provider_id,
    label: provider.name,
    options: provider.models.map((model) => ({
      value: String(model.name ?? ''),
      label: String(model.name ?? '')
    }))
  }));

  $: diagnosisAvailableModelCount = diagnosisAvailableProviders.reduce(
    (count, provider) => count + provider.models.length,
    0
  );
  $: diagnosisSessionModelUnavailable = Boolean(
    currentSession?.provider_id &&
    currentSession.model_name &&
    !diagnosisAvailableProviders.some(
      (provider) =>
        provider.provider_id === currentSession?.provider_id &&
        provider.models.some(
          (model) =>
            String(model.name ?? '') === String(currentSession?.model_name)
        )
    )
  );

  $: diagnosisModelValidationMessage = diagnosisModelsLoading
    ? '正在加载可用模型，请稍后再发送。'
    : diagnosisAvailableModelCount === 0
      ? '当前范围没有可用的诊断模型，请先配置或启用模型渠道。'
      : selectedDiagnosisModel
        ? ''
        : diagnosisSessionModelUnavailable
          ? '当前会话使用的模型已不可用，请重新选择模型后再发送。'
          : '请选择一个可用的诊断模型后再发送。';
  $: diagnosisModelValid = diagnosisModelValidationMessage === '';

  function focusDiagnosisModelPicker() {
    diagnosisModelPickerElement
      ?.querySelector<HTMLElement>('[role="button"]')
      ?.focus();
  }
</script>

<section
  class="diagnosis-workbench-f"
  class:history-collapsed={diagnosisHistoryCollapsed}
  class:context-collapsed={diagnosisContextCollapsed}
  style={`--diagnosis-history-width:${diagnosisHistoryWidth}px;--diagnosis-context-width:${diagnosisContextWidth}px`}
>
  {#if !diagnosisHistoryCollapsed}
    <DiagnosisSessionHistory
      sessions={diagnosisSessions}
      {currentStatus}
      {currentInterruption}
      bind:search={diagnosisSessionSearch}
      selectedId={selectedDiagnosisId}
      {currentUserId}
      {formatDate}
      statusLabel={diagnosisStatusLabel}
      interruptionReason={diagnosisInterruptionReason}
      onOpen={(id) => openDiagnosis(id)}
      onNew={newDiagnosisSession}
      onClear={() => clearDiagnosisHistory()}
      onShare={(session) => toggleDiagnosisSharing(session)}
      onRename={renameDiagnosisSession}
      onDelete={deleteDiagnosisSession}
    />
  {/if}
  <div
    class="diagnosis-splitter left"
    role="separator"
    aria-orientation="vertical"
    on:pointerdown={(event) => startDiagnosisResize('history', event)}
  >
    <button
      aria-label={diagnosisHistoryCollapsed ? '展开会话历史' : '折叠会话历史'}
      on:click={() => (diagnosisHistoryCollapsed = !diagnosisHistoryCollapsed)}
      >{#if diagnosisHistoryCollapsed}<ChevronRight
          size={16}
        />{:else}<ChevronLeft size={16} />{/if}</button
    >
  </div>
  <section class="diagnosis-conversation-f">
    <header class="diagnosis-conversation-head">
      <div class="diagnosis-conversation-title">
        <h1>
          {diagnosisSnapshot?.session.title ||
            '新建会话'}{#if !diagnosisSnapshot}<small>SESSION</small>{/if}
        </h1>
        <small>{scopeLabel} · 只读证据链</small>
      </div>
      {#if diagnosisLoadedContextItems.length > 0}<div
          class="diagnosis-loaded-context"
        >
          <div class="diagnosis-context-resources">
            {#each diagnosisLoadedContextItems as item (item.id)}<span
                class="diagnosis-context-chip"
                class:application={item.kind === 'application'}
                class:resource={item.kind === 'resource'}
                data-tooltip={item.tooltip}>{item.name}</span
              >{/each}
          </div>
        </div>{/if}
      <div class="diagnosis-head-actions">
        <span
          class="diagnosis-head-status"
          style:color={executionStatusColor(currentStatus)}
          data-tooltip={currentInterruption || undefined}
          ><i class:running={diagnosisGenerating}></i>{currentStatus
            ? diagnosisStatusLabel(currentStatus)
            : '等待提问'}</span
        ><button
          class="icon-button"
          type="button"
          aria-label="新建诊断会话"
          data-tooltip="新建诊断会话"
          on:click={newDiagnosisSession}><MessageSquarePlus size={16} /></button
        >
      </div>
    </header>
    <DiagnosisConversationMessages
      loadOlder={diagnosisSessionController.loadOlder}
      bind:diagnosisMessageListElement
      {diagnosisSnapshot}
      {busy}
      bind:diagnosisEditingMessageId
      bind:diagnosisEditDraft
      bind:diagnosisProcessExpanded
      bind:diagnosisActionExpanded
      bind:diagnosisLiveProcessExpanded
      {diagnosisGenerating}
      {diagnosisAnswerCompleted}
      {diagnosisStreamingText}
      {diagnosisInterruptedReason}
      {diagnosisStreamingStartedAt}
      {formatDate}
      renderMarkdown={(text, options) =>
        renderDiagnosisMarkdown(text, {
          ...options,
          citations: diagnosisCitationSources(diagnosisSnapshot)
        })}
      onEvidenceClick={scrollToDiagnosisEvidence}
      {diagnosisStatusLabel}
      {diagnosisHasRunningActions}
      {diagnosisHasPersistedNewAnswer}
      {diagnosisShouldShowEmptyAnswer}
      {diagnosisActionLabel}
      {isLastDiagnosisUser}
      {beginDiagnosisEdit}
      {saveDiagnosisEdit}
      {forking}
      forkAnswer={currentUserId &&
      diagnosisSnapshot?.session.actor_user_id === currentUserId
        ? forkAnswer
        : undefined}
      {copyDiagnosisMessage}
      {copyStreamingAnswer}
      copyDiagnosisAction={(content) =>
        copyDiagnosisText(
          content,
          () => onNotice('工具内容已复制。'),
          onNotice
        )}
    />
    <form
      class="diagnosis-composer-f"
      on:submit|preventDefault={(event) =>
        void submitDiagnosisMessage(
          (event as unknown as KeyboardEvent).ctrlKey
        )}
    >
      <DiagnosisGuidanceQueue
        paused={diagnosisActivity(diagnosisSnapshot).paused}
        messages={diagnosisSnapshot?.queued_messages ?? []}
        onGuide={(message) =>
          modelSaving
            ? onError('正在保存模型，请稍后引导。')
            : diagnosisCommands.guideQueuedMessage(message.id)}
        onEdit={(message) => diagnosisCommands.beginQueuedMessageEdit(message)}
        onDelete={(message) =>
          diagnosisCommands.deleteQueuedMessage(message.id)}
        onReorder={(messageIDs) =>
          diagnosisCommands.reorderQueuedMessages(messageIDs)}
      />
      <div class="diagnosis-composer-shell">
        {#if diagnosisQueuedEditMessageId}
          <div class="diagnosis-guidance-editing">
            正在编辑队列消息
            <button
              type="button"
              on:click={() => {
                diagnosisQueuedEditMessageId = '';
                diagnosisComposerText = '';
                diagnosisComposerLinks = [];
                diagnosisComposerAttachments = [];
                diagnosisComposerSkillID =
                  diagnosisComposerExpertID =
                  diagnosisComposerExpertGroupID =
                    '';
              }}>取消</button
            >
          </div>
        {/if}
        <div class="diagnosis-composer-highlight" aria-hidden="true">
          {@html composerMarkup}
        </div>
        <textarea
          bind:this={diagnosisComposerTextarea}
          value={diagnosisComposerText}
          on:input={(event) =>
            updateDiagnosisComposer(
              (event.currentTarget as HTMLTextAreaElement).value,
              event.currentTarget as HTMLTextAreaElement
            )}
          on:keydown={handleDiagnosisComposerKeydown}
          placeholder="描述问题，Enter 发送 · Shift + Enter 换行 · @选择专家或专家组 · /选择技能"
          aria-label="输入诊断问题"
          rows="3"
          maxlength="16000"
          on:scroll={() => {
            if (diagnosisComposerMenu && !diagnosisComposerMenuAnchorElement)
              positionComposerMenuAtCaret();
          }}
          on:keyup={() => {
            if (diagnosisComposerMenu && !diagnosisComposerMenuAnchorElement)
              positionComposerMenuAtCaret();
          }}
        ></textarea>
        {#if diagnosisComposerMenu}<div
            class="diagnosis-composer-token-menu"
            role="listbox"
            bind:this={diagnosisComposerMenuElement}
            style={diagnosisComposerMenuPosition}
          >
            <SearchInput
              bind:value={diagnosisComposerMenuSearch}
              width="100%"
              height="28px"
              placeholder={diagnosisComposerMenu === 'skill'
                ? '搜索技能'
                : '搜索专家或专家组'}
              ariaLabel={diagnosisComposerMenu === 'skill'
                ? '搜索技能'
                : '搜索专家或专家组'}
            />
            <div class="diagnosis-composer-token-list">
              {#if diagnosisComposerMenu === 'skill'}
                {#each filteredComposerSkills as item}<button
                    type="button"
                    role="option"
                    aria-selected={diagnosisComposerSkillID === item.id}
                    on:click={() => chooseComposerItem('skill', item)}
                    ><strong>/{item.id}({item.name})</strong><span
                      >{diagnosisComposerSkillID === item.id
                        ? '已选择'
                        : item.tags?.join(' · ')}</span
                    ></button
                  >{:else}<span>暂无可用技能</span>{/each}
              {:else}
                {#each filteredComposerExperts as item}<button
                    type="button"
                    role="option"
                    aria-selected={diagnosisComposerExpertID === item.id}
                    on:click={() => chooseComposerItem('expert', item)}
                    ><strong>@{item.id}({item.name})</strong><span
                      >{item.description || '—'}</span
                    ><em class="diagnosis-composer-token-type expert">专家</em
                    ></button
                  >{/each}
                {#each filteredComposerExpertGroups as item}<button
                    type="button"
                    role="option"
                    aria-selected={diagnosisComposerExpertGroupID === item.id}
                    on:click={() => chooseComposerItem('expert-group', item)}
                    ><strong>@group:{item.id}({item.name})</strong><span
                      >{item.description || '—'}</span
                    ><em class="diagnosis-composer-token-type group">专家组</em
                    ></button
                  >{/each}
                {#if !filteredComposerExperts.length && !filteredComposerExpertGroups.length}
                  <span>暂无可用专家或专家组</span>
                {/if}
              {/if}
            </div>
          </div>{/if}
        <div class="diagnosis-composer-tools">
          <div>
            <input
              bind:this={diagnosisComposerFileInput}
              class="diagnosis-hidden-file-input"
              type="file"
              multiple
              accept=".txt,.log,.json,.yaml,.yml,.md,.csv,.xml,.sql,.toml,.ini,.conf"
              on:change={addDiagnosisAttachment}
            />
            <button
              type="button"
              class="diagnosis-tool"
              data-tooltip="添加附件"
              on:click={() => diagnosisComposerFileInput?.click()}
              ><Paperclip size={15} />附件</button
            ><button
              type="button"
              class="diagnosis-tool"
              data-tooltip="添加链接"
              on:click={addDiagnosisLink}><Link2 size={15} />链接</button
            ><button
              type="button"
              class="diagnosis-tool"
              data-tooltip="选择技能"
              on:click={(event) => toggleComposerMenu('skill', event)}
              ><Sparkles size={15} />技能</button
            ><button
              type="button"
              class="diagnosis-tool"
              data-tooltip="选择专家"
              on:click={(event) => toggleComposerMenu('expert', event)}
              ><Bot size={15} />专家</button
            >
            <div
              class="diagnosis-collaboration-picker"
              bind:this={diagnosisCollaborationPicker}
            >
              <button
                type="button"
                class="diagnosis-tool"
                aria-label="诊断协同度"
                aria-haspopup="listbox"
                aria-expanded={diagnosisCollaborationMenuOpen}
                on:click={(event) => {
                  diagnosisCollaborationMenuOpen =
                    !diagnosisCollaborationMenuOpen;
                  if (diagnosisCollaborationMenuOpen)
                    diagnosisCollaborationMenuPosition = menuPositionAbove(
                      (
                        event.currentTarget as HTMLElement
                      ).getBoundingClientRect(),
                      180
                    );
                }}
                ><svelte:component
                  this={selectedCollaboration.icon}
                  size={15}
                />{selectedCollaboration.label}</button
              >
              {#if diagnosisCollaborationMenuOpen}<div
                  class="diagnosis-collaboration-menu"
                  role="listbox"
                  aria-label="诊断协同度"
                  style={diagnosisCollaborationMenuPosition}
                >
                  {#each diagnosisCollaborationOptions as option}
                    <button
                      type="button"
                      role="option"
                      aria-selected={diagnosisCollaboration === option.value}
                      on:click={() => {
                        diagnosisCollaborationMenuOpen = false;
                        void diagnosisCommands.setCollaboration(option.value);
                      }}
                      ><svelte:component
                        this={option.icon}
                        size={15}
                      />{option.label}</button
                    >
                  {/each}
                </div>{/if}
            </div>
          </div>
          {#if diagnosisComposerAttachments.length || diagnosisComposerLinks.length}<div
              class="diagnosis-composer-attached-items"
            >
              {#each diagnosisComposerAttachments as attachment, index}<span
                  class="diagnosis-composer-attachment"
                  >{attachment.name}<button
                    type="button"
                    aria-label={`移除附件 ${attachment.name}`}
                    on:click={() =>
                      (diagnosisComposerAttachments =
                        diagnosisComposerAttachments.filter(
                          (_, itemIndex) => itemIndex !== index
                        ))}>×</button
                  ></span
                >{/each}
              {#each diagnosisComposerLinks as link, index}<span
                  class="diagnosis-composer-attachment diagnosis-composer-link"
                  >{link}<button
                    type="button"
                    aria-label="移除链接"
                    on:click={() =>
                      (diagnosisComposerLinks = diagnosisComposerLinks.filter(
                        (_, itemIndex) => itemIndex !== index
                      ))}>×</button
                  ></span
                >{/each}
            </div>{/if}
          <div
            class="diagnosis-model-picker"
            style={`--diagnosis-model-width:${modelPickerWidth}`}
            bind:this={diagnosisModelPickerElement}
          >
            <DropdownSelect
              groups={modelGroups}
              group={selectedProviderId}
              value={llmModelName}
              ariaLabel="选择渠道和模型"
              disabled={diagnosisModelsLoading ||
                diagnosisAvailableModelCount === 0}
              placeholder={diagnosisModelsLoading
                ? '正在加载可用模型'
                : diagnosisAvailableModelCount
                  ? '请选择可用模型'
                  : '暂无可用模型'}
              tooltip={modelCapabilityTooltip()}
              placement="top"
              menuWidth={modelPickerWidth}
              menuClass="diagnosis-model-menu"
              on:groupedchange={(event) => {
                void changeModel(event.detail.group, event.detail.value);
              }}
            />
            {#if diagnosisModelValidationMessage}<div
                class="diagnosis-model-status"
                role="status"
                aria-live="polite"
              >
                <span>{diagnosisModelValidationMessage}</span>
                {#if !diagnosisModelsLoading && diagnosisAvailableModelCount === 0 && canManageProvider}<button
                    type="button"
                    on:click={onOpenModels}>前往模型配置</button
                  >{/if}
              </div>{/if}
            <button
              class="primary diagnosis-send-button"
              type="button"
              disabled={busy ||
                modelSaving ||
                diagnosisSubmissionPending ||
                !diagnosisModelValid ||
                (!diagnosisComposerText.trim() &&
                  !diagnosisComposerAttachments.length &&
                  !diagnosisComposerLinks.length)}
              on:click={(event) => void submitDiagnosisMessage(event.ctrlKey)}
              ><Send size={14} />发送</button
            >
            {#if diagnosisGenerating}<button
                class="diagnosis-stop-button"
                type="button"
                aria-label="停止回答"
                data-tooltip="停止回答"
                on:click={() => void stopDiagnosisGeneration()}
                ><Square size={14} fill="currentColor" />停止</button
              >{/if}
          </div>
        </div>
      </div>
    </form>
  </section>
  <div
    class="diagnosis-splitter right"
    role="separator"
    aria-orientation="vertical"
    on:pointerdown={(event) => startDiagnosisResize('context', event)}
  >
    <button
      aria-label={diagnosisContextCollapsed
        ? '展开诊断上下文'
        : '折叠诊断上下文'}
      on:click={() => (diagnosisContextCollapsed = !diagnosisContextCollapsed)}
      >{#if diagnosisContextCollapsed}<ChevronLeft
          size={16}
        />{:else}<ChevronRight size={16} />{/if}</button
    >
  </div>
  {#if !diagnosisContextCollapsed}<DiagnosisContextPanel
      {diagnosisSnapshot}
      {diagnosisTargets}
      {diagnosisApplications}
      {applicationProjects}
      {applicationTeams}
      {diagnosisApplicationIds}
      {diagnosisTargetIds}
      bind:diagnosisContextTab
      {toggleDiagnosisContext}
      replaceDiagnosisTargets={diagnosisCommands.replaceDiagnosisTargets}
      {replaceDiagnosisApplications}
      {toggleDiagnosisApplication}
      contextUsage={diagnosisContextUsage}
      {resourceIcon}
      {resourceSchemaName}
      {scopeName}
      {scopeType}
      applicationProjectName={diagnosisApplicationProjectName}
      applicationScopeType={diagnosisApplicationScopeType}
      {diagnosisActiveCausalChain}
      {diagnosisCausalNodes}
      {diagnosisCausalEvidenceIDs}
      {scrollToDiagnosisEvidence}
      {diagnosisEvidenceTimeline}
      {diagnosisEvidenceSourceTools}
      {diagnosisEvidenceSummary}
      {loadMoreDiagnosisEvidence}
      {diagnosisEvidenceLoading}
      {diagnosisResourceName}
      {formatDate}
    />{/if}
</section>
