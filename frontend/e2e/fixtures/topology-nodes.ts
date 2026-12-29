import { mount } from 'svelte';
import ProjectTopology from '../../src/features/project/ProjectTopology.svelte';
import ProjectPage from '../../src/features/project/ProjectPage.svelte';
import TooltipPortal from '../../src/components/TooltipPortal.svelte';
import type {
  Application,
  Project,
  ProjectTopology as Topology,
  Resource,
  User
} from '../../src/lib/api';

const instances = Array.from({ length: 10 }, (_, index) => ({
  id: 'i' + index,
  name: '实例' + index,
  endpoints:
    index === 0
      ? ['service-with-a-long-domain.example.com:8080', '[2001:db8::1]:8080']
      : ['10.0.0.' + index + ':8080'],
  endpoints_pending: false
}));
const topology: Topology = {
  nodes: [
    {
      id: 'orders-api',
      kind: 'application',
      name: '订单服务',
      project_id: 'other',
      project_name: '跨项目订单平台',
      metadata: {
        id: 'orders-api',
        labels: { zone: 'east' },
        description: '处理订单',
        technical_owner_ids: ['tech'],
        operations_owner_ids: ['ops']
      },
      instances: []
    },
    {
      id: 'resource',
      kind: 'resource',
      name: '容器主机',
      resource_kind: 'Docker',
      metadata: {
        scope_type: 'team',
        scope_name: '研发团队',
        external: true,
        endpoint: 'docker.example:2376',
        form: 'Direct',
        status: 'failed',
        labels: { environment: 'prod' }
      }
    },
    {
      id: 'entity',
      kind: 'annotation',
      name: '外部支付',
      metadata: {
        project_name: '合作方',
        application_name: '支付服务',
        description: '外部依赖',
        endpoint: 'https://payment.example/api'
      }
    },
    {
      id: 'pending',
      kind: 'application',
      name: '待发现',
      project_id: 'project',
      instances: [
        {
          id: 'pending',
          name: '实例等待',
          endpoints: [],
          endpoints_pending: true
        }
      ]
    },
    {
      id: 'empty',
      kind: 'application',
      name: '无实例',
      project_id: 'project',
      instances: []
    },
    {
      id: 'external',
      kind: 'application',
      name: '跨项目',
      project_id: 'other',
      project_name: '另一个项目',
      instances: [instances[1]]
    }
  ],
  edges: [
    {
      id: 'edge',
      source_id: 'orders-api',
      target_id: 'resource',
      relation: 'depends_on'
    }
  ]
};
if (location.search.includes('configure')) {
  document.getElementById('fixture')!.style.cssText =
    'display:flex; flex-direction:column; height:100dvh';
  const project = {
    id: 'project',
    name: '当前项目',
    scope: { id: 'scope-project' },
    summary: {}
  } as Project;
  mount(ProjectPage, {
    target: document.getElementById('fixture')!,
    props: {
      selectedProjectId: project.id,
      allProjects: [project],
      availableResources: [
        {
          id: 'db',
          kind: 'PostgreSQL',
          name: '数据库',
          permissions: ['resource:use']
        }
      ] as Resource[],
      canManageProject: () => true,
      onSelectTeam: () => {},
      onSelectProject: () => {},
      onOpenTeamDialog: () => {},
      onProjectCreated: () => {},
      onNotice: () => {},
      onError: (message) => {
        throw new Error(message);
      },
      onOpenDiagnosis: () => {}
    }
  });
} else
  mount(ProjectTopology, {
    target: document.getElementById('fixture')!,
    props: {
      project: { id: 'project', name: '当前项目' } as Project,
      topology,
      applications: [
        { id: 'orders-api', instances, status: 'active' } as Application
      ],
      applicationEventCounts: { 'orders-api': 2 },
      resourceEventCounts: { resource: 2 },
      users: [
        { id: 'tech', name: '张三' },
        { id: 'ops', name: '李四' }
      ] as User[],
      pendingComponent: { kind: 'application', position: { x: 48, y: 360 } }
    }
  });
mount(TooltipPortal, { target: document.body });
