import { beforeEach, describe, expect, it, vi } from 'vitest';
import { Blob as NodeBlob } from 'node:buffer';
import {
  api,
  ApiError,
  request,
  uploadWithProgress,
  uploadWithProgressEvents
} from './api';

describe('request', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    const base = document.createElement('base');
    base.href = 'http://localhost:5173/opsseek/';
    document.head.append(base);
  });

  it('keeps resource placement optional and rounds standalone node moves', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValue(new Response(null, { status: 204 }));
    await api.addProjectTopologyResource('orders', 'db');
    await api.setProjectTopologyPosition('orders', 'db', { x: 100.7, y: 80.3 });
    expect(JSON.parse(String(fetchMock.mock.calls[0][1]?.body))).toEqual({
      resource_id: 'db'
    });
    expect(fetchMock.mock.calls[1][1]?.method).toBe('PUT');
    expect(JSON.parse(String(fetchMock.mock.calls[1][1]?.body))).toEqual({
      x: 101,
      y: 80
    });
  });

  it('preserves binary download mode after session refresh', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(new Response('{}', { status: 401 }))
      .mockResolvedValueOnce(new Response(null, { status: 204 }))
      .mockResolvedValueOnce(
        Object.assign(new Response(null), {
          blob: async () => new NodeBlob([new Uint8Array([0, 255, 13, 10])])
        })
      );
    const blob = await api.skillFile('version', 'assets/binary');
    const data = await blob.arrayBuffer();
    expect(new Uint8Array(data)).toEqual(new Uint8Array([0, 255, 13, 10]));
    expect(new Headers(fetchMock.mock.calls[2][1]?.headers).get('Accept')).toBe(
      'application/octet-stream'
    );
    document.querySelector('base')?.remove();
  });

  it('reads all visible user options in bounded pages', async () => {
    const items = Array.from({ length: 201 }, (_, i) => ({ id: String(i) }));
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(
        Response.json({
          items: items.slice(0, 200),
          total: 201,
          has_more: true,
          next: '2'
        })
      )
      .mockResolvedValueOnce(
        Response.json({
          items: items.slice(200),
          total: 201,
          has_more: false,
          next: null
        })
      );
    await expect(api.userOptions()).resolves.toEqual(items);
    expect(
      fetchMock.mock.calls.map(([url]) => new URL(String(url)).search)
    ).toEqual(['?page=1&page_size=200', '?page=2&page_size=200']);
    document.querySelector('base')?.remove();
  });

  it('passes opaque cursors to audit and evidence reads', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockImplementation(async () =>
        Response.json({ items: [], total: null, has_more: false, next: null })
      );
    await api.auditLogs('opaque+token');
    await api.executionEvidencePage('execution', 'opaque+token');
    expect(fetchMock).toHaveBeenCalledTimes(2);
    for (const [url] of fetchMock.mock.calls) {
      const params = new URL(String(url)).searchParams;
      expect(params.get('limit')).toBe('100');
      expect(params.get('cursor')).toBe('opaque+token');
      expect(params.has('offset')).toBe(false);
    }
    document.querySelector('base')?.remove();
  });

  it('sends draft credentials only in the typed POST body', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValue(
        Response.json({ status: 'succeeded', message: 'ok', latency_ms: 1 })
      );
    const draft = {
      host: 'cache',
      port: 6379,
      username: 'test',
      password: 'private-value',
      database: 0
    };
    await api.testDraftConnection('redis', draft);
    const [url, init] = fetchMock.mock.calls[0];
    expect(String(url)).toBe(
      'http://localhost:5173/opsseek/api/v1/connection-tests/draft?kind=redis'
    );
    expect(init?.method).toBe('POST');
    expect(JSON.parse(String(init?.body))).toEqual(draft);
    document.querySelector('base')?.remove();
  });

  it('sends provider draft connection tests to the draft endpoint', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValue(
        Response.json({ status: 'succeeded', message: 'ok', latency_ms: 1 })
      );
    const draft = {
      provider_id: 'provider-1',
      scope_id: 'scope-1',
      provider_type: 'openai_compatible',
      protocol: 'chat_completions',
      base_url: 'https://api.example.com/v1',
      model_name: 'draft-model',
      api_key: '',
      timeout_seconds: 30,
      context_window: 4096,
      temperature: 0.2,
      capabilities: ['text'],
      stream: true
    };
    await api.testProviderDraft(draft);
    const [url, init] = fetchMock.mock.calls[0];
    expect(String(url)).toBe(
      'http://localhost:5173/opsseek/api/v1/providers/test-draft'
    );
    expect(init?.method).toBe('POST');
    expect(JSON.parse(String(init?.body))).toEqual(draft);
    document.querySelector('base')?.remove();
  });

  it('unwraps the collection contract for skill version selectors', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(
        JSON.stringify({
          items: [{ id: 'version' }],
          total: 1,
          has_more: false,
          next: null
        })
      )
    );
    await expect(api.skillVersions('skill')).resolves.toEqual([
      { id: 'version' }
    ]);
    document.querySelector('base')?.remove();
  });

  it('sends resource search fields independently from the free-text query', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValue(
        new Response(
          JSON.stringify({ items: [], total: 0, has_more: false, next: null })
        )
      );

    await api.resources('scope-1', 1, 20, {
      kind: 'Redis',
      query: 'cache',
      form: 'Direct',
      search: { label: 'team=platform', level: 'project' }
    });

    const requestURL = new URL(String(fetchMock.mock.calls[0][0]));
    expect(requestURL.searchParams.get('q')).toBe('cache');
    expect(requestURL.searchParams.get('search_label')).toBe('team=platform');
    expect(requestURL.searchParams.get('search_level')).toBe('project');
    expect(requestURL.searchParams.get('workspace_scope_id')).toBe('scope-1');
    expect(requestURL.searchParams.has('scope_id')).toBe(false);
    expect(requestURL.searchParams.get('page_size')).toBe('20');
    expect(requestURL.searchParams.get('kind')).toBe('Redis');
    expect(requestURL.searchParams.get('form')).toBe('Direct');
    document.querySelector('base')?.remove();
  });

  it('loads every organization page instead of silently stopping at the first 100', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockImplementation(async (input) => {
        const url = new URL(String(input));
        const page = Number(url.searchParams.get('page'));
        const pageSize = Number(url.searchParams.get('page_size'));
        const items =
          page === 1
            ? Array.from({ length: 100 }, (_, i) => ({ id: `team-${i}` }))
            : [{ id: 'team-100' }];
        return new Response(
          JSON.stringify({
            items,
            total: 101,
            has_more: page * pageSize < 101,
            next: page * pageSize < 101 ? String(page + 1) : null
          })
        );
      });

    const teams = await api.teams();

    expect(teams).toHaveLength(101);
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(
      new URL(String(fetchMock.mock.calls[0][0])).searchParams.get('page')
    ).toBe('1');
    expect(
      new URL(String(fetchMock.mock.calls[1][0])).searchParams.get('page')
    ).toBe('2');
    document.querySelector('base')?.remove();
  });

  it('sends inspection event level and cursor to the server page query', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(
        JSON.stringify({
          items: [],
          total: null,
          has_more: false,
          next: null
        })
      )
    );

    await api.inspectionEvents('scope-1', {
      q: '慢',
      task: '数据库',
      content: '响应',
      levels: ['warning', 'notice'],
      cursor: 'opaque-token'
    });

    const url = new URL(String(fetchMock.mock.calls[0][0]));
    expect(url.searchParams.get('scope_id')).toBe('scope-1');
    expect(url.searchParams.getAll('level')).toEqual(['warning', 'notice']);
    expect(url.searchParams.get('q')).toBe('慢');
    expect(url.searchParams.get('task')).toBe('数据库');
    expect(url.searchParams.get('content')).toBe('响应');
    expect(url.searchParams.get('cursor')).toBe('opaque-token');
    expect(url.searchParams.get('limit')).toBe('50');
    document.querySelector('base')?.remove();
  });

  it('sends observation search fields, type selections and date range to the server', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      Response.json({
        items: [],
        total: 0,
        summary: {
          total: 0,
          succeeded: 0,
          failed: 0,
          active: 0,
          kind_counts: { diagnosis: 0, inspection: 0, workflow: 0 },
          average_duration_ms: 0
        },
        has_more: false,
        next: null
      })
    );
    await api.observabilityExecutions('scope-1', {
      q: 'slow query',
      channel: 'Pager',
      model: 'gpt',
      engine: 'diagnostic',
      kinds: ['diagnosis', 'workflow'],
      status: 'failed',
      from: '2026-12-01',
      to: '2026-12-17'
    });
    const params = new URL(String(fetchMock.mock.calls[0][0])).searchParams;
    expect(params.get('scope_id')).toBe('scope-1');
    fetchMock.mockResolvedValueOnce(Response.json({ record: {}, steps: [] }));
    await api.observabilityExecution('scope-1', 'diagnosis', 'session');
    for (const url of [
      String(fetchMock.mock.calls[1][0]),
      api.observabilityExecutionsStream('scope-1'),
      api.observabilityExecutionStream('scope-1', 'diagnosis', 'session')
    ])
      expect(new URL(url).searchParams.get('scope_id')).toBe('scope-1');
    expect(params.get('q')).toBe('slow query');
    expect(params.get('channel')).toBe('Pager');
    expect(params.get('model')).toBe('gpt');
    expect(params.get('engine')).toBe('diagnostic');
    expect(params.getAll('kind')).toEqual(['diagnosis', 'workflow']);
    expect(params.get('status')).toBe('failed');
    expect(params.get('from')).toBe('2026-12-01');
    expect(params.get('to')).toBe('2026-12-17');
    document.querySelector('base')?.remove();
  });

  it('sends inspection run window cursor to the server page query', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(
        JSON.stringify({
          items: [],
          total: null,
          has_more: false,
          next: null
        })
      )
    );

    await api.inspectionRuns('scope-1', {
      cursor: 'opaque-run-cursor',
      limit: 25,
      taskId: 'task-1',
      runIds: ['a', 'b']
    });

    const url = new URL(String(fetchMock.mock.calls[0][0]));
    expect(url.searchParams.get('scope_id')).toBe('scope-1');
    expect(url.searchParams.get('task_id')).toBe('task-1');
    expect(url.searchParams.getAll('run_id')).toEqual(['a', 'b']);
    expect(url.searchParams.get('cursor')).toBe('opaque-run-cursor');
    expect(url.searchParams.get('limit')).toBe('25');
    document.querySelector('base')?.remove();
  });

  it('sends notification record cursor and filters to the server page query', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(
        JSON.stringify({
          items: [],
          total: null,
          has_more: false,
          next: null
        })
      )
    );

    await api.inspectionNotificationRecords(
      'rule-1',
      'scope-1',
      'opaque-notification-cursor',
      20
    );

    const url = new URL(String(fetchMock.mock.calls[0][0]));
    expect(url.searchParams.get('scope_id')).toBe('scope-1');
    expect(url.searchParams.get('cursor')).toBe('opaque-notification-cursor');
    expect(url.searchParams.get('limit')).toBe('20');
    expect(url.pathname).toContain('/rule-1/notifications');
    document.querySelector('base')?.remove();
  });

  it('retries an expired session after refreshing the cookie', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            error: { code: 'E0025', message: 'expired' }
          }),
          { status: 401 }
        )
      )
      .mockResolvedValueOnce(new Response(null, { status: 204 }))
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ ok: true }), { status: 200 })
      );

    await expect(request<{ ok: boolean }>('api/v1/platform')).resolves.toEqual({
      ok: true
    });
    expect(String(fetchMock.mock.calls[1][0])).toBe(
      'http://localhost:5173/opsseek/api/v1/auth/refresh'
    );
    expect(fetchMock.mock.calls[1][1]).toEqual(
      expect.objectContaining({ method: 'POST', credentials: 'include' })
    );
    expect(fetchMock).toHaveBeenCalledTimes(3);
    document.querySelector('base')?.remove();
  });

  it('maps structured API errors without exposing response internals', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(
        JSON.stringify({
          error: {
            code: 'E0017',
            type: 'forbidden',
            message: 'No access',
            request_id: 'req-1'
          }
        }),
        { status: 403 }
      )
    );

    const error = await request('api/v1/resources').catch((value) => value);
    expect(error).toBeInstanceOf(ApiError);
    expect(error).toMatchObject({
      status: 403,
      code: 'E0017',
      type: 'forbidden',
      requestId: 'req-1',
      message: 'No access'
    });
    document.querySelector('base')?.remove();
  });

  it.each([undefined, 1002])(
    'requests mock error %s once without refreshing a simulated 401',
    async (number) => {
      const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(
        new Response(
          JSON.stringify({
            error: {
              code: 'M0002',
              type: 'mock_1002',
              message: '模拟故障：访问凭据已过期，身份认证失败',
              request_id: 'mock-request'
            }
          }),
          { status: 401 }
        )
      );

      await expect(api.mockError(number)).rejects.toMatchObject({
        status: 401,
        code: 'M0002',
        type: 'mock_1002',
        message: '模拟故障：访问凭据已过期，身份认证失败',
        requestId: 'mock-request'
      });
      expect(fetchMock).toHaveBeenCalledTimes(1);
      expect(String(fetchMock.mock.calls[0][0])).toBe(
        `http://localhost:5173/opsseek/api/v1/mock/errors${number === undefined ? '' : '?number=1002'}`
      );
      document.querySelector('base')?.remove();
    }
  );

  it('maps network failures to an actionable API error', async () => {
    vi.spyOn(globalThis, 'fetch').mockRejectedValue(
      new TypeError('Failed to fetch')
    );

    const error = await request('api/v1/resources').catch((value) => value);
    expect(error).toBeInstanceOf(ApiError);
    expect(error).toMatchObject({
      status: 0,
      code: 'E0045',
      message:
        '无法连接到 OpsSeek API，请确认后端服务已启动且代理或网络配置正确。'
    });
    document.querySelector('base')?.remove();
  });

  it('reports multipart upload progress and returns the JSON response', async () => {
    class UploadRequest {
      static latest: UploadRequest | undefined;
      upload: { onprogress?: (event: ProgressEvent) => void } = {};
      withCredentials = false;
      status = 201;
      responseText = JSON.stringify({ ok: true });
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      open = vi.fn();
      setRequestHeader = vi.fn();

      constructor() {
        UploadRequest.latest = this;
      }

      send = vi.fn(() => {
        this.upload.onprogress?.({
          lengthComputable: true,
          loaded: 45,
          total: 100
        } as ProgressEvent);
        this.onload?.();
      });
    }

    vi.stubGlobal('XMLHttpRequest', UploadRequest);
    const progress: number[] = [];
    await expect(
      uploadWithProgress<{ ok: boolean }>(
        'api/v1/resources/resource-1/bundle',
        new FormData(),
        (percent) => progress.push(percent)
      )
    ).resolves.toEqual({ ok: true });

    expect(progress).toEqual([45]);
    expect(UploadRequest.latest?.withCredentials).toBe(true);
    expect(UploadRequest.latest?.open).toHaveBeenCalledWith(
      'POST',
      'http://localhost:5173/opsseek/api/v1/resources/resource-1/bundle'
    );
    vi.unstubAllGlobals();
    document.querySelector('base')?.remove();
  });

  it('reports streamed Bundle processing phases before returning the result', async () => {
    class UploadRequest {
      static latest: UploadRequest | undefined;
      upload: { onprogress?: (event: ProgressEvent) => void } = {};
      withCredentials = false;
      status = 201;
      responseText = '';
      onprogress: (() => void) | null = null;
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      open = vi.fn();
      setRequestHeader = vi.fn();

      constructor() {
        UploadRequest.latest = this;
      }

      send = vi.fn(() => {
        this.upload.onprogress?.({
          lengthComputable: true,
          loaded: 100,
          total: 100
        } as ProgressEvent);
        this.responseText = '{"phase":"validating"}\n{"phase":"merging"}\n';
        this.onprogress?.();
        this.responseText += '{"phase":"previewing"}\n{"result":{"ok":true}}\n';
        this.onload?.();
      });
    }

    vi.stubGlobal('XMLHttpRequest', UploadRequest);
    const progress: number[] = [];
    const phases: string[] = [];
    await expect(
      uploadWithProgressEvents<{ ok: boolean }>(
        'api/v1/resources/resource-1/bundle',
        new FormData(),
        (percent) => progress.push(percent),
        (phase) => phases.push(phase)
      )
    ).resolves.toEqual({ ok: true });

    expect(progress).toEqual([100]);
    expect(phases).toEqual(['validating', 'merging', 'previewing']);
    expect(UploadRequest.latest?.setRequestHeader).toHaveBeenCalledWith(
      'Accept',
      'application/x-ndjson'
    );
    vi.unstubAllGlobals();
    document.querySelector('base')?.remove();
  });

  it('uses the resource connection test endpoints', async () => {
    const check = {
      id: 'check-1',
      resource_id: 'resource-1',
      status: 'succeeded',
      message: '连接测试通过',
      latency_ms: 12,
      capabilities: ['query_metrics'],
      checked_at: '2026-08-16T00:00:00Z'
    };
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockImplementation(
        async () => new Response(JSON.stringify(check), { status: 200 })
      );

    await api.testResourceConnection('resource-1');
    await api.latestResourceConnectionCheck('resource-1');

    expect(String(fetchMock.mock.calls[0][0])).toBe(
      'http://localhost:5173/opsseek/api/v1/resources/resource-1/connection-tests'
    );
    expect(fetchMock.mock.calls[0][1]).toEqual(
      expect.objectContaining({ method: 'POST' })
    );
    expect(String(fetchMock.mock.calls[1][0])).toBe(
      'http://localhost:5173/opsseek/api/v1/resources/resource-1/connection-tests/latest'
    );
    document.querySelector('base')?.remove();
  });

  it('uses scoped diagnosis endpoints and preserves the application base path', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockImplementation(
        async () => new Response(JSON.stringify([]), { status: 200 })
      );

    await api.diagnosisSessions('scope one');
    expect(String(fetchMock.mock.calls[0][0])).toBe(
      'http://localhost:5173/opsseek/api/v1/diagnosis-sessions?scope_id=scope%20one&limit=50'
    );
    expect(String(api.diagnosisEventsURL('session-1', 42))).toBe(
      'http://localhost:5173/opsseek/api/v1/diagnosis-sessions/session-1/events?after=42'
    );
    document.querySelector('base')?.remove();
  });

  it('uses Kubernetes discovery and atomic application batch endpoints', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockImplementation(
        async () => new Response(JSON.stringify({ items: [] }), { status: 200 })
      );

    await api.kubernetesContexts('resource-1');
    await api.kubernetesNamespaces('resource-1', 'prod/context');
    await api.kubernetesWorkloads('resource-1', {
      context: 'prod/context',
      namespace: 'payments',
      filters: 'app in (api,worker)'
    });
    await api.createApplications('project-1', [{ name: 'API' }]);

    expect(String(fetchMock.mock.calls[0][0])).toBe(
      'http://localhost:5173/opsseek/api/v1/resources/resource-1/kubernetes/contexts'
    );
    expect(String(fetchMock.mock.calls[1][0])).toBe(
      'http://localhost:5173/opsseek/api/v1/resources/resource-1/kubernetes/namespaces?context=prod%2Fcontext'
    );
    expect(String(fetchMock.mock.calls[2][0])).toBe(
      'http://localhost:5173/opsseek/api/v1/resources/resource-1/kubernetes/workloads?context=prod%2Fcontext&namespace=payments&filters=app%20in%20(api%2Cworker)&limit=100'
    );
    expect(String(fetchMock.mock.calls[3][0])).toBe(
      'http://localhost:5173/opsseek/api/v1/projects/project-1/applications/batch'
    );
    expect(fetchMock.mock.calls[3][1]).toEqual(
      expect.objectContaining({ method: 'POST' })
    );
    document.querySelector('base')?.remove();
  });

  it('omits an unset Kubernetes context instead of sending "undefined"', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockImplementation(
        async () => new Response(JSON.stringify({ items: [] }), { status: 200 })
      );

    await api.kubernetesNamespaces('resource-1', undefined);
    await api.kubernetesWorkloads('resource-1', {
      namespace: 'default'
    });

    expect(String(fetchMock.mock.calls[0][0])).toBe(
      'http://localhost:5173/opsseek/api/v1/resources/resource-1/kubernetes/namespaces'
    );
    expect(String(fetchMock.mock.calls[1][0])).toBe(
      'http://localhost:5173/opsseek/api/v1/resources/resource-1/kubernetes/workloads?namespace=default&filters=&limit=100'
    );
    document.querySelector('base')?.remove();
  });
});
