import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import * as client from '../../lib/api';
import { api, type Resource } from '../../lib/api';
import ResourceWorkflowDialog from './ResourceWorkflowDialog.svelte';
import * as repository from './repositoryWorkflow';

let component: ReturnType<typeof mount> | undefined;
const scope = { id: 'scope', name: 'team', type: 'team' };
const resource: Resource = {
  connection_test: true,
  id: 'repo',
  kind: 'Repository',
  form: 'Bundle',
  scope_id: 'scope',
  status: 'active',
  name: 'repo',
  config: { storage_key: 'key', storage_backend: 'local' },
  labels: {},
  schema_version: 1,
  created_at: '',
  updated_at: ''
};
const onSaved = vi.fn();
function open(
  category: string,
  form: string,
  existing?: Resource,
  schemas: client.ResourceSchema[] = []
) {
  component = mount(ResourceWorkflowDialog, {
    target: document.body,
    props: {
      initial: { category, form, scopeId: 'scope', resource: existing },
      resources: existing ? [existing] : [],
      schemas,
      workflowOnly: true,
      resourceCreateScopeOptions: [scope],
      resourceUpdateScopeOptions: [scope],
      onSaved,
      onCancel: vi.fn(),
      onNotice: vi.fn(),
      onError: vi.fn()
    }
  });
  flushSync();
}
function click(selector = '.modal-dialog-actions .primary') {
  const button = document.querySelector<HTMLButtonElement>(selector);
  if (!button || button.disabled)
    throw Error(
      'Missing or disabled ' + selector + ' ' + document.body.textContent
    );
  button.click();
  flushSync();
}
function input(selector: string, value: string) {
  const field = document.querySelector<HTMLInputElement>(selector);
  if (!field) throw Error('Missing ' + selector);
  field.value = value;
  field.dispatchEvent(new Event('input', { bubbles: true }));
  flushSync();
}
beforeEach(() => {
  Object.defineProperty(HTMLDialogElement.prototype, 'showModal', {
    configurable: true,
    value: vi.fn()
  });
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      disconnect() {}
      unobserve() {}
    }
  );
});
afterEach(async () => {
  if (component) await unmount(component);
  component = undefined;
  document.body.innerHTML = '';
  vi.restoreAllMocks();
  vi.clearAllMocks();
  vi.unstubAllGlobals();
});
const knowledgeSchema: client.ResourceSchema = {
  id: 'kb',
  kind: 'KnowledgeBase',
  name: '知识库',
  version: 2,
  status: 'active',
  icon: '',
  description: '',
  schema: {
    properties: {
      source_type: { type: 'string' },
      embedding_model: { type: 'string' },
      embedding_provider_id: { type: 'string' },
      documents: { type: 'array', items: { type: 'object' } },
      base_url: { type: 'string' },
      dataset_id: { type: 'string' },
      api_key: { type: 'string', sensitive: true },
      search_method: { enum: ['hybrid_search', 'semantic_search'] },
      score_threshold: { type: 'number' },
      score_threshold_enabled: { type: 'boolean' },
      top_k: { type: 'integer' }
    }
  }
};
const artifactSchema: client.ResourceSchema = {
  id: 'artifact',
  kind: 'Artifact',
  name: '制品仓库',
  version: 1,
  status: 'active',
  icon: '',
  description: '',
  schema: {
    required: ['url', 'provider', 'namespace'],
    properties: {
      url: { type: 'string', title: '仓库地址' },
      provider: {
        type: 'string',
        title: '仓库类型',
        enum: ['oci', 'harbor', 'docker', 'maven', 'npm', 'generic']
      },
      namespace: { type: 'string', title: '命名空间' },
      token: { type: 'string', title: 'Access Token', sensitive: true },
      tls_insecure: { type: 'boolean', title: '跳过 TLS 校验' }
    }
  }
};

it('submits only the selected knowledge source and separates the Dify key', async () => {
  const create = vi.spyOn(api, 'createResource').mockResolvedValue(resource);
  open('KnowledgeBase', 'Direct', undefined, [knowledgeSchema]);
  expect(document.body.textContent).toContain('知识库配置');
  expect(document.body.textContent).not.toContain('SCHEMA FIELDS');
  input('.resource-basic-name input', 'docs');
  input('.embedding input', 'demo-model');
  click('.resource-config-mode button:last-child');
  expect(document.querySelectorAll('.dataset .required-mark')).toHaveLength(3);
  expect(document.body.textContent).toContain('服务地址');
  expect(document.body.textContent).toContain('数据集 ID');
  expect(document.body.textContent).toContain('数据集 API Key');
  const retrievalText = document.querySelector('.retrieval')?.textContent ?? '';
  expect(retrievalText.indexOf('检索方式')).toBeLessThan(
    retrievalText.indexOf('返回片段数')
  );
  expect(retrievalText.indexOf('返回片段数')).toBeLessThan(
    retrievalText.indexOf('相关度阈值')
  );
  input(
    '.dataset input[placeholder="https://api.dify.ai/v1"]',
    'https://example.org/v1'
  );
  input('.dataset input[placeholder="数据集 ID"]', 'dataset');
  input('.dataset input[type=password]', 'secret');
  input('.retrieval input[min="0"]', '0.75');
  click('.retrieval [role=switch]');
  input('.retrieval input[min="1"]', '7');
  click();
  await vi.waitFor(() => expect(create).toHaveBeenCalledOnce());
  expect(create).toHaveBeenCalledWith(
    expect.objectContaining({
      config: {
        source_type: 'dify',
        base_url: 'https://example.org/v1',
        dataset_id: 'dataset',
        score_threshold: 0.75,
        score_threshold_enabled: true,
        top_k: 7
      },
      credential: expect.objectContaining({
        secret: JSON.stringify({ api_key: 'secret' })
      })
    })
  );
});

it('keeps existing Dify credentials when changing only the retrieval count', async () => {
  const update = vi.spyOn(api, 'updateResource').mockResolvedValue(resource);
  open(
    'KnowledgeBase',
    'Direct',
    {
      ...resource,
      kind: 'KnowledgeBase',
      form: 'Direct',
      credential_configured: true,
      config: {
        source_type: 'dify',
        dataset_id: 'dataset',
        base_url: 'https://example.org/v1',
        top_k: 6
      }
    },
    [knowledgeSchema]
  );
  expect(document.body.textContent).not.toContain('SCHEMA FIELDS');
  input('.retrieval input[min="1"]', '10');
  click();
  await vi.waitFor(() =>
    expect(update).toHaveBeenCalledWith(resource.id, { config: { top_k: 10 } })
  );
});

it('shows draft errors and latency beside the test action and clears stale results', async () => {
  const reason = 'dial tcp 10.0.0.2:6379: connection refused';
  vi.spyOn(api, 'testDraftConnection')
    .mockResolvedValueOnce({ status: 'failed', message: reason, latency_ms: 8 })
    .mockResolvedValueOnce({
      status: 'succeeded',
      message: 'ok',
      latency_ms: 1500
    });
  open('Redis', 'Direct');
  const host = 'input[placeholder="例如 cache.example.com"]';
  const action = '.resource-section-heading button.primary';
  const output = document.querySelector('.resource-section-heading output')!;
  input(host, 'cache.example.com');
  click(action);
  expect(document.querySelector<HTMLButtonElement>(action)?.disabled).toBe(
    true
  );
  await vi.waitFor(() => expect(output.textContent).toBe(reason));
  expect(output.classList.contains('failed')).toBe(true);
  expect(output.getAttribute('data-tooltip')).toBe(reason);
  input(host, 'cache.example.org');
  expect(output.textContent).toBe('');
  click(action);
  await vi.waitFor(() => expect(output.textContent).toBe('连接正常 · 1.5s'));
  expect(output.classList.contains('failed')).toBe(false);
  expect(onSaved).not.toHaveBeenCalled();
});

it('previews an existing bundle, preserves it on the same page and updates once', async () => {
  const fetchMock = vi.fn(async () => ({
    ok: true,
    json: async () => ({
      default_branch: 'main',
      commit_id: 'pinned',
      entries: [{ path: 'README.md', type: 'file' }]
    })
  }));
  vi.stubGlobal('fetch', fetchMock);
  const update = vi.spyOn(api, 'updateResource').mockResolvedValue(resource);
  open('Repository', 'Bundle', resource);
  const check = vi
    .spyOn(api, 'testResourceDraft')
    .mockResolvedValue({ status: 'succeeded', message: 'ok', latency_ms: 12 });
  await vi.waitFor(() =>
    expect(document.body.textContent).toContain('README.md')
  );

  click('.resource-section-heading .primary');
  await vi.waitFor(() =>
    expect(check).toHaveBeenCalledWith(
      'Repository',
      'repo',
      expect.objectContaining({
        form: 'Bundle',
        config: { default_branch: 'main' }
      })
    )
  );
  expect(onSaved).not.toHaveBeenCalled();
  click();
  await vi.waitFor(() => expect(onSaved).toHaveBeenCalledOnce());
  expect(fetchMock).toHaveBeenCalledOnce();
  expect(update).toHaveBeenCalledWith(
    'repo',
    expect.objectContaining({
      config: expect.objectContaining({
        endpoint: 'repo [main·pinned]'
      })
    })
  );
});
it('aborts an outstanding bundle upload and ignores a late response after unmount', async () => {
  type Upload = Awaited<ReturnType<typeof repository.uploadBundle>>;
  let finish: (result: Upload) => void = () => {};
  const upload = new Promise<Upload>((resolve) => {
    finish = resolve;
  });
  const pending = vi.spyOn(repository, 'uploadBundle').mockReturnValue(upload);
  open('Repository', 'Bundle');
  input('.resource-basic-name input', 'demo');
  const field = document.querySelector('input[type=file]');
  if (!field) throw Error('missing file');
  Object.defineProperty(field, 'files', {
    value: [new File(['data'], 'demo.bundle')]
  });
  field.dispatchEvent(new Event('change'));
  flushSync();
  click('.upload-button');
  const signal = pending.mock.calls[0][3];
  expect(signal.aborted).toBe(false);
  if (!component) throw new Error('missing dialog');
  await unmount(component);
  component = undefined;
  expect(signal.aborted).toBe(true);
  finish({ id: 'draft', preview: {} });
  await upload;
  expect(onSaved).not.toHaveBeenCalled();
});
it('uses the current Git URL and invalidates the preview after credentials change', async () => {
  const fetchMock = vi.fn(async (url: string, _options: RequestInit) => ({
    ok: true,
    json: async () =>
      url.toString().includes('revisions')
        ? [{ branch: 'main', is_default: true, commits: ['abc'] }]
        : {
            default_branch: 'main',
            commit_id: 'abc',
            entries: [{ path: 'README.md', type: 'file' }]
          }
  }));
  vi.stubGlobal('fetch', fetchMock);
  open('Repository', 'Git');
  input('.resource-basic-name input', 'git');
  input('.git-url-field input', 'https://example.org/team/repo');
  await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledOnce());
  expect(JSON.parse(String(fetchMock.mock.calls[0][1].body)).url).toBe(
    'https://example.org/team/repo'
  );
  click('.repository-preview-button');
  await vi.waitFor(() =>
    expect(document.body.textContent).toContain('README.md')
  );
  input('input[autocomplete="username"]', 'new');
  expect(document.body.textContent).not.toContain('README.md');
});
it('selects the first form after choosing a resource category', () => {
  open('', '');
  click('[aria-label="资源类型"]');
  const mysqlOption = Array.from(
    document.querySelectorAll<HTMLButtonElement>('.dropdown-select-option')
  ).find((option) => option.textContent?.trim() === 'MySQL');
  expect(mysqlOption).toBeDefined();
  mysqlOption?.click();
  flushSync();
  expect(
    document.querySelector('[aria-label="资源形态"]')?.textContent
  ).toContain('Direct');
});

it('rebuilds configuration fields when switching from Git to KnowledgeBase', () => {
  open('Repository', 'Git', undefined, [knowledgeSchema]);
  click('[aria-label="资源类型"]');
  const knowledgeOption = Array.from(
    document.querySelectorAll<HTMLButtonElement>('.dropdown-select-option')
  ).find((option) => option.textContent?.trim() === 'KnowledgeBase');
  expect(knowledgeOption).toBeDefined();
  knowledgeOption?.click();
  flushSync();
  expect(document.body.textContent).toContain('知识库配置');
  expect(document.body.textContent).not.toContain('SCHEMA FIELDS');
  expect(document.querySelector('.knowledge-fields')).not.toBeNull();
});

it('renders Artifact fields in two rows and enables TLS only for HTTPS', async () => {
  const create = vi.spyOn(api, 'createResource').mockResolvedValue(resource);
  open('Artifact', 'Direct', undefined, [artifactSchema]);
  expect(document.body.textContent).not.toContain('SCHEMA FIELDS');
  expect(document.body.textContent).toContain('仓库地址');
  expect(document.body.textContent).toContain('Access Token');
  expect(
    document.querySelectorAll('.artifact-form-grid .required-mark')
  ).toHaveLength(3);
  const tls = document.querySelector<HTMLFieldSetElement>(
    '.artifact-tls-fields fieldset'
  );
  expect(tls?.disabled).toBe(true);

  input('.resource-basic-name input', 'packages');
  input(
    '.artifact-form-grid input[type="text"]',
    'https://registry.example.com'
  );
  click('[aria-label="仓库类型"]');
  const dockerOption = Array.from(
    document.querySelectorAll<HTMLButtonElement>('.dropdown-select-option')
  ).find((option) => option.textContent?.trim() === 'Docker');
  expect(dockerOption).toBeDefined();
  dockerOption?.click();
  flushSync();
  input('.artifact-form-grid input[placeholder="例如 team/project"]', 'team');
  input('.artifact-form-grid input[aria-label="Access Token"]', 'token');
  expect(tls?.disabled).toBe(false);
  click();
  await vi.waitFor(() => expect(create).toHaveBeenCalledOnce());
  expect(create).toHaveBeenCalledWith(
    expect.objectContaining({
      config: {
        url: 'https://registry.example.com',
        provider: 'docker',
        namespace: 'team',
        tls_insecure: false
      },
      credential: expect.objectContaining({
        secret: JSON.stringify({ token: 'token' })
      })
    })
  );
});

it('uses the Kubernetes endpoint field names and keeps Kubeconfig controls grouped', () => {
  open('Kubernetes', 'Direct');
  expect(document.body.textContent).toContain('Kubeconfig 配置');
  expect(document.querySelector('.kubernetes-kubeconfig-field')).not.toBeNull();
  expect(
    document.querySelectorAll('.kubernetes-kubeconfig-field > *')
  ).toHaveLength(2);
  expect(
    document.querySelector(
      '.kubernetes-kubeconfig-field .form-field-heading .docker-file-import'
    )
  ).not.toBeNull();

  const endpoint = document.querySelector<HTMLButtonElement>(
    '.resource-config-mode button:last-child'
  );
  endpoint?.click();
  flushSync();
  expect(document.body.textContent).toContain('API Server 地址');
  expect(document.body.textContent).toContain('Bearer Token（可选）');
  expect(document.body.textContent).not.toContain('API Server URL');
});

it('edits the active database draft and keeps it across metadata changes', () => {
  open('MySQL', 'Direct', {
    ...resource,
    kind: 'MySQL',
    form: 'Direct',
    credential_configured: true,
    config: { host: 'db', database: 'app' }
  });
  const db = document.querySelector<HTMLInputElement>(
    '.resource-configuration input'
  );
  expect(db?.value).toBe('db');
  input('.resource-configuration input', 'new-db');
  input('.resource-basic-name input', 'changed');
  expect(
    document.querySelector<HTMLInputElement>('.resource-configuration input')
      ?.value
  ).toBe('new-db');
});

it.each([
  ['Docker', '.docker-daemon-fields'],
  ['Kubernetes', '.resource-config-mode'],
  ['MySQL', '.sql-connection-fields'],
  ['PostgreSQL', '.sql-connection-fields'],
  ['Kafka', '.docker-form-grid']
])('keeps %s advanced settings below the MCP selector', (kind, selector) => {
  open(kind, 'Agent');
  const row = document.querySelector('.agent-connection-row')!;
  const toggle = row.querySelector('.agent-advanced-link')!;
  expect(document.querySelector(selector)).toBeNull();
  expect(document.body.textContent).not.toContain('没有可用的 MCP');
  click('.agent-advanced-link');
  expect(toggle.textContent?.trim()).toBe('高级选项');
  expect(toggle.getAttribute('aria-expanded')).toBe('true');
  expect(
    row.compareDocumentPosition(document.querySelector(selector)!) &
      Node.DOCUMENT_POSITION_FOLLOWING
  ).toBeTruthy();
  click('.agent-advanced-link');
  expect(document.querySelector(selector)).toBeNull();
});

it('links a newly created MCP on return to an existing Agent resource', async () => {
  const redis = {
    ...resource,
    kind: 'Redis',
    form: 'Agent',
    config: {},
    agent_ref: 'previous'
  };
  const mcp = {
    ...resource,
    id: 'new-mcp',
    name: 'new server',
    kind: 'MCP',
    form: 'StreamHTTP',
    config: { url: 'https://example.com/mcp' }
  };
  const create = vi.spyOn(api, 'createResource').mockResolvedValue(mcp);
  const update = vi.spyOn(api, 'updateResource').mockResolvedValue(redis);
  open('Redis', 'Agent', redis);
  input('.resource-basic-name input', 'updated');
  click('[aria-label="关联 MCP"]');
  expect(document.querySelector('.add-mcp svg')).not.toBeNull();
  click('.add-mcp');
  input('.resource-basic-name input', mcp.name);
  input('.mcp-resource-form input[type="text"]', mcp.config.url);
  click();
  await vi.waitFor(() => expect(onSaved).toHaveBeenCalledWith(mcp, true, true));
  expect(create).toHaveBeenCalledOnce();
  expect(update).not.toHaveBeenCalled();
  click();
  await vi.waitFor(() =>
    expect(update).toHaveBeenCalledWith(
      redis.id,
      expect.objectContaining({ name: 'updated', agent_ref: 'new-mcp' })
    )
  );
});

it('returns to the incomplete parent configuration when nested MCP creation is cancelled', async () => {
  open('Host', 'Agent');
  input('.resource-basic-name input', 'host');
  click('.agent-advanced-link');
  input('input[aria-label="目标主机"]', 'demo.local');
  click('[aria-label="关联 MCP"]');
  await vi.waitFor(() =>
    expect(document.body.textContent).toContain('新增 MCP')
  );
  expect(document.querySelector('.dropdown-select-option')).toBeNull();
  click('.add-mcp');
  expect(document.querySelector('.mcp-resource-form')).not.toBeNull();
  click('.modal-dialog-actions button:first-child');
  expect(
    document.querySelector<HTMLInputElement>('input[aria-label="目标主机"]')
      ?.value
  ).toBe('demo.local');
});

it('allows actions and bulk selection only on authorized inherited resources', async () => {
  const ResourcePage = (await import('./ResourcePage.svelte')).default;
  const scopes = [
    { id: 'platform', type: 'platform', name: 'Platform' },
    { ...scope, parentId: 'platform' },
    { id: 'project', type: 'project', name: 'Project', parentId: scope.id }
  ];
  const items = [
    {
      ...resource,
      id: 'shared',
      scope_id: 'platform',
      name: 'shared',
      permissions: ['resource:read']
    },
    {
      ...resource,
      permissions: [
        'resource:read',
        'resource:use',
        'resource:update',
        'resource:delete'
      ]
    }
  ];
  const list = vi
    .spyOn(api, 'resources')
    .mockResolvedValue({ items, total: 2, has_more: false, next: null });
  component = mount(ResourcePage, {
    target: document.body,
    props: {
      selectedScopeId: 'project',
      resources: items,
      scopeType: (id: string) => scopes.find((s) => s.id === id)?.type ?? '',
      scopeName: (id: string) => scopes.find((s) => s.id === id)?.name ?? id,
      resourceIcon: () => '',
      formatDate: () => ''
    }
  });
  flushSync();
  await vi.waitFor(() =>
    expect(document.querySelectorAll('.resource-catalog-row')).toHaveLength(2)
  );
  expect(list).toHaveBeenCalledWith('project', 1, expect.any(Number), {
    kind: '',
    form: '',
    query: '',
    search: {}
  });
  const [readonly, managed] = document.querySelectorAll(
    '.resource-catalog-row'
  );
  expect(readonly.querySelector('.scope-level-cell small')?.textContent).toBe(
    'Platform'
  );
  expect(managed.querySelector('.scope-level-cell small')?.textContent).toBe(
    scope.name
  );
  expect(
    readonly.querySelectorAll('.resource-row-actions button:disabled')
  ).toHaveLength(2);
  expect(
    managed.querySelectorAll('.resource-row-actions button:enabled')
  ).toHaveLength(2);
  expect(readonly.querySelector('input[type=checkbox]:disabled')).toBeTruthy();
  click('thead input[type=checkbox]');
  expect(readonly.querySelector('input:checked')).toBeNull();
  expect(managed.querySelector('input:checked')).toBeTruthy();
  expect(
    [
      ...document.querySelectorAll('.resource-catalog-row .connection-test')
    ].map((el) => el.getAttribute('aria-disabled'))
  ).toEqual(['true', 'false']);
});

it.each([
  ['创建', 'active', 1],
  ['暂存', 'disabled', 0]
] as const)(
  '%s stores an %s resource and runs %i saved connection checks',
  async (action, status, count) => {
    const ResourcePage = (await import('./ResourcePage.svelte')).default;
    const list = vi.spyOn(api, 'resources');
    const check = vi.spyOn(api, 'testResourceConnection').mockResolvedValue({
      id: 'check',
      resource_id: 'new',
      status: 'succeeded',
      message: 'ok',
      latency_ms: 1,
      capabilities: [],
      checked_at: ''
    });
    const draftCheck = vi.spyOn(api, 'testDraftConnection').mockResolvedValue({
      status: 'succeeded',
      message: 'ok',
      latency_ms: 1
    });
    const saved = {
      ...resource,
      id: 'new',
      kind: 'Host',
      status,
      form: 'Direct',
      config: {}
    };
    const create = vi.spyOn(api, 'createResource').mockResolvedValue(saved);
    const complete = vi.fn();
    component = mount(ResourcePage, {
      target: document.body,
      props: {
        workflowOnly: true,
        workflowRequest: { id: 'request', kind: 'Host', scopeId: 'scope' },
        resourceCreateScopeOptions: [scope],
        scopeType: () => scope.type,
        scopeName: () => scope.name,
        resourceIcon: () => '',
        formatDate: () => '',
        onWorkflowComplete: complete
      }
    });
    flushSync();
    expect(document.querySelector('.resource-catalog-panel')).toBeNull();
    input('.resource-basic-name input', 'demo');
    click(
      action === '暂存'
        ? '.modal-dialog-actions .secondary:nth-child(2)'
        : '.modal-dialog-actions .primary'
    );
    await vi.waitFor(() =>
      expect(complete).toHaveBeenCalledWith('request', saved)
    );
    expect(create).toHaveBeenCalledOnce();
    expect(create).toHaveBeenCalledWith(
      expect.objectContaining({
        kind: 'Host',
        scope_id: 'scope',
        status
      })
    );
    expect(check).toHaveBeenCalledTimes(count);
    expect(draftCheck).not.toHaveBeenCalled();
    expect(list).not.toHaveBeenCalled();
  }
);

it('tests Git access before preview without requiring a selected commit', async () => {
  const check = vi
    .spyOn(api, 'testResourceDraft')
    .mockResolvedValue({ status: 'succeeded', message: 'ok', latency_ms: 15 });
  open('Repository', 'Git');
  input('.git-url-field input', 'https://example.org/repo');
  click('.resource-section-heading .primary');
  await vi.waitFor(() =>
    expect(document.body.textContent).toContain('连接正常 · 15ms')
  );
  expect(check).toHaveBeenCalledWith(
    'Repository',
    '',
    expect.objectContaining({
      form: 'Git',
      scope_id: 'scope',
      config: expect.objectContaining({ url: 'https://example.org/repo' })
    })
  );
  input('.git-url-field input', 'https://example.org/other');
  expect(document.body.textContent).not.toContain('连接正常');
});
it('checks local embedding configuration without sending or requiring documents', async () => {
  const check = vi
    .spyOn(api, 'testResourceDraft')
    .mockResolvedValue({ status: 'succeeded', message: 'ok', latency_ms: 12 });
  open('KnowledgeBase', 'Direct', undefined, [knowledgeSchema]);
  input('.embedding input', 'model');
  input('.embedding label:last-child input', 'provider');
  click('.resource-section-heading .primary');
  await vi.waitFor(() =>
    expect(document.body.textContent).toContain('连接正常 · 12ms')
  );
  expect(check.mock.calls[0][2].config).not.toHaveProperty('documents');
  input('.embedding input', 'other');
  expect(document.body.textContent).not.toContain('连接正常');
});
it('reports a missing Bundle instead of disabling the test button', () => {
  open('Repository', 'Bundle');
  click('.resource-section-heading .primary');
  expect(document.body.textContent).toContain('请先上传 Bundle 文件');
});

it('uses the upload result for the preview and saves the same resource without creating a duplicate', async () => {
  const upload = vi.spyOn(repository, 'uploadBundle').mockResolvedValue({
    id: 'draft',
    preview: {
      default_branch: 'main',
      commit_id: 'commit',
      entries: [{ path: 'uploaded.txt', type: 'file' }]
    }
  });
  const update = vi.spyOn(api, 'updateResource').mockResolvedValue(resource);
  const publish = vi.spyOn(client, 'request').mockResolvedValue({
    resource: { ...resource, name: 'bundle' },
    upload: {
      storage_key: 'key',
      storage_backend: 'local',
      default_branch: 'main',
      commit_id: 'commit'
    }
  });
  const create = vi.spyOn(api, 'createResource');
  open('Repository', 'Bundle');
  input('.resource-basic-name input', 'bundle');
  const field = document.querySelector('input[type=file]');
  if (!field) throw Error('missing file');
  Object.defineProperty(field, 'files', {
    value: [new File(['data'], 'demo.bundle')]
  });
  field.dispatchEvent(new Event('change'));
  flushSync();
  click('.upload-button');
  await vi.waitFor(() =>
    expect(document.body.textContent).toContain('uploaded.txt')
  );
  expect(upload).toHaveBeenCalledOnce();
  const check = vi
    .spyOn(api, 'testResourceDraft')
    .mockResolvedValue({ status: 'succeeded', message: 'ok', latency_ms: 12 });
  click('.resource-section-heading .primary');
  await vi.waitFor(() =>
    expect(check).toHaveBeenCalledWith(
      'Repository',
      '',
      expect.objectContaining({
        form: 'Bundle',
        draft_id: 'draft',
        config: { default_branch: 'main' }
      })
    )
  );
  expect(publish).not.toHaveBeenCalled();
  expect(update).not.toHaveBeenCalled();
  click();
  await vi.waitFor(() => expect(onSaved).toHaveBeenCalledOnce());
  expect(create).not.toHaveBeenCalled();
  expect(publish).toHaveBeenCalledOnce();
  expect((publish.mock.calls[0][1]?.body as FormData).get('draft_id')).toBe(
    'draft'
  );
  expect(update).not.toHaveBeenCalled();
});

it('submits only metadata without validating or re-testing saved credentials', async () => {
  const update = vi.spyOn(api, 'updateResource').mockResolvedValue(resource);
  open('MySQL', 'Direct', {
    ...resource,
    kind: 'MySQL',
    form: 'Direct',
    credential_configured: true,
    config: { host: 'db' }
  });
  input('.resource-basic-name input', 'renamed');
  click();
  await vi.waitFor(() =>
    expect(update).toHaveBeenCalledWith('repo', { name: 'renamed' })
  );
});

it.each(['Nginx', 'TongHttpServer'])(
  'shows SSH and replica editors for %s',
  async (kind) => {
    open(kind, 'Direct');
    expect(document.body.textContent).toContain('SSH 主机');
    expect(document.body.textContent).toContain('主配置文件');
    expect(document.body.textContent).not.toContain('配置 JSON');
    if (component) await unmount(component);
    open(kind, 'Agent');
    expect(document.body.textContent).not.toContain('SSH 主机');
    const add = Array.from(document.querySelectorAll('button')).find((btn) =>
      btn.textContent?.includes('添加副本')
    );
    expect(add).toBeDefined();
    add?.click();
    flushSync();
    expect(document.body.textContent).toContain('副本 2 MCP');
  }
);
