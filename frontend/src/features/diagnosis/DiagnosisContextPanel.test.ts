import { afterEach, expect, it, vi } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import DiagnosisContextPanel from './DiagnosisContextPanel.svelte';
import type { Application, DiagnosisSnapshot, Resource } from '../../lib/api';

let component: ReturnType<typeof mount>;
afterEach(async () => {
  if (component) await unmount(component);
  document.body.innerHTML = '';
  vi.restoreAllMocks();
});

function resource(id: string, kind: string, name: string): Resource {
  return {
    id,
    scope_id: 'scope',
    kind,
    schema_version: 1,
    name,
    status: 'active',
    labels: {},
    config: {},
    created_at: '2026-12-01T00:00:00Z',
    updated_at: '2026-12-01T00:00:00Z'
  };
}

function application(id: string, name: string): Application {
  return {
    id,
    project_id: 'project',
    name,
    description: '',
    icon: '',
    runtime_kind: 'container',
    status: 'active',
    labels: {},
    critical: false,
    technical_owner_ids: [],
    operations_owner_ids: [],
    instances: [],
    dependencies: [],
    relations: [],
    created_at: '2026-12-01T00:00:00Z',
    updated_at: '2026-12-01T00:00:00Z'
  };
}

function mountPanel(props: {
  targets: Resource[];
  applications: Application[];
  targetIds: string[];
  applicationIds: string[];
  snapshot?: DiagnosisSnapshot | null;
}) {
  component = mount(DiagnosisContextPanel, {
    target: document.body,
    props: {
      diagnosisSnapshot: props.snapshot ?? null,
      diagnosisTargets: props.targets,
      diagnosisApplications: props.applications,
      diagnosisApplicationIds: props.applicationIds,
      diagnosisTargetIds: props.targetIds,
      diagnosisContextTab: 'context',
      toggleDiagnosisContext: () => {},
      toggleDiagnosisApplication: () => {},
      contextUsage: { used: 0, total: 0 },
      resourceIcon: () => 'lucide:Circle',
      resourceSchemaName: (kind: string) => kind,
      scopeName: () => '平台',
      scopeType: () => 'platform',
      applicationProjectName: () => '默认项目',
      applicationScopeType: () => 'project',
      diagnosisActiveCausalChain: () => null,
      diagnosisCausalNodes: () => [],
      diagnosisCausalEvidenceIDs: () => [],
      scrollToDiagnosisEvidence: () => {},
      diagnosisEvidenceTimeline: () => [],
      diagnosisEvidenceSourceTools: () => [],
      diagnosisEvidenceSummary: () => '',
      diagnosisResourceName: () => '未知资源',
      formatDate: () => '—'
    }
  });
  flushSync();
}

it('renders the context list inside a scroll container so long lists stay reachable', () => {
  mountPanel({
    targets: [resource('r1', 'Host', '主机一')],
    applications: [application('a1', '应用一')],
    targetIds: ['r1'],
    applicationIds: ['a1']
  });

  const scroll = document.querySelector<HTMLElement>(
    '.diagnosis-context-scroll'
  );
  expect(scroll).not.toBeNull();
  // 应用与资源列表都应位于滚动容器内
  const applicationList = document.querySelector('[aria-label="可选应用"]');
  const resourceList = document.querySelector('[aria-label="运行时 可选资源"]');
  expect(applicationList).not.toBeNull();
  expect(resourceList).not.toBeNull();
  expect(scroll!.contains(applicationList!)).toBe(true);
  expect(scroll!.contains(resourceList!)).toBe(true);
});

it('groups resources by domain with selection counts and collapsible groups', () => {
  mountPanel({
    targets: [
      resource('r1', 'Host', '主机一'),
      resource('r2', 'PostgreSQL', '主库'),
      resource('r3', 'MySQL', '从库'),
      resource('r4', 'Kubernetes', '集群一')
    ],
    applications: [],
    targetIds: ['r2'],
    applicationIds: []
  });

  const groups = [
    ...document.querySelectorAll<HTMLElement>('.diagnosis-resource-group')
  ];
  const names = groups.map(
    (group) =>
      group.querySelector('.diagnosis-resource-group-name strong')?.textContent
  );
  // 按域分组：运行时（Host+Kubernetes）、数据库（PostgreSQL+MySQL）
  expect(names).toEqual(['运行时', '数据库']);
  // 组默认展开
  expect(groups.every((group) => group.hasAttribute('open'))).toBe(true);

  // 已选资源计入组头
  const databaseGroup = groups.find(
    (group) =>
      group.querySelector('.diagnosis-resource-group-name strong')
        ?.textContent === '数据库'
  );
  expect(databaseGroup!.querySelector('summary')?.textContent).toContain(
    '已选 1 / 2'
  );

  // 单组可折叠：点击组头后 open 状态翻转
  databaseGroup!
    .querySelector('summary')!
    .dispatchEvent(
      new MouseEvent('click', { bubbles: true, cancelable: true })
    );
  flushSync();
  expect(databaseGroup!.hasAttribute('open')).toBe(false);

  // 折叠不影响其他组
  const runtimeGroup = groups.find(
    (group) =>
      group.querySelector('.diagnosis-resource-group-name strong')
        ?.textContent === '运行时'
  );
  expect(runtimeGroup!.hasAttribute('open')).toBe(true);
  expect(document.body.textContent).toContain('集群一');
});

it('shows empty hints when there are no applications or resources', () => {
  mountPanel({
    targets: [],
    applications: [],
    targetIds: [],
    applicationIds: []
  });

  expect(document.body.textContent).toContain('当前项目没有可用于诊断的应用。');
  expect(document.body.textContent).toContain(
    '当前作用域没有可用于诊断的活动资源。'
  );
  expect(document.querySelector('.diagnosis-resource-group')).toBeNull();
});

it('shows actual resource read results without requiring every target to be read', () => {
  mountPanel({
    targets: [
      resource('r1', 'Host', '主机一'),
      resource('r2', 'PostgreSQL', '数据库一')
    ],
    applications: [],
    targetIds: ['r1', 'r2'],
    applicationIds: [],
    snapshot: {
      session: {
        id: 'session-1',
        scope_id: 'scope',
        status: 'succeeded',
        title: '诊断',
        error_code: '',
        error_message: '',
        started_at: '',
        created_at: '',
        updated_at: ''
      },
      targets: [],
      messages: [],
      evidence: [],
      runs: [
        {
          id: 'run-1',
          session_id: 'session-1',
          sequence: 1,
          status: 'succeeded',
          started_at: '',
          target_states: [
            {
              resource_id: 'r1',
              status: 'context_loaded',
              tool_calls: 1,
              evidence_ids: ['evidence-1']
            },
            { resource_id: 'r2', status: 'not_checked', tool_calls: 0 }
          ]
        }
      ],
      causal_chains: []
    }
  });

  expect(document.body.textContent).toContain('1 / 2 个本轮对象已加载或读取');
  expect(document.body.textContent).toContain('已加载上下文');
  expect(document.body.textContent).toContain('尚未读取');
});
