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
  const commands = createDiagnosisCommands({
    session: {
      askDiagnosis,
      updateDiagnosisQueuedMessage,
      followQuestion,
      replaceDiagnosisTargets,
      refresh: vi.fn()
    } as unknown as DiagnosisCommandOptions['session'],
    getState: () => state,
    updateState: (patch) => Object.assign(state, patch),
    runAction: (operation) => operation(),
    refreshDiagnosis: vi.fn(),
    openDiagnosis: vi.fn(),
    scrollToQuestion: vi.fn(),
    confirm: vi.fn(),
    prompt: vi.fn(),
    resetStreamState: vi.fn(),
    onError,
    validateModel: () => validationMessage,
    focusModel
  });
  return {
    commands,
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
    '新内容',
    true
  );
  expect(askDiagnosis).not.toHaveBeenCalled();
  expect(followQuestion).toHaveBeenCalledWith('s', 'queued');
});
