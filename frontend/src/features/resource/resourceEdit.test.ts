import { afterEach, describe, expect, it, vi } from 'vitest';
import * as apiModule from '../../lib/api';
import { api } from '../../lib/api';
import * as edit from './resourceEdit';
import {
  checkMySQL,
  checkRedis,
  runDraftCheck,
  reviewStatus
} from './draftConnection';
import { createRepositoryState } from './resourceDrafts';
import {
  bundleUploadResult,
  repositoryBody,
  uploadBundle
} from './repositoryWorkflow';

const source = {
  id: 'r1',
  form: 'Agent',
  agent_ref: 'mcp-1',
  config: {
    timeout_seconds: 45,
    mode: 'oracle',
    username: 'ignored',
    password: 'never-read'
  }
};
const ok = { status: 'succeeded', message: 'ok', latency_ms: 23 };

afterEach(() => vi.restoreAllMocks());
describe('resource edit', () => {
  it('sends Bundle resource metadata before the file when creating a resource', async () => {
    const upload = vi
      .spyOn(apiModule, 'uploadWithProgressEvents')
      .mockResolvedValue({
        resource: { id: 'resource-1' } as never,
        upload: {
          commit_id: 'commit-1',
          default_branch: 'main',
          storage_key: 'storage-1',
          storage_backend: 'postgres'
        }
      });
    const file = new File(['bundle'], 'opsseek.bundle');

    await uploadBundle(
      file,
      { create: { name: 'repository', form: 'Bundle' } },
      () => {},
      () => {},
      new AbortController().signal
    );

    const form = upload.mock.calls[0][1];
    expect([...form.keys()]).toEqual(['resource', 'bundle']);
    expect(form.get('bundle')).toBe(file);
  });

  it('initializes all connector drafts without reading secrets or carrying the previous result', () => {
    for (const create of Object.values(edit)) {
      const state = create(source);
      expect(state).toMatchObject({
        editingResourceId: 'r1',
        timeoutSeconds: 45,
        accessMode: 'agent',
        mcpResourceId: 'mcp-1',
        draftTest: null,
        configurationAttempted: false
      });
      expect(JSON.stringify(state)).not.toContain('never-read');
      state.draftTest = { busy: true };
      expect(create(source).draftTest).toBeNull();
    }
    expect(edit.editOceanBase(source).mode).toBe('oracle');
  });
  it('checks an agent using the original resource id and no target override', async () => {
    const agent = vi
      .spyOn(api, 'testDraftAgentResourceHealth')
      .mockResolvedValue(ok);
    await checkRedis(edit.editRedis(source), 'TongRDS');
    expect(agent).toHaveBeenCalledWith(
      expect.objectContaining({
        kind: 'TongRDS',
        resource_id: 'r1',
        mcp_resource_id: 'mcp-1',
        config: {}
      })
    );
  });
  it('keeps saved credentials for a database edit and tests replacement credentials directly', async () => {
    const draft = edit.editMySQL({ ...source, form: 'Direct' });
    const saved = vi.fn().mockResolvedValue(ok);
    const direct = vi.spyOn(api, 'testDraftConnection').mockResolvedValue(ok);
    await checkMySQL(draft, saved);
    expect(saved).toHaveBeenCalledWith('r1');
    expect(direct).not.toHaveBeenCalled();
    draft.username = 'operator';
    draft.password = 'replacement';
    await checkMySQL(draft, saved);
    expect(direct).toHaveBeenCalledWith(
      'mysql',
      expect.objectContaining({
        username: 'operator',
        password: 'replacement',
        timeout_seconds: 45
      })
    );
  });
  it('presents check results and transport failures consistently', async () => {
    expect(
      reviewStatus(
        await runDraftCheck(
          async () => ok,
          () => ''
        )
      )
    ).toMatchObject({ testBusy: false, testLatency: 23, testError: '' });
    expect(
      await runDraftCheck(
        async () => {
          throw new Error();
        },
        () => '连接失败'
      )
    ).toEqual({ error: '连接失败' });
  });
});
describe('repository workflow', () => {
  it('rejects missing originals and credentials embedded in a URL', () => {
    const state = createRepositoryState();
    state.url = 'https://user:secret@example.org/team';
    expect(() => repositoryBody(state, 'Git', undefined)).toThrow('凭据');
    state.editingResourceId = 'missing';
    expect(() => repositoryBody(state, 'Git', undefined)).toThrow('原仓库');
  });
  it('omits blank secrets and binds the selected revision', () => {
    const state = createRepositoryState();
    state.url = 'https://example.org/team';
    state.selectedBranch = 'work';
    state.selectedCommit = 'abcd';
    const body = repositoryBody(state, 'Git', undefined);
    expect(body).not.toHaveProperty('credential');
    expect(body.config.endpoint).toBe('https://example.org/team [work·abcd]');
  });
  it('requires storage metadata before reporting an uploaded revision', () => {
    expect(() =>
      bundleUploadResult({ commit_id: 'abc', default_branch: 'main' })
    ).toThrow('存储元数据');
    expect(
      bundleUploadResult({
        commit_id: 'abc',
        default_branch: 'main',
        storage_backend: 'local',
        storage_key: 'key'
      })
    ).toMatchObject({ storageKey: 'key', commitID: 'abc' });
  });
});
