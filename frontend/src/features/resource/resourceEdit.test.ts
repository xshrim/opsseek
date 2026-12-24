import { afterEach, describe, expect, it, vi } from 'vitest';
import * as apiModule from '../../lib/api';
import { api } from '../../lib/api';
import * as edit from './resourceEdit';
import {
  checkElasticsearch,
  checkKafka,
  checkMySQL,
  checkRedis,
  runDraftCheck
} from './draftConnection';
import {
  createElasticsearchState,
  createKafkaState,
  createRepositoryState
} from './resourceDrafts';
import { repositoryBody, uploadBundle } from './repositoryWorkflow';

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
  it('stages only the Bundle file before save', async () => {
    const upload = vi
      .spyOn(apiModule, 'uploadWithProgressEvents')
      .mockResolvedValue({
        id: 'draft',
        preview: { entries: [] }
      });
    const file = new File(['bundle'], 'opsseek.bundle');

    await uploadBundle(file, '', () => {}, new AbortController().signal);

    const form = upload.mock.calls[0][1];
    expect([...form.keys()]).toEqual(['bundle']);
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
  it('tests the current Elasticsearch draft and enables TLS fields only for HTTPS', async () => {
    const draft = createElasticsearchState();
    draft.editingResourceId = 'r1';
    draft.url = 'https://search.example.test:9200';
    draft.username = 'operator';
    draft.password = 'secret';
    draft.caBase64 = 'Y2E=';
    draft.certBase64 = 'Y2VydA==';
    draft.keyBase64 = 'a2V5';
    draft.skipTLSVerify = true;
    const direct = vi.spyOn(api, 'testDraftConnection').mockResolvedValue(ok);

    await checkElasticsearch(draft);

    expect(direct).toHaveBeenCalledWith('elasticsearch', {
      url: 'https://search.example.test:9200',
      timeout_seconds: 10,
      tls_insecure: true,
      username: 'operator',
      password: 'secret',
      tls_ca: 'Y2E=',
      tls_cert: 'Y2VydA==',
      tls_key: 'a2V5'
    });

    direct.mockClear();
    draft.url = 'http://search.example.test:9200';
    await checkElasticsearch(draft);
    expect(direct).toHaveBeenCalledWith('elasticsearch', {
      url: 'http://search.example.test:9200',
      timeout_seconds: 10,
      username: 'operator',
      password: 'secret'
    });
  });
  it('tests the current Kafka draft with whitespace-separated brokers and TLS fields', async () => {
    const draft = createKafkaState();
    draft.brokers = 'kafka-1:9092 kafka-2:9092, kafka-3:9092';
    draft.tlsServerName = 'kafka.example.test';
    draft.caBase64 = 'Y2E=';
    draft.username = 'operator';
    draft.password = 'secret';
    draft.skipTLSVerify = true;
    const direct = vi.spyOn(api, 'testDraftConnection').mockResolvedValue(ok);

    await checkKafka(draft);

    expect(direct).toHaveBeenCalledWith('kafka', {
      brokers: ['kafka-1:9092', 'kafka-2:9092', 'kafka-3:9092'],
      tls_server_name: 'kafka.example.test',
      tls_insecure: true,
      timeout_seconds: 10,
      username: 'operator',
      password: 'secret',
      tls_ca: 'Y2E=',
      tls_cert: '',
      tls_key: ''
    });
  });
  it('presents check results and transport failures consistently', async () => {
    expect(
      await runDraftCheck(
        async () => ok,
        () => ''
      )
    ).toMatchObject({ latency: 23, error: '' });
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
});
