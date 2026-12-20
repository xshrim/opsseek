import { afterEach, expect, it, vi } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import {
  api,
  type Application,
  type ApplicationInstance,
  type Project
} from '../../lib/api';
import ProjectPage from './ProjectPage.svelte';

let component: ReturnType<typeof mount>;
afterEach(async () => {
  if (component) await unmount(component);
  document.body.innerHTML = '';
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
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
          icon: '',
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
