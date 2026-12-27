import { afterEach, expect, it, vi } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import SkillRegistryPage from './SkillRegistryPage.svelte';
import SkillImportDialog from './SkillImportDialog.svelte';
import { api, type SkillCatalogItem } from '../../lib/api';

let component: ReturnType<typeof mount>;
function mockSkillPages(skills: SkillCatalogItem[]) {
  vi.spyOn(api, 'skills').mockImplementation(
    async (_scope, _query, tags = [], page = 1, pageSize = 20) => {
      const matching =
        tags.length && tags.length !== 5
          ? skills.filter((skill) =>
              tags.some((tag) => skill.tags.includes(tag))
            )
          : skills;
      return {
        items: matching.slice((page - 1) * pageSize, page * pageSize),
        total: matching.length,
        has_more: page * pageSize < matching.length,
        next: page * pageSize < matching.length ? String(page + 1) : null
      };
    }
  );
}
afterEach(async () => {
  if (component) await unmount(component);
  document.body.innerHTML = '';
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it.each([undefined, '', 'Existing skill description.'])(
  'initializes description and its required marker without replacing existing value %s',
  (description) => {
    vi.stubGlobal(
      'ResizeObserver',
      class {
        observe() {}
        disconnect() {}
      }
    );
    Object.defineProperty(HTMLDialogElement.prototype, 'showModal', {
      configurable: true,
      value: vi.fn()
    });
    Object.defineProperty(HTMLDialogElement.prototype, 'close', {
      configurable: true,
      value: vi.fn()
    });
    vi.spyOn(api, 'skillToolCatalog').mockResolvedValue({
      items: [],
      total: 0,
      has_more: false,
      next: null
    });
    component = mount(SkillImportDialog, {
      target: document.body,
      props: {
        create: description === undefined,
        scopeId: 'scope',
        scopes: [{ id: 'scope', name: '平台', type: 'platform' }],
        onCancel: () => {},
        workspace:
          description === undefined
            ? null
            : {
                key: 'existing',
                title: '编辑技能',
                scopeId: 'scope',
                files: [
                  {
                    path: 'SKILL.md',
                    content: btoa(
                      `---\nname: existing-skill\ndescription: ${JSON.stringify(description)}\n---\n`
                    )
                  }
                ]
              }
      }
    });
    flushSync();
    const expected =
      description ?? '描述此技能能做什么，以及应在什么任务或场景下使用。';
    expect(
      document.querySelector<HTMLInputElement>('[aria-label="技能描述"]')?.value
    ).toBe(expected);
    expect(
      document.querySelector<HTMLTextAreaElement>(
        '[aria-label="SKILL.md 内容"]'
      )?.value
    ).toContain(`description: ${JSON.stringify(expected)}`);
    expect(
      document.querySelector('.skill-form-description .required-mark')
        ?.textContent
    ).toBe('*');
  }
);

it('filters skills by any selected quick tag and restores all when cleared', async () => {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
  );
  const testSkills: SkillCatalogItem[] = [
    {
      id: 'diagnostic-skill',
      scope_id: 'scope',
      name: '诊断技能',
      description: '诊断',
      source: 'user',
      status: 'active',
      default_version_id: '',
      maintainer: '',
      tags: ['诊断']
    },
    {
      id: 'maintenance-skill',
      scope_id: 'scope',
      name: '维护技能',
      description: '维护',
      source: 'user',
      status: 'active',
      default_version_id: '',
      maintainer: '',
      tags: ['维护']
    },
    {
      id: 'report-skill',
      scope_id: 'scope',
      name: '报告技能',
      description: '报告',
      source: 'user',
      status: 'active',
      default_version_id: '',
      maintainer: '',
      tags: ['报告']
    }
  ];
  mockSkillPages(testSkills);
  component = mount(SkillRegistryPage, {
    target: document.body,
    props: {
      skills: testSkills,
      scopeId: 'scope',
      scopeName: () => '平台',
      manageScopes: [],
      onNotice: () => {},
      onError: () => {}
    }
  });
  flushSync();

  const filter = (tag: string) =>
    [
      ...document.querySelectorAll<HTMLButtonElement>(
        '[aria-label="技能用途筛选"] button'
      )
    ].find((button) => button.textContent?.trim().startsWith(tag))!;
  const visibleRows = () =>
    [
      ...document.querySelectorAll(
        'tbody tr:not(.expandable-table-details-row)'
      )
    ].map((row) => row.textContent ?? '');

  await vi.waitFor(() => expect(visibleRows()).toHaveLength(3));
  expect(filter('诊断').textContent).toContain('1');
  expect(filter('巡检').textContent).toContain('0');
  filter('诊断').click();
  filter('维护').click();
  filter('巡检').click();
  filter('监控').click();
  filter('优化').click();
  flushSync();
  await vi.waitFor(() => expect(visibleRows()).toHaveLength(3));
  expect(visibleRows()).toHaveLength(3);

  filter('巡检').click();
  filter('监控').click();
  filter('优化').click();
  flushSync();
  await vi.waitFor(() => expect(visibleRows()).toHaveLength(2));
  expect(visibleRows().join(' ')).toContain('诊断技能');
  expect(visibleRows().join(' ')).toContain('维护技能');
  expect(visibleRows().join(' ')).not.toContain('报告技能');

  filter('诊断').click();
  filter('维护').click();
  flushSync();
  await vi.waitFor(() => expect(visibleRows()).toHaveLength(3));
});

it('keeps imported package tags when selecting an existing skill target', async () => {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      disconnect() {}
    }
  );
  Object.defineProperty(HTMLDialogElement.prototype, 'showModal', {
    configurable: true,
    value: vi.fn()
  });
  Object.defineProperty(HTMLDialogElement.prototype, 'close', {
    configurable: true,
    value: vi.fn()
  });
  vi.spyOn(api, 'previewSkillImport').mockResolvedValue({
    total: 1,
    has_more: false,
    next: null,
    items: [
      {
        root: '.',
        document: {
          frontmatter: {
            name: 'imported-skill',
            description: '导入说明',
            metadata: { version: '1.0.0', tags: 'fresh' },
            fields: {}
          },
          body: '',
          content_sha256: 'hash'
        },
        files: [],
        issues: [],
        sha256: 'hash'
      }
    ]
  });
  vi.spyOn(api, 'skills').mockResolvedValue({
    total: 1,
    has_more: false,
    next: null,
    items: [
      {
        id: 'existing',
        scope_id: 'scope',
        name: 'existing-skill',
        description: '已有技能',
        source: 'user',
        status: 'active',
        default_version_id: 'version',
        maintainer: '',
        tags: ['stale']
      } as SkillCatalogItem
    ]
  });
  component = mount(SkillImportDialog, {
    target: document.body,
    props: {
      scopeId: 'scope',
      scopes: [{ id: 'scope', name: '平台', type: 'platform' }],
      onCancel: () => {}
    }
  });
  const input = document.querySelector<HTMLInputElement>(
    '[aria-label="选择技能包"]'
  )!;
  Object.defineProperty(input, 'files', {
    configurable: true,
    value: [new File(['skill'], 'SKILL.md', { type: 'text/markdown' })]
  });
  input.dispatchEvent(new Event('change', { bubbles: true }));
  flushSync();
  [...document.querySelectorAll<HTMLButtonElement>('button')]
    .find((button) => button.textContent?.trim() === '校验并预览')
    ?.click();
  await vi.waitFor(() =>
    expect(document.body.textContent).toContain('imported-skill')
  );
  document
    .querySelector<HTMLButtonElement>('[aria-label="导入方式 ."]')!
    .click();
  flushSync();
  [...document.querySelectorAll<HTMLButtonElement>('button')]
    .find((button) => button.textContent?.trim() === '新增版本：existing-skill')
    ?.click();
  flushSync();
  const tags = document.querySelector('[aria-label="技能标签 ."]');
  expect(tags?.textContent).toContain('fresh');
  expect(tags?.textContent).not.toContain('stale');
});

it('keeps the total visible skill count on a partial last page', async () => {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
  );
  const skills: SkillCatalogItem[] = Array.from({ length: 21 }, (_, i) => ({
    id: `skill-${i}`,
    name: `技能 ${i}`,
    scope_id: 'scope',
    description: '',
    source: 'user',
    status: 'active',
    default_version_id: '',
    maintainer: '',
    tags: []
  }));
  mockSkillPages(skills);
  component = mount(SkillRegistryPage, {
    target: document.body,
    props: {
      skills,
      scopeId: 'scope',
      scopeName: () => '平台',
      manageScopes: [],
      onNotice: vi.fn(),
      onError: vi.fn()
    }
  });
  const title = () =>
    document.querySelector('.skill-list-title > small')?.textContent;
  await vi.waitFor(() => expect(title()).toBe('21 个可见技能'));
  Array.from(document.querySelectorAll('button'))
    .find((button) => button.textContent?.trim() === '下一页')
    ?.click();
  await vi.waitFor(() =>
    expect(document.querySelector('tbody')?.textContent).toContain('技能 20')
  );
  expect(title()).toBe('21 个可见技能');
  skills.pop();
  document
    .querySelector<HTMLButtonElement>('[aria-label="刷新技能列表"]')
    ?.click();
  await vi.waitFor(() => expect(title()).toBe('20 个可见技能'));
  await vi.waitFor(() =>
    expect(document.querySelector('tbody')?.textContent).toContain('技能 19')
  );
});

it('confirms eligible skills only and retains failed selections for retry', async () => {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
  );
  for (const method of ['showModal', 'close']) {
    Object.defineProperty(HTMLDialogElement.prototype, method, {
      configurable: true,
      value: vi.fn()
    });
  }
  const skills: SkillCatalogItem[] = [
    'first',
    'second',
    'busy',
    'outside',
    'builtin'
  ].map((id) => ({
    id,
    name: id,
    scope_id: id === 'outside' ? 'other' : 'scope',
    description: '',
    source: id === 'builtin' ? 'built-in' : 'user',
    status: 'active',
    default_version_id: '',
    maintainer: '',
    tags: [],
    reference_count: id === 'busy' ? 1 : 0
  }));
  mockSkillPages(skills);
  const refs = vi.spyOn(api, 'capabilityReferences').mockResolvedValue([]);
  const remove = vi.spyOn(api, 'deleteSkill').mockImplementation(async (id) => {
    if (id === 'second') throw new Error('无法删除');
    skills.splice(
      skills.findIndex((item) => item.id === id),
      1
    );
  });
  const onError = vi.fn();
  component = mount(SkillRegistryPage, {
    target: document.body,
    props: {
      skills,
      scopeId: 'scope',
      scopeName: () => '平台',
      manageScopes: [{ id: 'scope', name: '平台', type: 'platform' }],
      onNotice: vi.fn(),
      onError
    }
  });
  const button = (label: string) =>
    Array.from(document.querySelectorAll('button')).find(
      (item) => item.textContent?.trim() === label
    );
  const checks = () =>
    Array.from(
      document.querySelectorAll<HTMLInputElement>('tbody input[type=checkbox]')
    );
  await vi.waitFor(() => expect(checks()).toHaveLength(5));
  expect(button('删除技能')?.disabled).toBe(true);
  document
    .querySelector<HTMLInputElement>('thead input[type=checkbox]')
    ?.click();
  flushSync();
  expect(checks().map((input) => input.checked)).toEqual([
    true,
    true,
    false,
    false,
    false
  ]);
  button('删除技能')?.click();
  flushSync();
  expect(button('确认删除')?.disabled).toBe(true);
  expect(remove).not.toHaveBeenCalled();
  const confirmation = document.querySelector<HTMLInputElement>(
    '.delete-confirmation-field input'
  );
  if (!confirmation) throw new Error('缺少确认输入框');
  confirmation.value = '删除 2 个技能';
  confirmation.dispatchEvent(new Event('input', { bubbles: true }));
  flushSync();
  button('确认删除')?.click();
  await vi.waitFor(() =>
    expect(onError).toHaveBeenCalledWith(
      expect.stringContaining('已删除 1 项，1 项删除失败')
    )
  );
  expect(refs.mock.calls).toEqual([
    ['skills', 'first'],
    ['skills', 'second']
  ]);
  expect(remove.mock.calls).toEqual([['first'], ['second']]);
  expect(checks().map((input) => input.checked)).toEqual([
    true,
    false,
    false,
    false
  ]);
});

it.each([
  { canManage: true, count: 3 },
  { canManage: false, count: 3 },
  { canManage: true, count: 0 },
  { canManage: false, count: 0 }
])(
  'shows $count references with management permission $canManage',
  async ({ canManage, count }) => {
    vi.stubGlobal(
      'ResizeObserver',
      class {
        observe() {}
        unobserve() {}
        disconnect() {}
      }
    );
    Object.defineProperty(HTMLDialogElement.prototype, 'showModal', {
      configurable: true,
      value: vi.fn()
    });
    Object.defineProperty(HTMLDialogElement.prototype, 'close', {
      configurable: true,
      value: vi.fn()
    });
    const references = vi
      .spyOn(api, 'capabilityReferences')
      .mockResolvedValue([
        { kind: 'inspection_task', id: 'task', name: '每日巡检' }
      ]);
    const databaseSkill: SkillCatalogItem = {
      scope_id: 'scope',
      id: 'database',
      name: '数据库技能',
      description: '检查',
      source: 'user',
      status: 'active',
      default_version_id: '',
      maintainer: '',
      tags: [],
      reference_count: count
    };
    mockSkillPages([databaseSkill]);
    component = mount(SkillRegistryPage, {
      target: document.body,
      props: {
        skills: [databaseSkill],
        scopeId: 'scope',
        scopeName: () => '平台',
        manageScopes: canManage
          ? [{ id: 'scope', name: '平台', type: 'platform' }]
          : [],
        onNotice: () => {},
        onError: () => {}
      }
    });
    await vi.waitFor(() =>
      expect(document.body.textContent).toContain('数据库技能')
    );
    expect(document.body.textContent).toContain('引用');
    const referenceColumn = Array.from(
      document.querySelectorAll('thead th')
    ).findIndex((header) => header.textContent?.trim() === '引用');
    expect(
      document
        .querySelector(
          `tbody tr:not(.expandable-table-details-row) td:nth-child(${referenceColumn + 1})`
        )
        ?.textContent?.trim()
    ).toBe(String(count));
    const button = document.querySelector<HTMLButtonElement>(
      '[aria-label="查看 数据库技能 的引用"]'
    );
    if (!canManage) {
      expect(button).toBeNull();
      expect(references).not.toHaveBeenCalled();
      return;
    }
    expect(button?.textContent).toBe(String(count));
    button!.click();
    await vi.waitFor(() =>
      expect(document.body.textContent).toContain('每日巡检')
    );
    expect(references).toHaveBeenCalledWith('skills', 'database');
  }
);

it('loads object-grouped tool documentation while editing a skill', async () => {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
  );
  Object.defineProperty(HTMLDialogElement.prototype, 'showModal', {
    configurable: true,
    value: vi.fn()
  });
  Object.defineProperty(HTMLDialogElement.prototype, 'close', {
    configurable: true,
    value: vi.fn()
  });
  const version = {
    id: 'version',
    skill_id: 'database',
    version: 1,
    document: {
      frontmatter: {
        name: 'database',
        description: '检查数据库',
        fields: {}
      },
      body: '检查说明',
      content_sha256: 'hash'
    },
    content_sha256: 'hash',
    origin: 'user',
    issues: [],
    files: [{ path: 'SKILL.md', size: 12, sha256: 'hash' }],
    status: 'draft',
    created_at: '2026-11-25T00:00:00Z'
  };
  const databaseSkill: SkillCatalogItem = {
    scope_id: 'scope',
    id: 'database',
    name: '数据库技能',
    description: '检查',
    source: 'user',
    status: 'active',
    default_version_id: 'version',
    maintainer: '',
    tags: []
  };
  mockSkillPages([databaseSkill]);
  vi.spyOn(api, 'skillVersions').mockResolvedValue([version]);
  vi.spyOn(api, 'skillVersion').mockResolvedValue(version);
  vi.spyOn(api, 'capabilityReferences').mockResolvedValue([]);
  vi.spyOn(api, 'skillFile').mockResolvedValue({
    arrayBuffer: async () =>
      new TextEncoder().encode(
        '---\nname: "数据库技能"\ndescription: "检查数据库"\nmetadata:\n  objects: "Application, MCP·mcp-1"\n---\n\n检查说明'
      ).buffer
  } as Blob);
  const catalog = vi.spyOn(api, 'skillToolCatalog').mockResolvedValue({
    total: 1,
    has_more: false,
    next: null,
    items: [
      {
        object: 'Application',
        tools: [
          {
            name: 'postgresql_query',
            short_description: '执行只读查询',
            description:
              '简短描述：执行只读查询\n\n出参说明：返回查询行\n\n使用方法：提供只读 SQL。',
            input_schema: {
              required: ['query'],
              properties: {
                query: {
                  type: 'string',
                  description: '只读 SQL 查询语句',
                  maxLength: 1000
                }
              }
            },
            read_only: true
          }
        ]
      }
    ]
  });
  const discovered = vi.spyOn(api, 'discoverMCP').mockResolvedValue({
    id: 'snapshot',
    server_resource_id: 'mcp-1',
    scope_id: 'scope',
    protocol_version: '2025-03-26',
    server_name: '订单 MCP',
    server_version: '1',
    content_hash: 'hash',
    tools: [
      {
        name: 'orders_lookup',
        description: '查询订单状态。',
        input_schema: { properties: { order_id: { type: 'string' } } }
      }
    ],
    status: 'succeeded',
    created_at: '2026-11-25T00:00:00Z',
    untrusted: true
  });
  component = mount(SkillRegistryPage, {
    target: document.body,
    props: {
      skills: [databaseSkill],
      resources: [
        {
          id: 'mcp-1',
          scope_id: 'scope',
          kind: 'MCP',
          schema_version: 1,
          name: '订单 MCP',
          status: 'active',
          labels: {},
          config: {},
          created_at: '2026-11-25T00:00:00Z',
          updated_at: '2026-11-25T00:00:00Z'
        }
      ],
      scopeId: 'scope',
      scopeName: () => '平台',
      manageScopes: [{ id: 'scope', name: '平台', type: 'platform' }],
      onNotice: () => {},
      onError: () => {}
    }
  });
  await vi.waitFor(() =>
    expect(document.body.textContent).toContain('数据库技能')
  );
  document
    .querySelector<HTMLButtonElement>('[aria-label="查看 数据库技能"]')!
    .click();
  await vi.waitFor(() =>
    expect(document.body.textContent).toContain('编辑技能')
  );
  [...document.querySelectorAll<HTMLButtonElement>('button')]
    .find((button) => button.textContent?.trim() === '编辑技能')
    ?.click();
  await vi.waitFor(() =>
    expect(document.body.textContent).toContain('工具速览')
  );
  expect(catalog).toHaveBeenCalled();
  expect(document.body.textContent).toContain('Application');
  expect(document.body.textContent).toContain('属性');
  expect(document.body.textContent).toContain('允许工具');
  expect(document.body.textContent).toContain('许可类型');
  expect(
    document.querySelector<HTMLInputElement>('[aria-label="许可类型"]')?.value
  ).toBe('MIT');
  expect(
    document.querySelector<HTMLInputElement>('[aria-label="允许工具"]')?.value
  ).toBe('');
  await vi.waitFor(() => expect(discovered).toHaveBeenCalledWith('mcp-1'));
  expect(document.body.textContent).toContain('执行只读查询');
  expect(document.body.textContent).toContain('动态工具 · 订单 MCP');
  expect(document.body.textContent).toContain('查询订单状态');
  const tool = document.querySelector<HTMLDetailsElement>('.skill-tool-item');
  expect(tool?.open).toBe(false);
  tool?.querySelector('summary')?.click();
  flushSync();
  expect(document.body.textContent).toContain('出参说明');
  expect(document.body.textContent).toContain('只读 SQL 查询语句');
  expect(document.body.textContent).toContain('必填');
  expect(document.body.textContent).toContain('最长：1000');
  expect(document.body.textContent).toContain('完整输入 Schema');
});
