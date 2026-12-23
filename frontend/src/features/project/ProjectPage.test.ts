import { afterEach, expect, it, vi } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import {
  api,
  type Application,
  type ApplicationInstance,
  type Project,
  type Resource
} from '../../lib/api';
import ProjectPage from './ProjectPage.svelte';

let component: ReturnType<typeof mount>;
afterEach(async () => {
  if (component) await unmount(component);
  document.body.innerHTML = '';
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it('places a readable team database with one rounded request on a zoomed canvas', async () => {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      constructor(private notify: ResizeObserverCallback) {}
      observe(target: Element) {
        if (target.classList.contains('topology-canvas-wrap'))
          this.notify(
            [
              {
                contentRect: { width: 800, height: 500 }
              } as ResizeObserverEntry
            ],
            this as unknown as ResizeObserver
          );
      }
      disconnect() {}
    }
  );
  vi.spyOn(api, 'userOptions').mockResolvedValue([]);
  const empty = { items: [], total: 0, has_more: false, next: null };
  vi.spyOn(api, 'inspectionTasks').mockResolvedValue(empty);
  vi.spyOn(api, 'inspectionRuns').mockResolvedValue(empty);
  vi.spyOn(api, 'projectTopology').mockResolvedValue({ nodes: [], edges: [] });
  const project = {
    id: 'orders',
    team_id: 'team',
    name: '订单',
    scope: { id: 'p', type: 'project' },
    technical_owner_ids: [],
    operations_owner_ids: []
  } as unknown as Project;
  const db = {
    id: 'db',
    name: '共享数据库',
    kind: 'PostgreSQL',
    scope_type: 'team',
    application_reference_count: 0
  };
  vi.spyOn(api, 'projectWorkspace').mockResolvedValue({
    summary: {
      project_id: project.id,
      applications: 0,
      instances: 0,
      resources: 1,
      dependencies: 0,
      events: 0
    },
    resources: [db],
    applications: [],
    events: []
  });
  const fetchMock = vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValue(new Response(null, { status: 204 }));
  const onError = vi.fn();
  const onNotice = vi.fn();
  const shared = {
    ...db,
    scope_id: 'team',
    permissions: ['resource:read']
  } as unknown as Resource;
  component = mount(ProjectPage, {
    target: document.body,
    props: {
      selectedProjectId: project.id,
      visibleProjects: [project],
      allProjects: [project],
      projectAreaTab: 'topology',
      availableResources: [
        shared,
        {
          ...shared,
          id: 'other',
          name: '其他团队数据库',
          scope_id: 'other-team'
        }
      ],
      canManageProject: () => true,
      onSelectTeam: vi.fn(),
      onSelectProject: vi.fn(),
      onOpenTeamDialog: vi.fn(),
      onProjectCreated: vi.fn(),
      onNotice,
      onError,
      onOpenDiagnosis: vi.fn()
    }
  });
  flushSync();
  await vi.waitFor(() =>
    expect(
      document.querySelector('.project-topology-panel')?.textContent
    ).toContain(db.name)
  );
  const canvas = document.querySelector('.topology-canvas-wrap')!;
  canvas.dispatchEvent(new WheelEvent('wheel', { deltaY: -1, bubbles: true }));
  flushSync();
  const drop = (id: string) =>
    canvas.dispatchEvent(
      Object.assign(
        new MouseEvent('drop', { clientX: 200, clientY: 150, bubbles: true }),
        {
          dataTransfer: {
            getData: () => JSON.stringify({ kind: 'resource', id })
          }
        }
      )
    );
  drop('other');
  expect(onError).toHaveBeenCalledWith('该资源不在当前项目可见范围内');
  drop('db');
  await vi.waitFor(() =>
    expect(onNotice).toHaveBeenCalledWith('拓扑组件已添加')
  );
  expect(fetchMock).toHaveBeenCalledTimes(1);
  const [url, request] = fetchMock.mock.calls[0];
  expect(String(url)).toContain('/projects/orders/topology/resources');
  expect(request?.method).toBe('POST');
  expect(JSON.parse(String(request?.body))).toEqual({
    resource_id: 'db',
    position: { x: 182, y: 136 }
  });
});

it.each([
  [
    '10.24.8.12:8080、[2001:db8::1]:8080',
    false,
    ['10.24.8.12:8080、[2001:db8::1]:8080', '10.24.8.13:8080']
  ],
  ['', false, ['—', '10.24.8.13:8080']],
  ['', true, ['获取中…', '10.24.8.13:8080']]
])(
  'renders endpoint lines for %s (pending: %s)',
  async (address, pending, expected) => {
    vi.stubGlobal(
      'ResizeObserver',
      class {
        observe() {}
        disconnect() {}
      }
    );
    vi.spyOn(api, 'userOptions').mockResolvedValue([]);
    const topology = vi.spyOn(api, 'projectTopology').mockResolvedValue({
      nodes: [],
      edges: []
    });
    vi.spyOn(api, 'inspectionTasks').mockResolvedValue({
      items: [],
      total: 0,
      has_more: false,
      next: null
    });
    vi.spyOn(api, 'inspectionRuns').mockResolvedValue({
      items: [],
      total: 0,
      has_more: false,
      next: null
    });
    const project = {
      id: 'trade',
      team_id: 'team',
      name: '交易',
      scope: { id: 'scope-project', type: 'project' },
      technical_owner_ids: [],
      operations_owner_ids: []
    } as unknown as Project;
    vi.spyOn(api, 'projectWorkspace').mockResolvedValue({
      summary: {
        project_id: project.id,
        applications: 1,
        instances: 2,
        resources: 0,
        dependencies: 0,
        events: 0
      },
      resources: [],
      events: [],
      applications: [
        {
          id: 'orders',
          project_id: project.id,
          name: '订单服务',
          runtime_kind: 'virtual_machine',
          labels: {},
          status: 'active',
          description: '',
          critical: false,
          created_at: '',
          updated_at: '',
          instances: [
            {
              id: 'primary',
              name: 'Host: 主实例',
              endpoints: address ? address.split('、') : [],
              endpoints_pending: pending
            },
            {
              id: 'secondary',
              name: 'Docker: 次实例',
              endpoints: ['10.24.8.13:8080'],
              endpoints_pending: false
            }
          ] as ApplicationInstance[],
          dependencies: [],
          relations: [],
          technical_owner_ids: [],
          operations_owner_ids: []
        } as Application
      ]
    });
    component = mount(ProjectPage, {
      target: document.body,
      props: {
        selectedProjectId: project.id,
        visibleProjects: [project],
        allProjects: [project],
        onSelectTeam: () => {},
        onSelectProject: () => {},
        onOpenTeamDialog: () => {},
        onProjectCreated: () => {},
        onNotice: () => {},
        onError: vi.fn(),
        onOpenDiagnosis: () => {}
      }
    });
    flushSync();
    await vi.waitFor(() =>
      expect(
        document.querySelector('.project-applications-panel th')?.parentElement
          ?.textContent
      ).toContain('端点')
    );
    expect(topology).not.toHaveBeenCalled();
    const endpointCell = document.querySelector(
      '.project-applications-panel .application-endpoints'
    )!;
    expect(
      endpointCell.querySelectorAll('.instance-endpoints small')
    ).toHaveLength(0);
    expect(
      [...endpointCell.querySelectorAll('.instance-endpoints > span')].map(
        (item) => item.textContent?.trim()
      )
    ).toEqual(expected);
  }
);
