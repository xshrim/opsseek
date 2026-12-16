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

  it('keeps skill versions as the server array contract', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify([{ id: 'version' }]))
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
          JSON.stringify({ items: [], page: 1, page_size: 20, total: 0 })
        )
      );

    await api.resources('Redis', 1, 20, 'cache', 'Direct', ['scope-1'], {
      label: 'team=platform',
      level: 'project'
    });

    const requestURL = new URL(String(fetchMock.mock.calls[0][0]));
    expect(requestURL.searchParams.get('q')).toBe('cache');
    expect(requestURL.searchParams.get('search_label')).toBe('team=platform');
    expect(requestURL.searchParams.get('search_level')).toBe('project');
    expect(requestURL.searchParams.get('scope_id')).toBe('scope-1');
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
          JSON.stringify({ items, page, page_size: pageSize, total: 101 })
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
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValue(
        new Response(JSON.stringify({ items: [], limit: 50, has_more: false }))
      );

    await api.inspectionEventsPage('scope-1', 'warning', {
      created_at: '2026-12-16T10:00:00Z',
      id: 'event-1'
    });

    const url = new URL(String(fetchMock.mock.calls[0][0]));
    expect(url.searchParams.get('scope_id')).toBe('scope-1');
    expect(url.searchParams.get('level')).toBe('warning');
    expect(url.searchParams.get('before_created_at')).toBe(
      '2026-12-16T10:00:00Z'
    );
    expect(url.searchParams.get('before_id')).toBe('event-1');
    expect(url.searchParams.get('limit')).toBe('50');
    document.querySelector('base')?.remove();
  });

  it('sends inspection run window cursor to the server page query', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValue(
        new Response(JSON.stringify({ items: [], limit: 25, has_more: false }))
      );

    await api.inspectionRunsPage(
      'scope-1',
      { window_start: '2026-12-16T10:00:00Z', id: 'run-1' },
      25,
      'task-1'
    );

    const url = new URL(String(fetchMock.mock.calls[0][0]));
    expect(url.searchParams.get('scope_id')).toBe('scope-1');
    expect(url.searchParams.get('task_id')).toBe('task-1');
    expect(url.searchParams.get('before_window_start')).toBe(
      '2026-12-16T10:00:00Z'
    );
    expect(url.searchParams.get('before_created_at')).toBeNull();
    expect(url.searchParams.get('before_id')).toBe('run-1');
    expect(url.searchParams.get('limit')).toBe('25');
    document.querySelector('base')?.remove();
  });

  it('sends notification record cursor and filters to the server page query', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValue(
        new Response(JSON.stringify({ items: [], limit: 20, has_more: false }))
      );

    await api.inspectionNotificationRecordsPage(
      'rule-1',
      'scope-1',
      { created_at: '2026-12-16T10:00:00Z', id: 'notification-1' },
      20
    );

    const url = new URL(String(fetchMock.mock.calls[0][0]));
    expect(url.searchParams.get('scope_id')).toBe('scope-1');
    expect(url.searchParams.get('before_created_at')).toBe(
      '2026-12-16T10:00:00Z'
    );
    expect(url.searchParams.get('before_id')).toBe('notification-1');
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
