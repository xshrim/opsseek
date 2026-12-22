import { afterEach, expect, it, vi } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import { fromStore, writable } from 'svelte/store';
import RepositoryResourceDetails from './RepositoryResourceDetails.svelte';
import type { Resource } from '../../lib/api';

function repositoryResource(id: string): Resource {
  return {
    id,
    kind: 'Repository',
    form: 'Git',
    scope_id: 'scope',
    schema_version: 1,
    name: id,
    labels: {},
    status: 'active',
    config: {},
    created_at: '',
    updated_at: ''
  };
}

let component: ReturnType<typeof mount> | undefined;
afterEach(async () => {
  if (component) await unmount(component);
  document.body.innerHTML = '';
  vi.unstubAllGlobals();
});

it('shows the concrete backend reason when an existing repository preview fails', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => ({
      ok: false,
      json: async () => ({
        error: { message: 'git clone: authentication failed' }
      })
    }))
  );
  component = mount(RepositoryResourceDetails, {
    target: document.body,
    props: {
      resource: { id: 'repo', kind: 'Repository', form: 'Git' } as Resource
    }
  });
  flushSync();
  await vi.waitFor(() =>
    expect(document.querySelector('.preview-empty')?.textContent).toContain(
      'git clone: authentication failed'
    )
  );
});

it('previews a revision with GET and never persists it, including for read-only users', async () => {
  const first = 'a'.repeat(40),
    second = 'b'.repeat(40);
  const fetchMock = vi.fn(async () => ({
    ok: true,
    json: async () => ({
      default_branch: 'main',
      commit_id: first,
      branches: [
        { branch: 'main', is_default: true, commits: [first, second] }
      ],
      entries: [{ path: 'README.md', type: 'file', size: 12 }]
    })
  }));
  vi.stubGlobal('fetch', fetchMock);
  const resource = {
    id: 'repo',
    kind: 'Repository',
    scope_id: 'scope',
    schema_version: 1,
    name: 'Repository',
    labels: {},
    status: 'active',
    form: 'Git',
    config: { endpoint: `main:${first}` },
    created_at: '',
    updated_at: ''
  } as Resource;
  component = mount(RepositoryResourceDetails, {
    target: document.body,
    props: { resource, canUpdate: true }
  });
  flushSync();
  await vi.waitFor(() =>
    expect(document.querySelector('.grouped-select-trigger')).not.toBeNull()
  );
  await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1));
  document.querySelector<HTMLButtonElement>('.grouped-select-trigger')!.click();
  flushSync();
  await vi.waitFor(() =>
    expect(document.querySelector('.group-list button')?.textContent).toContain(
      'main'
    )
  );
  document
    .querySelector<HTMLButtonElement>(
      `.option-list button[data-tooltip="${second}"]`
    )!
    .click();
  await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));
  const requests = fetchMock.mock.calls as unknown as [string, RequestInit][];
  expect(String(requests[1][0])).toContain(`branch=main&commit_id=${second}`);
  expect(
    requests.every(([, options]) => !options.method || options.method === 'GET')
  ).toBe(true);
  expect(resource.config?.endpoint).toBe(`main:${first}`);
});

it('shows saved bundle fields and preview without an upload control', async () => {
  const first = 'a'.repeat(40);
  const resource = {
    id: 'repo',
    kind: 'Repository',
    form: 'Bundle',
    scope_id: 'scope',
    schema_version: 1,
    name: 'Repository',
    labels: {},
    status: 'active',
    created_at: '',
    updated_at: '',
    config: {
      default_branch: 'main',
      endpoint: `repo [main·${first}]`,
      storage_backend: 'postgres',
      storage_key: 'repo'
    }
  } as Resource;
  const fetchMock = vi.fn(async () => ({
    ok: true,
    json: async () => ({
      default_branch: 'main',
      commit_id: first,
      branches: [{ branch: 'main', commits: [first] }],
      entries: []
    })
  }));
  vi.stubGlobal('fetch', fetchMock);
  component = mount(RepositoryResourceDetails, {
    target: document.body,
    props: { resource, canUpdate: true }
  });
  flushSync();
  await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1));
  expect(document.querySelector('input[type="file"]')).toBeNull();
  expect(document.querySelector('.upload-button')).toBeNull();
  const details = document.querySelector('.provider-resource-meta')!;
  expect(details.textContent).toContain('postgres');
  expect(details.textContent).toContain(`repo [main·${first}]`);
  expect(details.textContent).toContain('已上传');
  expect(resource.config?.endpoint).toBe(`repo [main·${first}]`);
  expect(resource.config?.default_branch).toBe('main');
});

it('reloads when switching repositories and ignores the previous response', async () => {
  const current = fromStore(writable(repositoryResource('old')));
  let resolvePrevious = (_response: Response) => {};
  const previous = new Promise<Response>((resolve) => {
    resolvePrevious = resolve;
  });
  const requests: { url: string; signal: AbortSignal | null | undefined }[] =
    [];
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, options: RequestInit) => {
      requests.push({ url: String(url), signal: options.signal });
      return requests.length === 1
        ? previous
        : Promise.resolve(
            Response.json({
              entries: [{ path: 'current.md', type: 'file' }]
            })
          );
    })
  );
  component = mount(RepositoryResourceDetails, {
    target: document.body,
    props: {
      get resource() {
        return current.current;
      }
    }
  });
  flushSync();
  await vi.waitFor(() => expect(requests).toHaveLength(1));
  current.current = repositoryResource('new');
  flushSync();
  await vi.waitFor(() => expect(requests).toHaveLength(2));
  expect(requests[0].signal?.aborted).toBe(true);
  expect(requests[1].url).toContain('/resources/new/repository/tree');
  await vi.waitFor(() =>
    expect(document.body.textContent).toContain('current.md')
  );
  resolvePrevious(
    Response.json({ entries: [{ path: 'previous.md', type: 'file' }] })
  );
  await previous;
  await new Promise<void>((resolve) => setTimeout(resolve, 0));
  flushSync();
  expect(document.body.textContent).toContain('current.md');
  expect(document.body.textContent).not.toContain('previous.md');
});

it('aborts the preview when the details component is unmounted', async () => {
  let requestSignal: AbortSignal | null | undefined;
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, options: RequestInit) => {
      requestSignal = options.signal;
      return new Promise<Response>((_resolve, reject) => {
        options.signal?.addEventListener('abort', () =>
          reject(new DOMException('Aborted', 'AbortError'))
        );
      });
    })
  );
  component = mount(RepositoryResourceDetails, {
    target: document.body,
    props: { resource: repositoryResource('repo') }
  });
  flushSync();
  await vi.waitFor(() => expect(requestSignal).toBeDefined());
  await unmount(component);
  component = undefined;
  expect(requestSignal?.aborted).toBe(true);
});
