import { expect, it, vi } from 'vitest';
import {
  createDiagnosisCommands,
  type DiagnosisCommandOptions,
  type DiagnosisCommandState
} from './diagnosisCommands';

function sessionCommands(validationMessage = '') {
  const state = {
    selectedSessionID: 's',
    applicationIDs: [],
    targetIDs: [],
    generating: true,
    links: [],
    attachments: []
  } as unknown as DiagnosisCommandState;
  const askDiagnosis = vi
    .fn()
    .mockResolvedValue({ id: 'q', guidance_for: 'active' });
  const replaceDiagnosisTargets = vi.fn();
  const onError = vi.fn();
  const focusModel = vi.fn();
  const clear = vi.fn();
  const updateDiagnosisQueuedMessage = vi.fn();
  const followQuestion = vi.fn();
  const setDiagnosisCollaboration = vi.fn();
  const confirm = vi.fn(() => true);
  const commands = createDiagnosisCommands({
    session: {
      setDiagnosisCollaboration,
      submit: async (operation: () => Promise<unknown>) => ({
        result: await operation(),
        stopRequested: false
      }),
      askDiagnosis,
      updateDiagnosisQueuedMessage,
      followQuestion,
      replaceDiagnosisTargets,
      refresh: vi.fn()
    } as unknown as DiagnosisCommandOptions['session'],
    getState: () => ({ ...state }),
    updateState: (patch) => Object.assign(state, patch),
    runAction: (operation) => operation(),
    refreshDiagnosis: vi.fn(),
    openDiagnosis: vi.fn(),
    confirm,
    prompt: vi.fn(),
    resetStreamState: vi.fn(),
    onError,
    validateModel: () => validationMessage,
    focusModel
  });
  return {
    commands,
    confirm,
    setDiagnosisCollaboration,
    updateDiagnosisQueuedMessage,
    followQuestion,
    state,
    askDiagnosis,
    replaceDiagnosisTargets,
    onError,
    focusModel,
    clear
  };
}

it('blocks submission and preserves the composer when the model is invalid', async () => {
  const { commands, askDiagnosis, onError, focusModel, clear } =
    sessionCommands('请选择一个可用的诊断模型后再发送。');
  await commands.submitDiagnosisMessage('read', clear);
  expect(askDiagnosis).not.toHaveBeenCalled();
  expect(clear).not.toHaveBeenCalled();
  expect(onError).toHaveBeenCalledWith('请选择一个可用的诊断模型后再发送。');
  expect(focusModel).toHaveBeenCalledOnce();
});

it('waits for application and resource edits before submitting a follow-up', async () => {
  const { commands, askDiagnosis, replaceDiagnosisTargets, clear } =
    sessionCommands();
  let release!: () => void;
  replaceDiagnosisTargets.mockReturnValueOnce(
    new Promise<void>((resolve) => (release = resolve))
  );
  const first = commands.replaceDiagnosisTargets(['repo'], ['app']);
  const second = commands.toggleDiagnosisContext('db');
  const send = commands.submitDiagnosisMessage('read code', clear);
  await Promise.resolve();
  expect(replaceDiagnosisTargets).toHaveBeenCalledTimes(1);
  expect(askDiagnosis).not.toHaveBeenCalled();
  release();
  await Promise.all([first, second, send]);
  expect(replaceDiagnosisTargets.mock.calls).toEqual([
    ['s', ['repo'], ['app']],
    ['s', ['repo', 'db'], ['app']]
  ]);
  expect(askDiagnosis).toHaveBeenCalledOnce();
  expect(askDiagnosis.mock.calls[0][1]).not.toHaveProperty('application_ids');
  expect(askDiagnosis.mock.calls[0][1]).not.toHaveProperty(
    'target_resource_ids'
  );
});

it('restores the last saved selection and keeps the question if a save fails', async () => {
  const {
    commands,
    state,
    askDiagnosis,
    replaceDiagnosisTargets,
    onError,
    clear
  } = sessionCommands();
  replaceDiagnosisTargets
    .mockResolvedValueOnce([])
    .mockRejectedValueOnce(new Error('forbidden'));
  const first = commands.replaceDiagnosisTargets(['repo'], ['app']);
  const second = commands.replaceDiagnosisTargets(['hidden'], ['other']);
  await commands.submitDiagnosisMessage('read', clear);
  await Promise.all([first, second]);
  expect(state.applicationIDs).toEqual(['app']);
  expect(state.targetIDs).toEqual(['repo']);
  expect(onError).toHaveBeenCalledOnce();
  expect(askDiagnosis).not.toHaveBeenCalled();
  expect(clear).not.toHaveBeenCalled();
});

it('edits and prioritizes a queued message in one request', async () => {
  const {
    state,
    commands,
    clear,
    updateDiagnosisQueuedMessage,
    followQuestion,
    askDiagnosis
  } = sessionCommands();
  state.queuedEditMessageID = 'queued';
  await commands.submitDiagnosisMessage('新内容', clear, true);
  expect(updateDiagnosisQueuedMessage).toHaveBeenCalledExactlyOnceWith(
    's',
    'queued',
    expect.objectContaining({ content: '新内容', guide: true })
  );
  expect(askDiagnosis).not.toHaveBeenCalled();
  expect(followQuestion).toHaveBeenCalledWith('s', 'queued');
});

it.each(['same', 'other'])(
  'preserves a newer draft in the %s session',
  async (where) => {
    const h = sessionCommands();
    let release!: () => void;
    h.askDiagnosis.mockReturnValueOnce(
      new Promise(
        (resolve) =>
          (release = () => resolve({ id: 'm', guidance_for: 'active' }))
      )
    );
    const sending = h.commands.submitDiagnosisMessage('first', h.clear);
    await vi.waitFor(() => expect(h.askDiagnosis).toHaveBeenCalled());
    if (where === 'other') h.state.selectedSessionID = 'b';
    h.state.composerText = 'second';
    h.state.links = ['https://example.org'];
    release();
    await sending;
    expect(h.state.links).toEqual(['https://example.org']);
    expect(h.clear).not.toHaveBeenCalled();
  }
);
it.each(['same', 'other'])(
  'applies collaboration only to the live %s session',
  async (where) => {
    const h = sessionCommands();
    const session = { id: 's', collaboration: 1 };
    h.state.sessions = [];
    h.state.snapshot = {
      session,
      messages: []
    } as unknown as DiagnosisCommandState['snapshot'];
    h.setDiagnosisCollaboration.mockResolvedValue({
      ...session,
      collaboration: 4
    });
    const saving = h.commands.setCollaboration(4);
    const id = where === 'other' ? 'b' : 's';
    h.state.selectedSessionID = id;
    h.state.snapshot = {
      session: { id, collaboration: 2 },
      messages: [{ id: 'new' }]
    } as unknown as DiagnosisCommandState['snapshot'];
    await saving;
    expect(h.state.snapshot?.messages).toEqual([{ id: 'new' }]);
    expect(h.state.snapshot?.session).toEqual({
      id,
      collaboration: where === 'other' ? 2 : 4
    });
  }
);
const original = {
  id: 'old',
  session_id: 's',
  role: 'user' as const,
  created_at: '',
  content: '日志',
  links: ['https://example.org'],
  attachments: [{ name: 'a.log', content: 'error' }],
  skill_id: 'db',
  expert_id: 'e',
  skill_version_id: 'old-version'
};
it('round trips edited queue metadata without pinning a version', async () => {
  const h = sessionCommands();
  h.commands.beginQueuedMessageEdit(original);
  expect(h.state.attachments).toEqual(original.attachments);
  h.state.skillID = 'new';
  await h.commands.submitDiagnosisMessage('更新', h.clear);
  const body = h.updateDiagnosisQueuedMessage.mock.calls[0][2];
  expect(body).toMatchObject({
    content: '更新',
    links: original.links,
    attachments: original.attachments,
    skill_id: 'new',
    expert_id: 'e'
  });
  expect(body).not.toHaveProperty('skill_version_id');
});
it('resubmits the original extras and capability IDs on history edit', async () => {
  const h = sessionCommands();
  h.state.snapshot = {
    session: { id: 's', status: 'succeeded' },
    messages: [original],
    runs: []
  } as unknown as DiagnosisCommandState['snapshot'];
  h.commands.beginDiagnosisEdit(original);
  h.state.editDraft = '改写';
  await h.commands.saveDiagnosisEdit();
  expect(h.confirm).not.toHaveBeenCalled();
  const body = h.askDiagnosis.mock.calls[0][1];
  expect(body).toMatchObject({
    content: '改写',
    replace_message_id: 'old',
    links: original.links,
    attachments: original.attachments,
    skill_id: 'db',
    expert_id: 'e'
  });
  expect(body).not.toHaveProperty('skill_version_id');
});
