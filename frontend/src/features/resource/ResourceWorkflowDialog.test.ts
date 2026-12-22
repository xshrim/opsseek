import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import { api, type Resource } from '../../lib/api';
import ResourceWorkflowDialog from './ResourceWorkflowDialog.svelte';
import * as repository from './repositoryWorkflow';

let component: ReturnType<typeof mount> | undefined;
const scope = { id: 'scope', name: 'team', type: 'team' };
const resource: Resource = {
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
const onUploaded = vi.fn();
function open(category: string, form: string, existing?: Resource) {
  component = mount(ResourceWorkflowDialog, {
    target: document.body,
    props: {
      initial: { category, form, scopeId: 'scope', resource: existing },
      resources: existing ? [existing] : [],
      schemas: [],
      workflowOnly: true,
      resourceCreateScopeOptions: [scope],
      resourceUpdateScopeOptions: [scope],
      scopeName: () => scope.name,
      scopeType: () => scope.type,
      onSaved,
      onUploaded,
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
it('previews an existing bundle, preserves it across steps and updates once', async () => {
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
  click();
  await vi.waitFor(() =>
    expect(document.body.textContent).toContain('README.md')
  );
  click();
  expect(document.body.textContent).toContain('local');
  click('.modal-dialog-actions button:nth-child(2)');
  expect(document.body.textContent).toContain('README.md');
  click();
  click();
  await vi.waitFor(() => expect(onSaved).toHaveBeenCalledOnce());
  expect(fetchMock).toHaveBeenCalledOnce();
  expect(update).toHaveBeenCalledWith(
    'repo',
    expect.objectContaining({
      config: expect.objectContaining({
        endpoint: 'repo [main·pinned]',
        storage_key: 'key'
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
  click();
  const field = document.querySelector('input[type=file]');
  if (!field) throw Error('missing file');
  Object.defineProperty(field, 'files', {
    value: [new File(['data'], 'demo.bundle')]
  });
  field.dispatchEvent(new Event('change'));
  flushSync();
  click('.upload-button');
  const signal = pending.mock.calls[0][4];
  expect(signal.aborted).toBe(false);
  if (!component) throw new Error('missing dialog');
  await unmount(component);
  component = undefined;
  expect(signal.aborted).toBe(true);
  finish({
    resource,
    branch: 'main',
    commitID: 'abc',
    storageKey: 'key',
    storageBackend: 'local',
    preview: {}
  });
  await upload;
  expect(onUploaded).not.toHaveBeenCalled();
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
  click();
  input('.git-url-field input', 'https://example.org/team/repo');
  await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledOnce());
  expect(JSON.parse(String(fetchMock.mock.calls[0][1].body)).url).toBe(
    'https://example.org/team/repo'
  );
  click('.repository-preview-button');
  await vi.waitFor(() =>
    expect(document.body.textContent).toContain('README.md')
  );
  const review = document.querySelector<HTMLButtonElement>(
    '.resource-add-steps button:nth-child(3)'
  );
  expect(review?.disabled).toBe(false);
  input('input[autocomplete="username"]', 'new');
  expect(review?.disabled).toBe(true);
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
it('edits the active database draft and keeps it when going back', () => {
  open('MySQL', 'Direct', {
    ...resource,
    kind: 'MySQL',
    form: 'Direct',
    credential_configured: true,
    config: { host: 'db', database: 'app' }
  });
  click();
  const db = document.querySelector<HTMLInputElement>(
    '.resource-add-content input'
  );
  expect(db?.value).toBe('db');
  input('.resource-add-content input', 'new-db');
  click('.resource-add-steps button:first-child');
  click();
  expect(
    document.querySelector<HTMLInputElement>('.resource-add-content input')
      ?.value
  ).toBe('new-db');
});

it('returns to the incomplete parent configuration when nested MCP creation is cancelled', async () => {
  open('Host', 'Agent');
  input('.resource-basic-name input', 'host');
  click();
  click('.agent-advanced-link');
  input('input[aria-label="目标主机"]', 'demo.local');
  click('[aria-label="关联 MCP"]');
  await vi.waitFor(() =>
    expect(document.body.textContent).toContain('新增 MCP')
  );
  click('.dropdown-select-option:last-child');
  expect(document.body.textContent).toContain('基础配置');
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
      scopeName: (id: string) => id,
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
  expect(readonly.textContent).toContain('可查看');
  expect(managed.textContent).toContain('可管理');
  expect(
    readonly.querySelectorAll('.resource-row-actions button:disabled')
  ).toHaveLength(3);
  expect(
    managed.querySelectorAll('.resource-row-actions button:enabled')
  ).toHaveLength(3);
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

it('completes an application workflow once without mounting or querying the resource catalog', async () => {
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
  vi.spyOn(api, 'testDraftConnection').mockResolvedValue({
    status: 'succeeded',
    message: 'ok',
    latency_ms: 1
  });
  const saved = {
    ...resource,
    id: 'new',
    kind: 'Host',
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
  click();
  click();
  click();
  await vi.waitFor(() =>
    expect(complete).toHaveBeenCalledWith('request', saved)
  );
  expect(create).toHaveBeenCalledOnce();
  expect(create).toHaveBeenCalledWith(
    expect.objectContaining({
      kind: 'Host',
      scope_id: 'scope',
      status: 'active'
    })
  );
  expect(check).toHaveBeenCalledOnce();
  expect(list).not.toHaveBeenCalled();
});

it('uses the upload result for the preview and saves the same resource without creating a duplicate', async () => {
  const upload = vi.spyOn(repository, 'uploadBundle').mockResolvedValue({
    resource,
    branch: 'main',
    commitID: 'commit',
    storageKey: 'key',
    storageBackend: 'local',
    preview: { entries: [{ path: 'uploaded.txt', type: 'file' }] }
  });
  const update = vi.spyOn(api, 'updateResource').mockResolvedValue(resource);
  const create = vi.spyOn(api, 'createResource');
  open('Repository', 'Bundle');
  input('.resource-basic-name input', 'bundle');
  click();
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
  expect(onUploaded).toHaveBeenCalledOnce();
  expect(update).not.toHaveBeenCalled();
  click();
  click();
  await vi.waitFor(() => expect(onSaved).toHaveBeenCalledOnce());
  expect(create).not.toHaveBeenCalled();
  expect(update).toHaveBeenCalledWith(
    'repo',
    expect.objectContaining({
      config: expect.objectContaining({ endpoint: 'repo [main·commit]' })
    })
  );
});
