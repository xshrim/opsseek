import { collection } from './collection';
import { expect, test, type Locator, type Page } from '@playwright/test';

const ids = {
  platform: 'scope-platform',
  team: 'scope-team',
  project: 'scope-project',
  provider: 'provider-1',
  skill: 'skill-1',
  session: 'diagnosis-session'
};

const user = {
  id: 'user-1',
  username: 'acceptance-admin',
  email: 'admin@example.test',
  name: '验收管理员',
  status: 'active',
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z'
};

async function pageData(
  page: Page,
  requireLogin = false,
  platformAdmin = false
) {
  const build = {
    version: 'test',
    commit: 'test',
    build_time: user.created_at
  };
  await page.route('**/health/live', (route) => route.fulfill({ json: build }));
  await page.route('**/health/ready', (route) =>
    route.fulfill({
      json: {
        ...build,
        status: 'ready',
        service: 'opsseek',
        timestamp: user.created_at,
        checks: { postgres: { status: 'up' } }
      }
    })
  );
  let authenticated = !requireLogin;
  let preferences = {
    theme: 'auto',
    sidebar_mode: 'fixed',
    sidebar_collapsed: false,
    page_size: 20,
    auto_load_more: false
  };
  return page.route('**/api/v1/**', async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const path = url.pathname;
    const json = (body: unknown, status = 200) =>
      route.fulfill({
        status,
        contentType: 'application/json',
        body: JSON.stringify(body)
      });
    if (path.endsWith('/notification-summary'))
      return json({
        channels: 0,
        active_channels: 0,
        tested_channels: 0,
        healthy_channels: 0,
        rules: 0,
        active_rules: 0,
        deliveries: { completed: 0, succeeded: 0 }
      });
    if (path.endsWith('/notification-access')) {
      const scopes = [ids.platform, ids.team, ids.project];
      return json({
        'notification:read': scopes,
        'notification:delivery:read': scopes,
        'notification:rule:manage': platformAdmin ? scopes : [],
        'notification:channel:manage': platformAdmin ? scopes : [],
        'notification:channel:use': platformAdmin ? scopes : [],
        'notification:test': platformAdmin ? scopes : [],
        'notification:retry': platformAdmin ? scopes : []
      });
    }
    if (path.endsWith('/auth/bootstrap')) return json({ required: false });
    if (path.endsWith('/auth/me/context'))
      return json({
        platform_admin: platformAdmin,
        platform_role: platformAdmin
      });
    if (path.endsWith('/auth/me'))
      return authenticated
        ? json(user)
        : json({ code: 'invalid_session' }, 401);
    if (path.endsWith('/auth/login')) {
      authenticated = true;
      return json(user);
    }
    if (path.endsWith('/auth/logout')) return json({}, 204);
    if (path.endsWith('/auth/me/preferences')) {
      if (request.method() === 'PATCH') {
        preferences = { ...preferences, ...request.postDataJSON() };
      }
      return json(preferences);
    }
    if (path.endsWith('/platform'))
      return json({
        id: 'platform-1',
        scope: { id: ids.platform, type: 'platform', status: 'active' },
        name: '验收平台',
        code: 'acceptance',
        status: 'active',
        created_at: user.created_at,
        updated_at: user.updated_at
      });
    if (path.endsWith('/teams/') && request.method() === 'POST') {
      const body = JSON.parse(request.postData() || '{}');
      return json(
        {
          id: 'team-created',
          platform_id: 'platform-1',
          scope: {
            id: 'scope-team-created',
            type: 'team',
            parent_id: ids.platform,
            status: 'active'
          },
          name: body.name,
          description: body.description,
          icon: body.icon,
          labels: body.labels ?? {},
          status: 'active',
          created_at: user.created_at,
          updated_at: user.updated_at
        },
        201
      );
    }
    if (path.endsWith('/teams/'))
      return json({
        items: [
          {
            id: 'team-1',
            platform_id: 'platform-1',
            scope: {
              id: ids.team,
              type: 'team',
              parent_id: ids.platform,
              status: 'active'
            },
            name: '平台工程',
            description: '平台基础设施团队',
            icon: 'lucide:UsersRound',
            labels: {},
            status: 'active',
            created_at: user.created_at,
            updated_at: user.updated_at
          }
        ],
        total: 1,
        has_more: false,
        next: null
      });
    if (path.endsWith('/workspace'))
      return json({
        summary: {
          project_id: 'project-1',
          applications: 0,
          instances: 0,
          resources: 0,
          dependencies: 0,
          events: 0
        },
        resources: [],
        events: [],
        applications: []
      });
    if (path.includes('/projects'))
      return json({
        items: [
          {
            id: 'project-1',
            platform_id: 'platform-1',
            team_id: 'team-1',
            scope: {
              id: ids.project,
              type: 'project',
              parent_id: ids.team,
              status: 'active'
            },
            name: '支付服务',
            code: 'payments',
            importance_level: 'P1',
            icon: 'lucide:FolderKanban',
            labels: {},
            source: 'manual',
            source_config: {},
            summary: {
              applications: 0,
              applications_healthy: 0,
              instances: 0,
              instances_healthy: 0,
              resources: 0,
              events: 0,
              dependencies: 0
            },
            status: 'active',
            created_at: user.created_at,
            updated_at: user.updated_at
          }
        ],
        total: 1,
        has_more: false,
        next: null
      });
    if (path.endsWith('/resources/schemas')) return json(collection([]));
    if (
      path.endsWith('/engines') ||
      path.endsWith('/engine-bindings') ||
      path.endsWith('/engine-capability-terms')
    )
      return json(collection([]));
    if (path.includes('/connection-tests/latest'))
      return json({ code: 'not_found' }, 404);
    if (path.endsWith('/resources'))
      return json({ items: [], total: 0, has_more: false, next: null });
    if (path.endsWith('/providers'))
      return json({
        items: [
          {
            id: ids.provider,
            scope_id: ids.platform,
            name: 'Test Provider',
            status: 'active',
            config: {
              provider_type: 'openai_compatible',
              base_url: 'https://llm.test',
              models: [{ name: 'test-model', context_window: 8192, tags: [] }]
            }
          }
        ]
      });
    if (path.endsWith('/diagnosis-options'))
      return json({
        skills: [
          { id: 'db', name: '数据库核查', tags: [], description: '检查数据库' }
        ],
        experts: [],
        expert_groups: []
      });
    if (path.endsWith('/providers/available')) return json(collection([]));
    if (path.endsWith('/skills'))
      return json({
        items: [
          {
            id: ids.skill,
            scope_id: ids.platform,
            name: 'Default Diagnostic',
            identifier: 'default-diagnostic',
            tags: [],
            maintainer: 'OpsSeek',
            status: 'active'
          }
        ],
        total: 1,
        has_more: false,
        next: null
      });
    if (path.endsWith('/experts'))
      return json({
        items: [
          {
            id: 'expert-1',
            scope_id: ids.platform,
            name: 'Default Diagnostic',
            tags: [],
            description: 'test',
            config: {},
            status: 'active'
          }
        ],
        total: 1,
        has_more: false,
        next: null
      });
    if (path.endsWith('/expert-groups'))
      return json({ items: [], total: 0, has_more: false, next: null });
    if (path.includes('/experts/') && path.endsWith('/versions'))
      return json(
        collection([
          {
            id: 'expert-version-1',
            expert_id: 'expert-1',
            version: 1,
            config: {
              version: 1,
              instruction: 'return JSON',
              enabled: true
            },
            status: 'published',
            created_at: user.created_at
          }
        ])
      );
    if (path.includes('/provider-bindings')) return json(collection([]));
    const skillVersion = {
      id: 'skill-version-1',
      skill_id: ids.skill,
      version: 1,
      origin: 'test',
      status: 'published',
      document: {
        frontmatter: {
          name: 'Default Diagnostic',
          description: 'test',
          metadata: {},
          fields: {}
        },
        body: '# Diagnostic',
        content_sha256: 'hash'
      },
      files: [{ path: 'SKILL.md', size: 12, sha256: 'hash' }],
      issues: [],
      created_at: user.created_at
    };
    if (path.includes('/skills/') && path.endsWith('/versions'))
      return json(collection([skillVersion]));
    if (path.endsWith('/skill-versions/skill-version-1'))
      return json(skillVersion);
    if (path.endsWith('/skill-versions/skill-version-1/file'))
      return route.fulfill({
        body: '# Diagnostic',
        contentType: 'application/octet-stream'
      });
    if (path.includes('/diagnosis-sessions/') && path.endsWith('/events'))
      return route.fulfill({
        status: 200,
        contentType: 'text/event-stream',
        body: ''
      });
    if (path.endsWith('/diagnosis-sessions'))
      return json(
        collection([
          {
            id: ids.session,
            scope_id: ids.project,
            title: '支付服务诊断',
            status: 'succeeded',
            question: '检查健康状态',
            created_at: user.created_at,
            updated_at: user.updated_at
          }
        ])
      );
    if (path.includes('/diagnosis-sessions/'))
      return json({
        session: {
          id: ids.session,
          scope_id: ids.project,
          title: '支付服务诊断',
          status: 'succeeded',
          question: '检查健康状态',
          created_at: user.created_at,
          updated_at: user.updated_at
        },
        targets: [],
        messages: [],
        plan: [],
        events: [],
        evidence: [],
        runs: [
          {
            id: 'diagnosis-run',
            sequence: 1,
            status: 'succeeded',
            started_at: user.created_at,
            target_states: [
              { resource_id: 'resource-1', status: 'succeeded', tool_calls: 1 }
            ]
          }
        ],
        causal_chains: [],
        report: null
      });
    if (path.endsWith('/users/') && request.method() === 'POST') {
      const body = JSON.parse(request.postData() || '{}');
      return json(
        {
          user: {
            ...user,
            id: body.id,
            name: body.name || body.id,
            email: body.email,
            phone: body.phone,
            can_manage: true
          },
          bindings: [],
          one_time_password: 'GeneratedPassword123!'
        },
        201
      );
    }
    if (path.endsWith('/users/'))
      return json(
        collection([
          { ...user, can_manage: false },
          {
            ...user,
            id: 'user-2',
            username: 'payment-owner',
            email: 'owner@example.test',
            name: '支付负责人',
            can_manage: true
          }
        ])
      );
    if (path.endsWith('/groups/'))
      return json(
        collection([
          {
            id: 'group-1',
            scope_id: ids.team,
            name: '平台工程成员',
            member_ids: ['user-2'],
            description: '平台工程团队',
            status: 'active',
            created_at: user.created_at,
            updated_at: user.updated_at
          }
        ])
      );
    if (path.endsWith('/groups/group-1/members'))
      return json(
        collection([
          {
            group_id: 'group-1',
            user_id: 'user-2',
            created_at: user.created_at
          }
        ])
      );
    if (path.endsWith('/roles/'))
      return json(
        collection([
          {
            id: 'role-team-owner',
            name: 'TeamOwner',
            scope_type: 'team',
            builtin: true,
            permissions: ['organization:read', 'member:grant', 'project:manage']
          },
          {
            id: 'role-platform-viewer',
            name: 'PlatformViewer',
            scope_type: 'platform',
            builtin: true,
            permissions: ['organization:read', 'resource:read']
          },
          {
            id: 'role-team-viewer',
            name: 'TeamViewer',
            scope_type: 'team',
            builtin: true,
            permissions: ['organization:read', 'resource:read']
          },
          {
            id: 'role-project-viewer',
            name: 'ProjectViewer',
            scope_type: 'project',
            builtin: true,
            permissions: ['organization:read', 'resource:read']
          }
        ])
      );
    if (path.endsWith('/role-bindings/'))
      return json(
        collection([
          {
            id: 'binding-1',
            subject_type: 'user',
            subject_id: 'user-2',
            role_id: 'role-team-owner',
            role_name: 'TeamOwner',
            scope_id: ids.team,
            scope_type: 'team',
            created_at: user.created_at
          }
        ])
      );
    if (
      path.endsWith('/resource-roles/') ||
      path.endsWith('/resource-role-bindings/')
    )
      return json(collection([]));
    if (path.endsWith('/inspection-tasks') && request.method() === 'POST')
      return json(
        {
          id: 'task-1',
          scope_id: ids.platform,
          name: 'Hourly health',
          description: '输出生产资源状态报告',
          cron: '0 * * * *',
          timezone: 'UTC',
          status: 'active',
          target_resource_ids: [],
          target_application_ids: [],

          expert_id: '',
          expert_group_id: '',
          skill_id: '',
          notification_mode: 'none',
          timeout: 120000000000,
          retries: 1,
          max_tool_calls: 12,
          max_tokens: 20000
        },
        201
      );
    if (path.endsWith('/notification-channels') && request.method() === 'POST')
      return json(
        {
          id: 'channel-1',
          scope_id: ids.platform,
          name: 'Incident webhook',
          kind: 'webhook',
          webhook_url: 'https://hooks.example.test/incident',
          status: 'active',
          labels: {}
        },
        201
      );
    if (path.includes('/inspection-tasks'))
      return json({ items: [], total: 0, has_more: false, next: null });
    if (path.includes('/inspection-runs'))
      return json({ items: [], total: null, has_more: false, next: null });
    if (path.includes('/inspection-events'))
      return json({ items: [], total: null, has_more: false, next: null });
    if (path.includes('/inspection-applications')) return json(collection([]));
    if (path.includes('/inspection-summary')) return json({});
    if (path.includes('/notification-channels'))
      return json({ items: [], total: 0, has_more: false, next: null });
    if (
      path.includes('/inspection-notification-rules/') &&
      path.includes('/notifications')
    )
      return json({ items: [], total: null, has_more: false, next: null });
    if (path.includes('/inspection-notification-rules'))
      return json({ items: [], total: 0, has_more: false, next: null });
    return json({}, 200);
  });
}

test('overview retains the bottom gap with empty resources and risks', async ({
  page
}) => {
  await pageData(page);
  await page.setViewportSize({ width: 1600, height: 1200 });
  await page.goto('/');
  await expect(page.locator('.resource-star-card .empty-state')).toBeVisible();
  await expect(page.locator('.empty-exceptions')).toBeVisible();
  await expect(
    page
      .locator('.runtime-health-card')
      .getByText('模型健康率', { exact: true })
  ).toBeVisible();
  await expect(page.locator('.score-table tbody tr')).toHaveCount(7);
  expect(
    await page
      .locator('.overview-bottom')
      .evaluate((el) => innerHeight - el.getBoundingClientRect().bottom)
  ).toBeCloseTo(24, 0);
});

test('overview and notification metrics follow the selected scope independently of search and pagination', async ({
  page
}) => {
  await pageData(page, false, true);
  await page.route('**/notification-summary?**', (route) => {
    const scope = new URL(route.request().url()).searchParams.get('scope_id');
    if (scope === ids.project) return route.fallback();
    return route.fulfill({
      json:
        scope === ids.team
          ? {
              channels: 5,
              active_channels: 4,
              tested_channels: 3,
              healthy_channels: 2,
              rules: 37,
              active_rules: 32,
              deliveries: { completed: 48, succeeded: 42 }
            }
          : {
              channels: 9,
              active_channels: 6,
              tested_channels: 4,
              healthy_channels: 3,
              rules: 97,
              active_rules: 53,
              deliveries: { completed: 120, succeeded: 114 }
            }
    });
  });
  await page.setViewportSize({ width: 1440, height: 768 });
  await page.goto('/');
  const rows = page.locator('.score-table tbody tr');
  await expect(rows.locator('td:first-child')).toHaveText([
    '健康应用',
    '实例可用性',
    '项目健康率',
    '巡检执行成功率',
    '通知成功率',
    '未处理事件',
    '活跃诊断会话'
  ]);
  const health = page.getByRole('progressbar', { name: '通知通道健康率' });
  await expect(health).toHaveAttribute('aria-valuenow', '75');
  await expect(health).toBeInViewport({ ratio: 1 });
  await expect(rows.nth(4)).toContainText('95%');
  await page.locator('.global-scope-trigger').click();
  await page
    .getByRole('button', { name: '切换到平台工程下的全部项目' })
    .click();
  await expect(rows.nth(4)).toContainText('87.5%');
  await expect(health).toHaveAttribute('aria-valuenow', '67');
  await page.getByRole('button', { name: '通知', exact: true }).click();
  const cards = page.getByRole('region', { name: '通知统计' });
  await expect(cards.locator('strong')).toHaveText([
    '5',
    '37',
    '87.5%',
    '2 次/小时'
  ]);
  await expect(cards.locator('small')).toHaveText([
    '4 个启用',
    '32 个生效',
    '近24小时成功 42 / 48',
    '近24小时共 48 次'
  ]);
  await page.getByLabel('搜索通知规则').fill('不存在');
  await expect(page.getByText('没有匹配的通知规则。')).toBeVisible();
  await expect(cards.locator('strong')).toHaveText([
    '5',
    '37',
    '87.5%',
    '2 次/小时'
  ]);
  await page.locator('.global-scope-trigger').click();
  await page.locator('.global-scope-project-option').first().click();
  await expect(cards.locator('strong')).toHaveText([
    '0',
    '0',
    '—',
    '0 次/小时'
  ]);
});

test('overview grows the middle row and fits risk projects to its height', async ({
  page
}) => {
  await pageData(page);
  await page.route('**/api/v1/projects?**', (route) =>
    route.fulfill({
      json: collection(
        Array.from({ length: 20 }, (_, i) => ({
          id: 'project-' + i,
          team_id: 'team-1',
          scope: {
            id: 'project-scope-' + i,
            type: 'project',
            parent_id: ids.team,
            status: 'active'
          },
          name: '支付项目 ' + i,
          code: 'project-' + i,
          status: 'active',
          labels: {},
          summary: {
            applications: 10,
            applications_healthy: 8,
            instances: 20,
            instances_healthy: 18,
            resources: 2,
            dependencies: 1,
            events: i + 1
          }
        }))
      )
    })
  );
  await page.route('**/api/v1/resources?**', (route) =>
    route.fulfill({
      json: collection(
        [
          'Redis',
          'Host',
          'MySQL',
          'PostgreSQL',
          'Docker',
          'Kafka',
          'Oracle'
        ].map((kind) => ({
          id: kind,
          name: kind,
          kind,
          scope_id: ids.team,
          form: 'Direct',
          config: {},
          status: 'active',
          labels: {}
        }))
      )
    })
  );
  await page.goto('/');
  const dashboard = page.locator('.overview-dashboard');
  await expect(dashboard.locator('.resource-orbit')).toBeVisible();
  await expect(dashboard.locator('.exception-row').first()).toContainText(
    '支付项目 19'
  );
  const rows = dashboard.locator('.exception-row');
  const sizes = async () =>
    dashboard.evaluate((el) => {
      const box = (name: string) =>
        el.querySelector(name)!.getBoundingClientRect();
      const orbit = box('.resource-orbit');
      const bottom = box('.overview-bottom');
      return {
        top: box('.overview-metrics').height,
        bottom: bottom.height,
        gap: innerHeight - bottom.bottom,
        middle: box('.overview-middle').height,
        orbit: orbit.width,
        distortion: Math.abs(orbit.height - orbit.width),
        overflow: document.documentElement.scrollWidth - innerWidth
      };
    });
  await page.setViewportSize({ width: 1440, height: 900 });
  const normal = await sizes();
  await page.setViewportSize({ width: 1440, height: 1440 });
  await expect.poll(() => rows.count()).toBeGreaterThan(4);
  const tall = await sizes();
  expect(tall.top).toBe(normal.top);
  expect(tall.bottom).toBe(normal.bottom);
  expect(tall.middle - normal.middle).toBeCloseTo(540, 0);
  expect(tall.orbit).toBeGreaterThan(normal.orbit);
  expect(tall.gap).toBeCloseTo(24, 0);
  await expect(dashboard.locator('.card-footer-link')).toBeInViewport({
    ratio: 1
  });
  for (const [width, height] of [
    [1920, 1080],
    [1440, 768],
    [1110, 620],
    [960, 1080],
    [390, 844],
    [1440, 820]
  ]) {
    await page.setViewportSize({ width, height });
    const current = await sizes();
    expect(current.distortion).toBeLessThan(1);
    expect(current.overflow).toBeLessThanOrEqual(0);
    if (width > 1080 && height >= 768) expect(current.gap).toBeCloseTo(24, 0);
    else
      await expect(dashboard.locator('.overview-bottom')).not.toBeInViewport({
        ratio: 1
      });
    if (width > 1080)
      await expect
        .poll(() =>
          dashboard
            .locator('.exception-list')
            .evaluate((el) => el.scrollHeight - el.clientHeight)
        )
        .toBe(0);
  }
  await expect.poll(() => rows.count()).toBeLessThan(5);
});

test('summary cards match notification height and typography', async ({
  page
}) => {
  await pageData(page, false, true);
  await page.route('**/api/v1/inspection-summary?**', (route) =>
    route.fulfill({
      json: {
        task_count: 4,
        active_task_count: 3,
        today_queued_runs: 1,
        today_run_count: 10,
        today_succeeded_runs: 9,
        today_failed_runs: 1,
        today_event_count: 2,
        event_count_24h: 30
      }
    })
  );
  await page.goto('/');
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: 900 });
    const readCards = async (name: string, count: number) => {
      await page.getByRole('button', { name, exact: true }).click();
      if (name === '项目') {
        const iconStyle = (selector: string) =>
          page.locator(selector).evaluate((el) => {
            const { borderWidth, backgroundColor, color, width, height } =
              getComputedStyle(el);
            return { borderWidth, backgroundColor, color, width, height };
          });
        const overview = await iconStyle('.project-page-heading-icon');
        expect(overview.borderWidth).toBe('0px');
        await page.getByRole('button', { name: '打开项目 支付服务' }).click();
        expect(await iconStyle('.project-heading-back')).toEqual(overview);
        const count = page.locator('.project-application-count');
        const search = page.locator('.project-area-search-wrap');
        await expect(count).toBeVisible();
        const label = (await count.boundingBox())!;
        const field = (await search.boundingBox())!;
        expect(label.x + label.width).toBeLessThan(field.x);
        expect(
          Math.abs(label.y + label.height / 2 - field.y - field.height / 2)
        ).toBeLessThan(1);
      }
      const cards = page.locator('.summary-grid > article');
      await expect(cards).toHaveCount(count);
      if (name === '巡检') {
        await expect(cards.locator('span')).toHaveText([
          '巡检任务',
          '今日执行',
          '巡检事件',
          '事件频率',
          '今日成功率'
        ]);
        await expect(cards.locator('strong')).toHaveText([
          '4',
          '10',
          '2',
          '1.25 次/小时',
          '90%'
        ]);
        await expect(cards.nth(1).locator('small')).toHaveText(
          '1 次失败 · 1 个待执行'
        );
        await expect(cards.nth(3).locator('small')).toHaveText(
          '近24小时共 30 次'
        );
      }
      await page.evaluate(() => document.fonts.ready);
      return cards.evaluateAll((items) =>
        items.map((card) => {
          const style = getComputedStyle(card);
          return {
            height: card.getBoundingClientRect().height,
            padding: style.padding,
            gap: style.gap,
            background: style.backgroundColor,
            border: style.border,
            radius: style.borderRadius,
            lines: Array.from(card.children, (el) => {
              const text = getComputedStyle(el);
              return [
                text.fontSize,
                text.fontWeight,
                text.lineHeight,
                text.color,
                el.scrollWidth > el.clientWidth
              ];
            })
          };
        })
      );
    };
    const [reference] = await readCards('通知', 4);
    const gap = () =>
      page
        .locator('.summary-grid')
        .evaluate(
          (el) =>
            el.nextElementSibling!.getBoundingClientRect().top -
            el.getBoundingClientRect().bottom
        );
    const notificationGap = await gap();
    for (const card of [
      ...(await readCards('技能', 3)),
      ...(await readCards('巡检', 5)),
      ...(await readCards('观测', 4)),
      ...(await readCards('项目', 5))
    ]) {
      expect(card).toEqual(reference);
    }
    expect(await gap()).toBe(notificationGap);
    await page.getByRole('button', { name: '返回项目全景图' }).click();
  }
});

test('skill workshop stays within the viewport and scrolls its table', async ({
  page
}) => {
  await pageData(page, false, true);
  await page.route('**/api/v1/roles/', (route) =>
    route.fulfill({
      json: collection([
        {
          id: 'role-skills',
          name: 'Skills',
          scope_type: 'platform',
          permissions: ['skill:manage']
        }
      ])
    })
  );
  const skills = Array.from({ length: 20 }, (_, index) => ({
    id: index ? 'skill-extra-' + index : ids.skill,
    scope_id: ids.platform,
    name: 'Skill ' + index,
    identifier: 'skill-' + index,
    tags: [],
    status: 'active'
  }));
  await page.route('**/api/v1/skills?**', (route) =>
    route.fulfill({ json: collection(skills) })
  );
  await page.goto('/');
  await page.getByRole('button', { name: '技能', exact: true }).click();
  const panel = page.locator('.skill-list-panel');
  await expect(panel.getByRole('button', { name: '新增技能' })).toBeVisible();
  const list = panel.locator('.expandable-table-scroll.compact-scrollbar');
  await expect(list.locator('tbody tr')).toHaveCount(20);
  await expect(list.locator('thead th').first()).toHaveCSS('font-size', '11px');
  await expect(list.locator('.skill-name-cell strong').first()).toHaveCSS(
    'font-size',
    '12px'
  );
  await expect(list.locator('.skill-name-cell small').first()).toHaveCSS(
    'font-size',
    '10px'
  );
  await expect(
    list.locator('.skill-tag-list .table-placeholder').first()
  ).toHaveCSS('font-size', '11px');
  await expect(list).toHaveCSS('scrollbar-width', 'thin');
  await panel.locator('.skill-name-cell').first().click();
  await expect(panel.locator('.skill-version-timeline')).toBeVisible();
  for (const [width, height] of [
    [1440, 900],
    [1280, 540],
    [960, 720],
    [390, 844],
    [390, 667],
    [375, 600]
  ]) {
    await page.setViewportSize({ width, height });
    const gap = await panel.evaluate(
      (el) => innerHeight - el.getBoundingClientRect().bottom
    );
    const footer = panel.locator('.pagination');
    const before = await footer.boundingBox();
    expect(await list.evaluate((el) => el.clientHeight)).toBeGreaterThan(0);
    expect(Math.abs(gap - 24)).toBeLessThan(1);
    await expect(footer).toBeInViewport({ ratio: 1 });
    expect(
      await list.evaluate((el) => {
        el.scrollTop = 80;
        return el.scrollTop;
      })
    ).toBe(80);
    expect(await footer.boundingBox()).toEqual(before);
    await list.evaluate((el) => (el.scrollTop = 0));
  }
});

test('inspection and notification panels share the summary gap', async ({
  page
}) => {
  await pageData(page);
  await page.goto('/');
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: 900 });
    for (const [name, selector] of [
      ['通知', '.notification-channel-panel'],
      ['巡检', '.inspection-content']
    ]) {
      await page.getByRole('button', { name, exact: true }).click();
      const gap = await page
        .locator(selector)
        .evaluate(
          (el) =>
            el.getBoundingClientRect().top -
            document.querySelector('.summary-grid')!.getBoundingClientRect()
              .bottom
        );
      expect(gap).toBe(14);
      if (name === '巡检') {
        const panel = page.locator(selector);
        const before = await panel.boundingBox();
        await page.getByRole('tab', { name: '巡检事件' }).click();
        expect(await panel.boundingBox()).toEqual(before);
        await expect(
          page.getByRole('button', { name: '选择事件完成时间范围' })
        ).toBeVisible();
        expect(Math.abs(900 - before!.y - before!.height - 24)).toBeLessThan(1);
        await page.getByRole('tab', { name: '巡检任务' }).click();
      }
    }
  }
});

test('project workspace paginates and scrolls each list independently', async ({
  page
}) => {
  await pageData(page, false, true);
  const numbers = Array.from({ length: 43 }, (_, i) => i + 1);
  await page.route('**/projects/project-1/workspace', (route) =>
    route.fulfill({
      json: {
        summary: {
          project_id: 'project-1',
          applications: 43,
          instances: 0,
          resources: 43,
          dependencies: 43,
          events: 43
        },
        applications: numbers.map((i) => ({
          id: 'app-' + i,
          name: '应用 ' + i,
          project_id: 'project-1',
          runtime_kind: 'virtual_machine',
          labels: {},
          instances: [],
          status: 'active',
          dependencies: [{ target_resource_id: 'r-' + i }],
          relations: [
            {
              id: 'd-' + i,
              target_application_id: 'app-' + (i + 1),
              target_application_name: '依赖 ' + i
            }
          ]
        })),
        resources: numbers.map((i) => ({
          id: 'r-' + i,
          kind: 'PostgreSQL',
          name: '数据库 ' + i,
          scope_type: 'project'
        })),
        events: numbers.map((i) => ({
          id: 'e-' + i,
          title: '事件 ' + i,
          status: 'active',
          level: 'warning',
          target_resource_ids: ['r-' + i]
        }))
      }
    })
  );
  await page.route('**/projects/project-1/topology', (route) =>
    route.fulfill({ json: { nodes: [], edges: [] } })
  );
  await page.route('**/inspection-tasks?**', (route) => {
    const params = new URL(route.request().url()).searchParams;
    const size = Number(params.get('page_size'));
    const start = (Number(params.get('page')) - 1) * size;
    return route.fulfill({
      json: {
        items: numbers.slice(start, start + size).map((i) => ({
          id: 'task-' + i,
          name: '任务 ' + i,
          status: 'active',
          cron: '0 * * * *'
        })),
        total: numbers.length,
        has_more: start + size < numbers.length,
        next: null
      }
    });
  });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('./');
  await page.getByRole('button', { name: '项目', exact: true }).click();
  await page.getByRole('button', { name: '打开项目 支付服务' }).click();
  const main = page.locator('.project-applications-area');
  const upper = page.locator('.relationship-panel');
  const lower = page.locator('.events-panel');
  await expect(main.locator('.application-table-name')).toHaveCount(20);
  await expect(
    main.locator('.application-table-name strong').first()
  ).toHaveCSS('font-size', '12px');
  await expect(main.locator('.application-table-name small').first()).toHaveCSS(
    'font-size',
    '10px'
  );
  for (const [width, height] of [
    [1440, 900],
    [1280, 640],
    [1024, 768],
    [390, 844],
    [1600, 1200]
  ]) {
    await page.setViewportSize({ width, height });
    const [top, bottom] = await page
      .locator('.map-side-panel')
      .evaluateAll((els) => els.map((el) => el.getBoundingClientRect().height));
    expect(Math.abs(top - bottom)).toBeLessThan(1);
    const gap = await lower.evaluate(
      (el) =>
        document.documentElement.scrollHeight -
        el.getBoundingClientRect().bottom -
        window.scrollY
    );
    expect(Math.abs(gap - 24)).toBeLessThan(1);
    if (width > 960)
      expect(
        await main.evaluate(
          (el) => innerHeight - el.getBoundingClientRect().bottom
        )
      ).toBe(24);
  }
  await page.setViewportSize({ width: 1440, height: 900 });
  for (const panel of [main, upper, lower]) {
    const scroll = panel.locator('.compact-scrollbar').first();
    expect(
      await scroll.evaluate((el) => el.scrollHeight > el.clientHeight)
    ).toBe(true);
    await scroll.evaluate((el) => (el.scrollTop = 80));
    expect(await scroll.evaluate((el) => el.scrollTop)).toBe(80);
    await expect(panel.locator('.pagination')).toBeInViewport();
    await panel.getByRole('button', { name: '下一页' }).click();
    await expect(panel.locator('.pagination')).toContainText('第 2 / 3 页');
    expect(await scroll.evaluate((el) => el.scrollTop)).toBe(0);
  }
  await expect(main.locator('.application-table-name').first()).toContainText(
    '应用 21'
  );
  await expect(upper.locator('.relationship-row').first()).toContainText(
    '数据库 21'
  );
  await expect(lower.locator('.event-map-row').first()).toContainText(
    '事件 21'
  );
  await upper.getByRole('tab', { name: '依赖' }).click();
  await upper.getByRole('button', { name: '下一页' }).click();
  await expect(upper.locator('.relationship-row').first()).toContainText(
    '依赖 21'
  );
  await lower.getByRole('tab', { name: '巡检' }).click();
  await lower.getByRole('button', { name: '下一页' }).click();
  await expect(lower.locator('.inspection-map-row').first()).toContainText(
    '任务 21'
  );
  await main.getByRole('tab', { name: '拓扑' }).click();
  await expect(page.locator('.topology-canvas-wrap')).toBeVisible();
  expect(
    await main.evaluate((el) => innerHeight - el.getBoundingClientRect().bottom)
  ).toBe(24);
  await main.getByRole('tab', { name: '应用', exact: true }).click();
  await upper.getByRole('tab', { name: '资源' }).click();
  await lower.getByRole('tab', { name: '事件' }).click();
  for (const panel of [main, upper, lower])
    await expect(panel.locator('.pagination')).toContainText('第 2 / 3 页');
  await main.getByPlaceholder('搜索应用或输入 name:、id:').fill('app-43');
  await expect(main.locator('.application-table-name')).toHaveCount(1);
  await expect(main.locator('.pagination')).toContainText('第 1 / 1 页');
  await main.getByPlaceholder('搜索应用或输入 name:、id:').clear();
  await lower.getByRole('tab', { name: '巡检' }).click();
  await lower.getByLabel('每页显示条目数').selectOption('10');
  for (const panel of [main, upper, lower])
    await expect(panel.locator('.pagination')).toContainText('第 1 / 5 页');
  await expect(lower.locator('.inspection-map-row')).toHaveCount(10);
});

test('workspace panels share the bottom gap and scroll independently', async ({
  page
}) => {
  await pageData(page);
  for (const endpoint of [
    'resources',
    'notification-channels',
    'inspection-notification-rules',
    'notification-providers'
  ]) {
    const items = Array.from(
      { length: endpoint === 'notification-providers' ? 0 : 30 },
      (_, i) => ({
        id: endpoint + i,
        name: endpoint + i,
        scope_id: ids.team,
        status: 'active',
        kind: endpoint === 'resources' ? 'Redis' : 'webhook',
        form: 'Direct',
        config: { host: 'cache.local' },
        labels: {},
        conditions: [],
        targets: []
      })
    );
    await page.route('**/api/v1/' + endpoint + '?**', (route) =>
      route.fulfill({ json: collection(items) })
    );
  }
  await page.goto('/');
  for (const [name, selector] of [
    ['诊断', '.diagnosis-workbench-f'],
    ['观测', '.observability-workspace']
  ]) {
    await page.getByRole('button', { name, exact: true }).click();
    expect(
      await page
        .locator(selector)
        .evaluate((el) => innerHeight - el.getBoundingClientRect().bottom)
    ).toBe(24);
  }
  for (const [name, selector] of [
    ['资源', '.resource-list-panel,.resource-catalog-panel'],
    ['通知', '.notification-channel-panel,.notification-rule-panel']
  ]) {
    await page.getByRole('button', { name, exact: true }).click();
    const panels = page.locator(selector);
    await expect(panels).toHaveCount(2);
    const lists = panels.locator('.compact-scrollbar');
    await expect(lists).toHaveCount(2);
    await expect(panels.last().locator('tbody tr')).toHaveCount(30);
    for (const [width, height] of [
      [1440, 640],
      [1600, 1440],
      [1280, 540],
      [1024, 768],
      [960, 1150],
      [820, 640],
      [390, 1450],
      [390, 844]
    ]) {
      await page.setViewportSize({ width, height });
      const box = await panels.evaluateAll((els) => ({
        heights: els.map((el) => el.getBoundingClientRect().height),
        gap: innerHeight - els[1].getBoundingClientRect().bottom,
        overflow: document.documentElement.scrollWidth - innerWidth
      }));
      expect(Math.abs(box.heights[0] - box.heights[1])).toBeLessThan(1);
      expect(Math.abs(box.gap - 24)).toBeLessThan(1);
      expect(box.overflow).toBeLessThanOrEqual(0);
      if (width === 1440) {
        const footer = panels.last().locator('.pagination');
        await expect(footer).toBeInViewport();
        await expect(lists.first()).toHaveCSS('scrollbar-width', 'thin');
        await expect(lists.last()).toHaveCSS('scrollbar-width', 'thin');
        const before = await footer.boundingBox();
        for (const index of [0, 1]) {
          const offsets = await lists.evaluateAll((els, i) => {
            els[i].scrollTop = 40;
            return els.map((el) => el.scrollTop);
          }, index);
          expect(offsets).toEqual(index === 0 ? [40, 0] : [40, 40]);
        }
        expect(await footer.boundingBox()).toEqual(before);
      }
    }
    await page.setViewportSize({ width: 1440, height: 900 });
  }
});

test.describe('T07 console', () => {
  test('toggles the sidebar with floating boundary chevrons', async ({
    page
  }) => {
    await pageData(page);
    await page.goto('./');

    const sidebar = page.locator('.sidebar');
    const toggle = page.getByRole('button', { name: '折叠导航栏' });
    const username = page.locator('.user-menu-name');
    await expect(toggle).toHaveAttribute('aria-expanded', 'true');
    const expanded = await page.evaluate(() => {
      const edge = document
        .querySelector('.sidebar')!
        .getBoundingClientRect().right;
      const control = document
        .querySelector('.sidebar-toggle')!
        .getBoundingClientRect();
      const name = document
        .querySelector('.user-menu-name')!
        .getBoundingClientRect();
      const footer = document
        .querySelector('.sidebar-footer')!
        .getBoundingClientRect();
      const workspace = document
        .querySelector('.workspace-label')!
        .getBoundingClientRect();
      const titlebar = document
        .querySelector('.topbar')!
        .getBoundingClientRect();
      const firstItem = document
        .querySelector('.nav-item')!
        .getBoundingClientRect();
      const firstIcon = document
        .querySelector('.nav-item svg')!
        .getBoundingClientRect();
      const styles = window.getComputedStyle(
        document.querySelector('.sidebar-toggle')!
      );
      const sidebarStyles = window.getComputedStyle(
        document.querySelector('.sidebar')!
      );
      const footerStyles = window.getComputedStyle(
        document.querySelector('.sidebar-footer')!
      );
      const icon = document.querySelector('.sidebar-toggle svg')!;
      const iconRect = icon.getBoundingClientRect();
      return {
        edge,
        center: control.left + control.width / 2,
        upperTipX: iconRect.left + (15 / 24) * iconRect.width,
        lowerTipX: iconRect.left + (15 / 24) * iconRect.width,
        pointX: iconRect.left + (9 / 24) * iconRect.width,
        workspaceCenter: workspace.left + workspace.width / 2,
        sidebarCenter:
          document.querySelector('.sidebar')!.getBoundingClientRect().left +
          document.querySelector('.sidebar')!.getBoundingClientRect().width / 2,
        workspaceBottom: workspace.bottom,
        titlebarBottom: titlebar.bottom,
        firstItemTop: firstItem.top,
        firstIconTop: firstIcon.top,
        toggleColor: styles.color,
        dividerColor: sidebarStyles.borderRightColor,
        strokeWidth: icon.getAttribute('stroke-width'),
        nameRight: name.right,
        footerRight: footer.right,
        background: styles.backgroundColor,
        footerPaddingRight: footerStyles.paddingRight,
        path: icon.querySelector('path')?.getAttribute('d')
      };
    });
    expect(Math.abs(expanded.center - expanded.edge)).toBeLessThan(1);
    expect(Math.abs(expanded.upperTipX - expanded.edge)).toBeLessThan(1);
    expect(Math.abs(expanded.lowerTipX - expanded.edge)).toBeLessThan(1);
    expect(expanded.pointX).toBeLessThan(expanded.edge);
    expect(
      Math.abs(expanded.workspaceCenter - expanded.sidebarCenter)
    ).toBeLessThan(1);
    expect(
      Math.abs(expanded.workspaceBottom - expanded.titlebarBottom)
    ).toBeLessThan(1);
    expect(expanded.firstItemTop - expanded.workspaceBottom).toBe(9);
    expect(expanded.toggleColor).toBe(expanded.dividerColor);
    expect(expanded.strokeWidth).toBe('1');
    expect(expanded.path).toBe('m15 18-6-6 6-6');
    expect(expanded.nameRight).toBeLessThanOrEqual(expanded.footerRight);
    expect(expanded.background).toBe('rgba(0, 0, 0, 0)');
    expect(expanded.footerPaddingRight).toBe('0px');

    await toggle.focus();
    await page.keyboard.press('Enter');
    const expand = page.getByRole('button', { name: '展开导航栏' });
    await expect(expand).toHaveAttribute('aria-expanded', 'false');
    await expect(sidebar).toHaveClass(/sidebar-compact/);
    await page.evaluate(async () => {
      await Promise.all(
        document
          .getAnimations()
          .filter((animation) => animation instanceof CSSTransition)
          .map((animation) => animation.finished.catch(() => {}))
      );
    });
    const collapsed = await page.evaluate(() => {
      const edge = document
        .querySelector('.sidebar')!
        .getBoundingClientRect().right;
      const icon = document.querySelector('.sidebar-toggle svg')!;
      const rect = icon.getBoundingClientRect();
      const firstIcon = document
        .querySelector('.nav-item svg')!
        .getBoundingClientRect();
      return {
        edge,
        upperTipX: rect.left + (9 / 24) * rect.width,
        lowerTipX: rect.left + (9 / 24) * rect.width,
        pointX: rect.left + (15 / 24) * rect.width,
        firstIconTop: firstIcon.top,
        workspaceVisibility: window.getComputedStyle(
          document.querySelector('.workspace-label')!
        ).visibility,
        path: icon.querySelector('path')?.getAttribute('d')
      };
    });
    expect(Math.abs(collapsed.upperTipX - collapsed.edge)).toBeLessThan(1);
    expect(Math.abs(collapsed.lowerTipX - collapsed.edge)).toBeLessThan(1);
    expect(collapsed.pointX).toBeGreaterThan(collapsed.edge);
    expect(collapsed.path).toBe('m9 18 6-6-6-6');
    expect(collapsed.firstIconTop).toBe(expanded.firstIconTop);
    expect(collapsed.workspaceVisibility).toBe('hidden');
    await expand.click();
    await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  });

  test('shows a simulated fault in the main title bar without refreshing the session', async ({
    page
  }) => {
    await pageData(page);
    let mockRequests = 0;
    let refreshRequests = 0;
    await page.route('**/api/v1/mock/errors', (route) => {
      mockRequests += 1;
      return route.fulfill({
        status: 401,
        contentType: 'application/json',
        body: JSON.stringify({
          error: {
            code: 'M0002',
            type: 'mock_1002',
            message: '模拟故障：访问凭据已过期，身份认证失败'
          }
        })
      });
    });
    await page.route('**/api/v1/auth/refresh', (route) => {
      refreshRequests += 1;
      return route.fulfill({ status: 204 });
    });
    await page.goto('./');
    const trigger = page.getByRole('button', {
      name: '触发一次模拟故障，用于自举诊断测试',
      exact: true
    });
    await trigger.click();
    const message = page.locator('.topbar .topbar-message-slot');
    await expect(message.locator('.message-code')).toHaveText(['401', 'M0002']);
    await expect(message.locator('.message-type')).toHaveText('mock_1002');
    await expect(message).toContainText('访问凭据已过期，身份认证失败');
    expect(mockRequests).toBe(1);
    expect(refreshRequests).toBe(0);
    await expect(page.getByRole('heading', { name: '平台总览' })).toBeVisible();
    await page.getByRole('button', { name: '资源', exact: true }).click();
    await page.getByRole('button', { name: '新增资源', exact: true }).click();
    await expect(
      page.getByRole('heading', { name: '基础配置', exact: true })
    ).toBeVisible();
    await trigger.focus();
    await page.keyboard.press('Enter');
    await expect(message.locator('.message-code')).toHaveText(['401', 'M0002']);
    expect(mockRequests).toBe(2);
    expect(refreshRequests).toBe(0);
    await expect(message).toBeHidden({ timeout: 7_000 });
  });

  test('logs in and restores the workspace session', async ({ page }) => {
    let healthRequests = 0;
    page.on('request', (request) => {
      if (new URL(request.url()).pathname.endsWith('/health/live'))
        healthRequests++;
    });
    await pageData(page, true);
    await page.goto('/');
    await expect(page.getByLabel('OpsSeek 智能诊断平台')).toBeVisible();
    await expect(page.getByRole('heading', { name: '欢迎回来' })).toBeVisible();
    expect(healthRequests).toBe(0);
    expect(
      await page
        .locator('.login-shell')
        .evaluate((node) => getComputedStyle(node).backgroundImage)
    ).toContain('login-background');
    await page.setViewportSize({ width: 390, height: 844 });
    expect(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth
      )
    ).toBeTruthy();
    await page.getByLabel('账号', { exact: true }).fill('admin@example.test');
    const passwordInput = page.getByLabel('密码', { exact: true });
    await passwordInput.fill('test-password');
    const showPassword = page.getByRole('button', { name: '显示密码' });
    await expect(showPassword.locator('svg')).toBeVisible();
    await showPassword.click();
    await expect(passwordInput).toHaveAttribute('type', 'text');
    const hidePassword = page.getByRole('button', { name: '隐藏密码' });
    await expect(hidePassword.locator('svg')).toBeVisible();
    await hidePassword.click();
    await page.getByRole('button', { name: '登录' }).click();
    await expect(page.getByRole('heading', { name: '平台总览' })).toBeVisible();
    await expect.poll(() => healthRequests).toBe(1);
  });

  test('loads workspace in batches and selects diagnosis resource 125 without paging', async ({
    page
  }) => {
    await pageData(page, false, true);
    const items = Array.from({ length: 125 }, (_, i) => ({
      id: 'host-' + i,
      name: 'fixture-host-' + (i + 1),
      scope_id: ids.platform,
      kind: 'Host',
      form: 'Direct',
      status: 'active',
      config: {},
      labels: {},
      created_at: user.created_at,
      updated_at: user.updated_at
    }));
    const requests: URL[] = [];
    page.on('request', (r) => {
      if (r.url().includes('/api/v1/')) requests.push(new URL(r.url()));
    });
    await page.route('**/api/v1/resources**', (route) => {
      const url = new URL(route.request().url());
      if (!/\/resources(\/context)?$/.test(url.pathname))
        return route.fallback();
      return route.fulfill({ json: collection(items) });
    });
    await page.route('**/api/v1/groups/', (r) =>
      r.fulfill({
        json: collection(
          items.map((i) => ({
            id: i.id,
            scope_id: ids.platform,
            name: i.name,
            member_ids: [user.id]
          }))
        )
      })
    );
    await page.route('**/api/v1/teams/?*', (r) =>
      r.fulfill({
        json: {
          items: items.slice(0, 80).map((i) => ({
            id: i.id,
            scope: { id: 'scope-' + i.id, type: 'team' },
            name: i.name,
            summary: { projects: 0 }
          })),
          total: 80
        }
      })
    );
    await page.goto('/');
    await expect(
      page.getByRole('button', { name: '诊断', exact: true })
    ).toBeVisible();
    const matching = (re: RegExp) =>
      requests.filter((url) => re.test(url.pathname));
    await expect.poll(() => matching(/\/resources$/).length).toBe(1);
    expect(matching(/\/resources$/)[0].searchParams.get('include_checks')).toBe(
      'true'
    );
    expect(matching(/\/projects$/)).toHaveLength(1);
    expect(
      matching(/\/members$|\/connection-tests\/latest$|\/resources\/context$/)
    ).toHaveLength(0);
    await page.getByRole('button', { name: '诊断', exact: true }).click();
    await page.getByRole('button', { name: '新建诊断会话' }).first().click();
    const expand = page.getByRole('button', { name: '展开诊断上下文' });
    if (await expand.isVisible()) await expand.click();
    await expect(page.getByText('0 / 125')).toBeVisible();
    await page
      .locator('.diagnosis-resource-list-f div:has(> .diagnosis-resource-copy)')
      .filter({ hasText: 'fixture-host-125' })
      .getByRole('checkbox')
      .check();
    await expect(page.getByText('1 / 125', { exact: true })).toBeVisible();
    expect(matching(/\/resources\/context$/).map((url) => url.search)).toEqual([
      ''
    ]);
  });

  test('lists resource types in catalog order in the resource dialog', async ({
    page
  }) => {
    await pageData(page);
    await page.goto('/');
    await page.getByRole('button', { name: '资源', exact: true }).click();
    const catalog = page.locator('.catalog-category-button .catalog-name');
    await expect(catalog.first()).toBeVisible();
    const types = await catalog.evaluateAll((nodes) =>
      nodes.map((node) =>
        Array.from(node.childNodes)
          .filter((child) => child.nodeType === Node.TEXT_NODE)
          .map((child) => child.textContent)
          .join('')
          .trim()
      )
    );
    expect(types).toContain('PostgreSQL');
    await page.getByRole('button', { name: '新增资源', exact: true }).click();
    await page.getByLabel('资源类型', { exact: true }).click();
    await expect(page.locator('.dropdown-select-option-copy')).toHaveText(
      types
    );
  });

  test('sizes the resource type list to the viewport and scrolls only its groups', async ({
    page
  }) => {
    await pageData(page);
    await page.setViewportSize({ width: 1440, height: 640 });
    await page.goto('/');
    await page.getByRole('button', { name: '资源', exact: true }).click();
    const groups = page.locator('.resource-catalog-groups');
    const search = page.getByLabel('搜索资源类型或标签');
    const last = groups.locator('.catalog-category-button').last();
    await expect(groups).toBeInViewport({ ratio: 1 });
    const height = await groups.evaluate((el) => el.clientHeight);
    const initialSearch = await search.boundingBox();
    await expect(last).not.toBeInViewport();
    await groups.hover();
    await page.mouse.wheel(0, 4000);
    await expect(last).toBeInViewport();
    expect(await search.boundingBox()).toEqual(initialSearch);
    await page.setViewportSize({ width: 1440, height: 900 });
    await expect(groups).toBeInViewport({ ratio: 1 });
    expect(await groups.evaluate((el) => el.clientHeight)).toBe(height + 260);
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(groups).toBeInViewport({ ratio: 1 });
    await search.fill('Redis');
    await expect(groups.locator('.catalog-category-button')).toHaveCount(1);
    expect(
      await groups.evaluate((el) => el.scrollHeight === el.clientHeight)
    ).toBe(true);
  });

  test('keeps shared resources manageable when switching from team to project', async ({
    page
  }) => {
    await pageData(page);
    const shared = {
      id: 'shared',
      scope_id: ids.team,
      kind: 'Redis',
      name: 'shared-cache',
      form: 'Direct',
      status: 'active',
      config: { host: 'cache.local' },
      labels: {},
      permissions: [
        'resource:read',
        'resource:use',
        'resource:update',
        'resource:delete'
      ]
    };
    await page.route('**/api/v1/resources?*', (route) => {
      const params = new URL(route.request().url()).searchParams;
      const scope = params.get('workspace_scope_id');
      const visible =
        !params.has('scope_id') &&
        (scope === ids.team || scope === ids.project);
      return route.fulfill({ json: collection(visible ? [shared] : []) });
    });
    await page.route('**/api/v1/resources/shared/', (route) => {
      expect(route.request().method()).toBe('PATCH');
      expect(route.request().postDataJSON()).toEqual({ status: 'disabled' });
      return route.fulfill({
        json: { ...shared, status: 'disabled', permissions: undefined }
      });
    });
    await page.goto('/');
    await page.getByRole('button', { name: '资源', exact: true }).click();
    const row = page
      .locator('.resource-catalog-row')
      .filter({ hasText: shared.name });
    await expect(row.locator('.scope-level-cell small')).toHaveText('平台工程');
    await expect(
      page.locator('.resource-expandable-table thead th').last()
    ).toHaveCSS('font-size', '11px');
    await expect(row.locator('.entity-summary strong').first()).toHaveCSS(
      'font-size',
      '12px'
    );
    await expect(row.locator('.entity-summary small').first()).toHaveCSS(
      'font-size',
      '10px'
    );
    await expect(row.locator('.tag-list-empty').first()).toHaveCSS(
      'font-size',
      '11px'
    );
    await expect(row.locator('.connection-test-label').first()).toHaveCSS(
      'font-size',
      '11px'
    );
    await expect(row.locator('.connection-test small').first()).toHaveCSS(
      'font-size',
      '9px'
    );
    await expect(row.locator('.scope-level-badge.scope-team')).toHaveCSS(
      'font-size',
      '12px'
    );
    await row.getByRole('checkbox').check();
    await page.getByRole('button', { name: /切换范围：平台工程/ }).click();
    await page
      .locator('.global-scope-project-option')
      .filter({ hasText: '支付服务' })
      .click();
    await expect(row.getByRole('checkbox')).not.toBeChecked();
    await expect(row.locator('.scope-level-cell small')).toHaveText('平台工程');
    await expect(row.getByRole('checkbox')).toBeEnabled();
    await expect(
      row.locator('.resource-row-actions button:enabled')
    ).toHaveCount(2);
    await expect(page.locator('.resource-delete-selected')).toBeDisabled();
    await expect(page.locator('.catalog-root')).toContainText('1');
    await row.getByRole('button', { name: '编辑资源' }).click();
    const dialog = page.locator('.resource-workflow-dialog');
    await expect(dialog.getByRole('textbox', { name: '资源名称' })).toHaveValue(
      shared.name
    );
    await expect(dialog).toContainText('团队 · 平台工程');
    await dialog.getByRole('button', { name: '取消', exact: true }).click();
    await row.getByRole('switch', { name: '停用资源' }).click();
    await expect(row.getByRole('switch', { name: '启用资源' })).toHaveAttribute(
      'aria-checked',
      'false'
    );
    await expect(row.locator('.scope-level-cell small')).toHaveText('平台工程');
    await row.getByRole('checkbox').check();
    await expect(page.locator('.resource-delete-selected')).toBeEnabled();
    await row.getByRole('button', { name: '删除资源' }).click();
    await expect(page.getByText('删除资源“shared-cache”？')).toBeVisible();
  });

  test('edits Redis without replacing saved credentials', async ({ page }) => {
    await pageData(page, false, true);
    const resource = {
      id: 'redis-edit',
      connection_test: true,
      permissions: ['resource:read', 'resource:use', 'resource:update'],
      scope_id: ids.platform,
      name: 'redis-example',
      kind: 'Redis',
      form: 'Direct',
      schema_version: 1,
      status: 'active',
      labels: { env: 'test' },
      config: {
        host: 'cache.example.test',
        database: 2,
        port: 6379,
        timeout_seconds: 27
      },
      credential_configured: true,
      created_at: user.created_at,
      updated_at: user.updated_at
    };
    const checks: unknown[] = [];
    await page.route('**/api/v1/resources**', (route) => {
      const path = new URL(route.request().url()).pathname;
      if (path.endsWith('/resources'))
        return route.fulfill({ json: collection([resource]) });
      if (path.endsWith('/resources/schemas'))
        return route.fulfill({
          json: collection([
            {
              kind: 'Redis',
              name: 'Redis',
              version: 1,
              status: 'active',
              schema: { properties: {} }
            }
          ])
        });
      if (path.endsWith('/redis-edit/'))
        return route.fulfill({ json: resource });
      if (path.endsWith('/connection-tests'))
        return route.fulfill({
          json: {
            resource_id: resource.id,
            status: 'succeeded',
            capabilities: [],
            message: 'ok'
          }
        });
      return route.fallback();
    });
    await page.route('**/api/v1/connection-tests/resource-draft', (route) => {
      checks.push(route.request().postDataJSON());
      return route.fulfill({
        json: { status: 'succeeded', message: 'ok', latency_ms: 3 }
      });
    });
    await page.goto('/');
    await page.getByRole('button', { name: '资源', exact: true }).click();
    await page.getByRole('button', { name: '编辑资源', exact: true }).click();
    const dialog = page.locator('.resource-workflow-dialog');
    await expect(dialog.getByRole('textbox', { name: '资源名称' })).toHaveValue(
      'redis-example'
    );
    await expect(dialog.getByText('下一步')).toHaveCount(0);
    await expect(dialog.getByPlaceholder('例如 cache.example.com')).toHaveValue(
      'cache.example.test'
    );
    const headings = dialog.locator('.resource-section-heading');
    const testButton = headings.getByRole('button', { name: '连接测试' });
    await testButton.click();
    await expect(headings.locator('output')).toHaveText('连接正常 · 3ms');
    const heights = await dialog
      .locator('.resource-section-heading, .resource-section-heading button')
      .evaluateAll((nodes) =>
        nodes.map((node) => node.getBoundingClientRect().height)
      );
    expect(heights).toEqual([30, 30, 30]);
    await dialog.getByRole('textbox', { name: '资源名称' }).fill('renamed');
    await expect.poll(() => checks.length).toBe(1);
    expect(checks[0]).toMatchObject({
      kind: 'Redis',
      resource_id: resource.id,
      clear_credential: false
    });
    expect(checks[0]).not.toHaveProperty('credential');
    const patch = page.waitForRequest(
      (req) =>
        req.method() === 'PATCH' && req.url().endsWith('/resources/redis-edit/')
    );
    const savedCheck = page.waitForRequest(
      (req) =>
        req.method() === 'POST' &&
        req.url().endsWith('/resources/redis-edit/connection-tests')
    );
    await dialog.getByRole('button', { name: '保存', exact: true }).click();
    const input = (await patch).postDataJSON();
    await savedCheck;
    expect(input).toEqual({ name: 'renamed' });
    expect(input).not.toHaveProperty('credential');
    await expect(dialog).toBeHidden();
    expect(checks).toHaveLength(1);
  });

  test('only rotates the scope arrow when a team has no projects', async ({
    page
  }) => {
    await pageData(page, false, true);
    await page.route('**/api/v1/projects?**', (route) =>
      route.fulfill({ json: collection([]) })
    );
    await page.goto('/');
    const trigger = page.locator('.global-scope-trigger');
    await trigger.click();
    const menu = page.locator('.global-scope-menu');
    const teamNode = menu
      .locator('.global-scope-team-node')
      .filter({ hasText: '平台工程' });
    const toggle = teamNode.locator('.global-scope-team-toggle');
    const arrow = toggle.locator('.global-scope-disclosure');
    await expect(toggle).toHaveText('0 个项目');
    const initialHeight = await menu.evaluate((el) => el.offsetHeight);
    await toggle.click();
    await expect(toggle).toHaveAttribute('aria-expanded', 'true');
    await expect(arrow).toHaveCSS('transform', 'matrix(0, 1, -1, 0, 0, 0)');
    await expect(teamNode.locator('.global-scope-children')).toHaveCount(0);
    await expect(menu).not.toContainText('暂无项目');
    expect(await menu.evaluate((el) => el.offsetHeight)).toBe(initialHeight);
    await toggle.click();
    await expect(toggle).toHaveAttribute('aria-expanded', 'false');
    await expect(arrow).toHaveCSS('transform', 'none');
    await expect(
      page.getByRole('button', { name: '切换范围：全部团队，全部项目' })
    ).toBeVisible();
    await teamNode.locator('.global-scope-team-select').click();
    await expect(menu).toBeHidden();
    await expect(trigger).toHaveAccessibleName('切换范围：平台工程，全部项目');
  });

  test('keeps scope selection separate from expanding team projects', async ({
    page
  }) => {
    await pageData(page, false, true);
    await page.goto('/');
    const trigger = page.locator('.global-scope-trigger');
    const menu = page.locator('.global-scope-menu');
    const team = menu.getByRole('button', {
      name: '切换到平台工程下的全部项目'
    });
    const toggle = menu.locator('.global-scope-team-toggle');
    const project = menu.locator('.global-scope-project-option');
    await expect(trigger).toHaveAccessibleName('切换范围：全部团队，全部项目');
    await trigger.click();
    await expect(menu).toBeVisible();
    for (const width of [1280, 390]) {
      await page.setViewportSize({ width, height: 844 });
      await expect
        .poll(async () => {
          const box = (await trigger.boundingBox())!;
          const dropdown = (await menu.boundingBox())!;
          return Math.max(
            Math.abs(box.x - dropdown.x),
            Math.abs(box.width - dropdown.width)
          );
        })
        .toBeLessThan(1);
    }
    await expect(toggle).toHaveCSS('width', '80px');
    await expect(toggle).toHaveCSS('height', '36px');
    await toggle.click({ position: { x: 5, y: 10 } });
    await expect(menu.locator('.global-scope-children button')).toHaveCount(1);
    await expect(project).toContainText('支付服务');
    await expect(trigger).toHaveAccessibleName('切换范围：全部团队，全部项目');
    await toggle.click();
    await expect(project).toHaveCount(0);
    await menu.getByLabel('搜索团队或项目').fill('支付');
    await expect(project).toBeVisible();
    await project.click();
    await expect(trigger).toHaveAccessibleName('切换范围：平台工程，支付服务');
    await trigger.click();
    await expect(project.locator('.global-scope-check')).toBeVisible();
    await expect(team.locator('.global-scope-check')).toHaveCount(0);
    await team.click();
    await expect(menu).toBeHidden();
    await expect(trigger).toHaveAccessibleName('切换范围：平台工程，全部项目');
    await trigger.click();
    await expect(team.locator('.global-scope-check')).toBeVisible();
    await expect(project).toBeVisible();
    await expect(project.locator('.global-scope-check')).toHaveCount(0);
  });

  test('switches scope and renders resources on desktop and mobile', async ({
    page
  }) => {
    await pageData(page);
    await page.goto('/');
    await page.getByRole('button', { name: /切换范围：平台工程/ }).click();
    const projectRequest = page.waitForRequest(
      (r) =>
        new URL(r.url()).searchParams.get('workspace_scope_id') === ids.project
    );
    await page
      .locator('.global-scope-project-option')
      .filter({ hasText: '支付服务' })
      .click();
    await projectRequest;
    await page.getByRole('button', { name: '资源', exact: true }).click();
    await expect(
      page.getByRole('heading', { name: '资源管理' }).first()
    ).toBeVisible();
    await page.getByRole('button', { name: '新增资源', exact: true }).click();
    await expect(page.getByRole('heading', { name: '基础配置' })).toBeVisible();
    await expect(page.locator('.resource-workflow-dialog')).toBeVisible();
    await page.getByRole('button', { name: '取消' }).click();
    await expect(page.locator('.resource-workflow-dialog')).toBeHidden();
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(
      page.getByRole('button', { name: '资源', exact: true })
    ).toBeVisible();
    expect(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth
      )
    ).toBeTruthy();
  });

  test('keeps access scrolling inside teams, members, audit and roles', async ({
    page
  }) => {
    await pageData(page, false, true);
    const numbers = Array.from({ length: 40 }, (_, i) => i + 1);
    const collections = {
      'teams/?*': numbers.map((i) => ({
        id: 'team-' + i,
        name: '团队' + i,
        status: 'active',
        scope: { id: 'scope-' + i, type: 'team', parent_id: ids.platform }
      })),
      'users/?*': numbers.map((i) => ({
        ...user,
        id: 'user-' + i,
        name: '成员' + i
      })),
      'roles/**': numbers.map((i) => ({
        id: 'role-' + i,
        name: '角色' + i,
        scope_type: 'team',
        permissions: ['member:grant']
      })),
      'audit-logs?*': numbers.map((i) => ({
        id: 'event-' + i,
        created_at: user.created_at,
        action: 'update',
        result: 'success',
        details: { index: i }
      }))
    };
    for (const [path, items] of Object.entries(collections)) {
      await page.route('**/api/v1/' + path, (route) =>
        route.fulfill({ json: collection<unknown>(items) })
      );
    }
    await page.goto('./');
    await page.getByRole('button', { name: '权限', exact: true }).click();
    for (const [width, height] of [
      [1440, 900],
      [1024, 600],
      [390, 844],
      [375, 667]
    ]) {
      await page.setViewportSize({ width, height });
      for (const [heading, selectors] of Object.entries({
        ORGANIZATION: [
          '.access-scope-team-list',
          '.access-member-table .expandable-table-scroll'
        ],
        AUDIT: ['.access-audit-list'],
        ROLE: ['.access-role-cards']
      })) {
        const button = page
          .locator('.access-accordion-heading')
          .filter({ hasText: heading });
        if ((await button.getAttribute('aria-expanded')) !== 'true')
          await button.click();
        for (const selector of selectors) {
          const region = page.locator(selector);
          await expect(region).toHaveCSS('scrollbar-width', 'thin');
          await expect(region).toBeInViewport({ ratio: 0.99 });
          const space = await region.evaluate((el) => {
            el.scrollTop = el.scrollHeight;
            return { height: el.clientHeight, offset: el.scrollTop };
          });
          expect(space.height, selector).toBeGreaterThan(40);
          expect(space.offset, selector).toBeGreaterThan(0);
        }
        const overflow = await page
          .locator('html, .main-content, .access-page, .access-accordion-panel')
          .evaluateAll((els) =>
            els.map((el) => el.scrollHeight - el.clientHeight)
          );
        expect(Math.max(...overflow)).toBeLessThanOrEqual(1);
      }
    }
  });

  test('shows team members, projects, user roles and permissions', async ({
    page
  }) => {
    await pageData(page, false, true);
    await page.goto('/');
    const users = page.waitForRequest((r) =>
      new URL(r.url()).pathname.endsWith('/users/')
    );
    await page.getByRole('button', { name: '权限', exact: true }).click();
    const query = new URL((await users).url()).searchParams;
    expect(query.get('page')).toBe('1');
    expect(query.get('page_size')).toBe('200');
    await expect(
      page.getByText('支付负责人', { exact: true }).first()
    ).toBeVisible();
    await expect(
      page.getByRole('button', { name: '筛选项目 支付服务' })
    ).toBeVisible();
    await expect(page.locator('.access-user-main strong').first()).toHaveCSS(
      'font-size',
      '12px'
    );
    await expect(page.locator('.access-user-main small').first()).toHaveCSS(
      'font-size',
      '10px'
    );
    await expect(page.locator('.permission-card-role').first()).toHaveCSS(
      'font-size',
      '12px'
    );
    await expect(page.locator('.permission-card-role').first()).toHaveText(
      'TeamOwner'
    );
    await page.getByRole('button', { name: '新增用户' }).click();
    await expect(page.getByRole('dialog', { name: '新增用户' })).toBeVisible();
    await expect(page.getByLabel('授权级别').first()).toBeVisible();
    await page.keyboard.press('Escape');

    await page.setViewportSize({ width: 390, height: 844 });
    expect(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth
      )
    ).toBeTruthy();
  });

  test('hides team and project selectors for a platform administrator', async ({
    page
  }) => {
    await pageData(page, false, true);
    await page.goto('/');

    await expect(page.getByLabel('切换项目')).toHaveCount(0);
    await expect(page.getByLabel('打开用户菜单')).toBeVisible();
  });

  test('auto load more follows the saved profile preference across pages', async ({
    page
  }) => {
    await pageData(page);
    const requests: number[] = [];
    await page.route('**/api/v1/experts?**', async (route) => {
      const params = new URL(route.request().url()).searchParams;
      if (params.get('page_size') !== '10') return route.fallback();
      const current = Number(params.get('page'));
      requests.push(current);
      if (current === 3 && requests.length === 3)
        return route.fulfill({
          status: 503,
          json: { error: { message: '暂时无法读取专家' } }
        });
      const items = Array.from({ length: 10 }, (_, index) => ({
        id: 'expert-' + (current * 10 + index),
        scope_id: ids.platform,
        name: 'Expert ' + (current * 10 + index),
        tags: [],
        description: 'test',
        config: {},
        status: 'active'
      }));
      return route.fulfill({
        json: { items, total: 40, has_more: current < 4 }
      });
    });
    await page.setViewportSize({ width: 1100, height: 560 });
    await page.goto('./');
    const experts = page.getByRole('button', { name: '专家', exact: true });
    await experts.click();
    const toggle = page.getByRole('switch', {
      name: '自动滚动加载更多',
      exact: true
    });
    await toggle.scrollIntoViewIfNeeded();
    await expect(toggle).not.toBeChecked();
    expect(requests).toEqual([1]);
    await toggle.click();
    await expect(page.getByText('已显示 20', { exact: true })).toBeVisible();
    await toggle.scrollIntoViewIfNeeded();
    const retry = page.getByRole('button', { name: '重试加载' });
    await expect(retry).toBeVisible();
    expect(requests).toEqual([1, 2, 3]);
    await retry.click();
    await expect(page.getByText('已显示 30', { exact: true })).toBeVisible();
    expect(requests).toEqual([1, 2, 3, 3]);
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.reload();
    await page.getByLabel('打开用户菜单').click();
    await page.getByRole('menuitem', { name: '个人中心' }).click();
    const profileToggle = page.getByRole('switch', {
      name: '触底自动加载'
    });
    await expect(profileToggle).toBeChecked();
    await profileToggle.click();
    await page.getByRole('button', { name: '取消', exact: true }).click();
    await page.getByLabel('打开用户菜单').click();
    await page.getByRole('menuitem', { name: '个人中心' }).click();
    await expect(profileToggle).toBeChecked();
    await profileToggle.click();
    await page.getByRole('button', { name: '保存配置' }).click();
    await expect(profileToggle).toHaveCount(0);
    await page.setViewportSize({ width: 1100, height: 560 });
    await experts.click();
    await toggle.scrollIntoViewIfNeeded();
    await expect(toggle).not.toBeChecked();
    await page.getByRole('button', { name: '加载更多专家' }).click();
    await expect(page.getByText('已显示 20', { exact: true })).toBeVisible();
    expect(requests).toEqual([1, 2, 3, 3, 1, 2]);
  });

  test('keeps profile contact fields in a single row', async ({ page }) => {
    await pageData(page);
    await page.goto('/');
    await page.getByLabel('打开用户菜单').click();
    await page.getByRole('menuitem', { name: '个人中心' }).click();
    const fields = page.locator('.profile-fields');
    await expect(fields.locator('input')).toHaveCount(4);
    for (const width of [1280, 720, 390, 320]) {
      await page.setViewportSize({ width, height: 844 });
      const layout = await fields.evaluate((el) => {
        const inputs = Array.from(el.querySelectorAll('input'));
        return {
          rows: new Set(
            inputs.map((input) => input.getBoundingClientRect().top)
          ).size,
          overflow: el.scrollWidth > el.clientWidth
        };
      });
      expect(layout, String(width)).toEqual({ rows: 1, overflow: false });
    }
  });

  test('opens the user center and saves user display preferences', async ({
    page
  }) => {
    await pageData(page);
    await page.goto('/');

    await page.getByLabel('打开用户菜单').click();
    await expect(page.getByRole('menu')).toBeVisible();
    await page.getByRole('heading', { name: '平台总览' }).click();
    await expect(page.getByRole('menu')).toHaveCount(0);
    await page.getByLabel('打开用户菜单').click();
    await page.getByRole('menuitem', { name: '个人中心' }).click();
    await expect(page.getByRole('heading', { name: '个人中心' })).toBeVisible();
    await page.getByLabel('显示名').fill('值守管理员');
    await page.getByRole('radio', { name: '深色' }).click();
    await page.getByRole('radio', { name: '窄栏悬浮' }).click();
    await page.getByRole('button', { name: '保存配置' }).click();
    await expect(page.getByText('个人中心配置已保存')).toBeVisible();
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
    await expect
      .poll(() =>
        page
          .locator('html')
          .evaluate((element) =>
            getComputedStyle(element).getPropertyValue('--color-primary').trim()
          )
      )
      .toBe('#18a27d');

    await expect(page.locator('.app-shell')).toHaveClass(/sidebar-hover-mode/);
    await page.locator('.sidebar').hover();
    await expect(
      page.getByRole('button', { name: '总览', exact: true })
    ).toBeVisible();
  });

  test('uses the selected dark theme for navigation and management surfaces', async ({
    page
  }) => {
    await pageData(page);
    await page.goto('/');
    await page.getByLabel('打开用户菜单').click();
    await page.getByRole('menuitem', { name: '个人中心' }).click();
    const preferenceUpdate = page.waitForRequest(
      (request) =>
        request.url().includes('/auth/me/preferences') &&
        request.method() === 'PATCH'
    );
    await page.getByRole('radio', { name: '深色' }).click();
    await page.getByRole('button', { name: '保存配置' }).click();
    expect((await preferenceUpdate).postDataJSON()).toEqual({ theme: 'dark' });
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');

    await page.reload();
    await expect(page.getByRole('heading', { name: '平台总览' })).toBeVisible();
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
    await page.getByLabel('打开用户菜单').click();
    await page.getByRole('menuitem', { name: '个人中心' }).click();

    await expect(page.getByRole('radio', { name: '深色' })).toHaveCSS(
      'background-color',
      'rgb(23, 62, 53)'
    );
    await expect(page.locator('.profile-dialog')).toHaveCSS(
      'background-color',
      'rgb(42, 38, 35)'
    );
  });

  test('creates a team with a searchable icon picker', async ({ page }) => {
    await pageData(page, false, true);
    await page.goto('/');
    await page.getByRole('button', { name: '权限', exact: true }).click();
    await page.getByRole('button', { name: '新增团队' }).click();

    const dialog = page.getByRole('dialog', { name: '新增团队' });
    await expect(dialog.getByLabel('团队名称')).toBeVisible();
    await dialog.getByLabel('选择团队图标').click();
    const picker = page.getByRole('dialog', { name: '选择图标' });
    await picker.getByLabel('搜索图标').fill('Activity');
    await picker
      .getByRole('button', { name: '选择图标 Activity', exact: true })
      .click();
    await dialog.getByLabel('选择团队图标').click();
    await picker.getByLabel('搜索图标').fill('Bot');
    await expect(
      picker.getByRole('button', { name: '选择图标 Bot', exact: true })
    ).toBeVisible();
    await picker
      .getByRole('button', { name: '选择图标 Bot', exact: true })
      .click();
    await dialog.getByLabel('团队名称').fill('数据库平台');
    await dialog.getByLabel('描述').fill('数据库平台团队');
    await dialog.getByRole('button', { name: '创建', exact: true }).click();
    await expect(page.getByText('团队“数据库平台”已创建')).toBeVisible();
  });

  test('creates a user with an auto-filled display name and inline password', async ({
    page
  }) => {
    await pageData(page, false, true);
    await page.goto('/');
    await page.getByRole('button', { name: '权限', exact: true }).click();
    await page.getByRole('button', { name: '新增用户' }).click();

    const dialog = page.getByRole('dialog', { name: '新增用户' });
    await dialog.getByLabel('用户 ID').fill('database-operator');
    await expect(dialog.getByLabel('名称', { exact: true })).toHaveValue(
      'database-operator'
    );
    await expect(dialog.locator('.new-user-grant-header')).toContainText(
      '级别'
    );
    await expect(dialog.locator('.new-user-grant-header')).toContainText(
      '对象'
    );
    await expect(dialog.locator('.new-user-grant-header')).toContainText(
      '角色'
    );
    await dialog.getByRole('button', { name: '授权级别', exact: true }).click();
    await page.getByRole('option', { name: '团队', exact: true }).click();
    await expect(
      dialog.getByRole('button', { name: '授权对象', exact: true })
    ).toContainText('平台工程');
    await dialog.getByRole('button', { name: '角色', exact: true }).click();
    await page.getByRole('option', { name: 'TeamOwner', exact: true }).click();
    const created = page.waitForRequest(
      (request) =>
        request.method() === 'POST' &&
        new URL(request.url()).pathname.endsWith('/users/')
    );
    await dialog.getByRole('button', { name: '创建', exact: true }).click();
    expect((await created).postDataJSON()).toMatchObject({
      id: 'database-operator',
      name: 'database-operator',
      grants: [{ scope_id: ids.team, role_id: 'role-team-owner' }]
    });
    await expect(dialog.locator('.created-credentials-inline')).toContainText(
      'GeneratedPassword123!'
    );
    await expect(
      dialog.locator('.created-credentials-inline')
    ).not.toContainText('database-operator');
    await expect(dialog.getByLabel('复制一次性密码')).toBeVisible();
  });

  test('offers same-scope resource grants for viewer roles', async ({
    page
  }) => {
    await pageData(page, false, true);
    await page.goto('/');
    await page.getByRole('button', { name: '权限', exact: true }).click();
    await page.getByRole('button', { name: '新增用户' }).click();

    const dialog = page.getByRole('dialog', { name: '新增用户' });
    await dialog.getByLabel('用户 ID').fill('project-viewer');
    await dialog.getByRole('button', { name: '授权级别', exact: true }).click();
    await page.getByRole('option', { name: '项目', exact: true }).click();
    await expect(
      dialog.getByRole('button', { name: '授权对象', exact: true })
    ).toContainText('支付服务');
    await dialog.getByRole('button', { name: '角色', exact: true }).click();
    await page.getByRole('option', { name: '观察员', exact: true }).click();
    await expect(
      dialog.getByText('项目观察员默认可读取该范围资源')
    ).toBeVisible();
    await expect(dialog.getByText('范围资源权限')).toBeVisible();
  });

  test('does not allow an administrator to edit a username', async ({
    page
  }) => {
    await pageData(page, false, true);
    await page.goto('/');
    await page.getByRole('button', { name: '权限', exact: true }).click();
    await page.getByLabel('编辑用户 支付负责人').click();

    const dialog = page.getByRole('dialog', { name: '编辑用户' });
    await expect(dialog.getByLabel('用户 ID')).toBeDisabled();
    await expect(dialog.getByLabel('名称', { exact: true })).toBeEditable();
  });

  test('keeps the orange primary color in light mode', async ({ page }) => {
    await pageData(page);
    await page.goto('/');

    await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
    await expect
      .poll(() =>
        page
          .locator('html')
          .evaluate((element) =>
            getComputedStyle(element).getPropertyValue('--color-primary').trim()
          )
      )
      .toBe('#e7601b');
  });
});

test.describe('T10 and T11 workbenches', () => {
  test('shows provider type icons in diagnosis and inspection model selectors', async ({
    page
  }) => {
    await pageData(page, false, true);
    const models = [
      { name: 'shared-model', context_window_tokens: 8192, capabilities: [] }
    ];
    await page.route('**/api/v1/providers/available**', (route) =>
      route.fulfill({
        json: collection([
          {
            provider_id: ids.provider,
            name: 'OpenAI 渠道',
            provider_type: 'openai',
            models,
            default: true
          },
          {
            provider_id: 'provider-2',
            name: 'OpenAI 兼容',
            provider_type: 'openai_compatible',
            models,
            default: false
          }
        ])
      })
    );
    async function checkProviderSwitch(name: string) {
      const trigger = page.getByRole('button', { name, exact: true });
      const icon = '.dropdown-select-icon .iconify-icon svg';
      const selectedIcon = trigger.locator(icon);
      await expect(selectedIcon).toBeVisible();
      await trigger.click();
      const menu = page.getByRole('listbox', { name, exact: true });
      await expect(menu).toBeVisible();
      for (const width of [1440, 390, 1280]) {
        await page.setViewportSize({ width, height: 844 });
        await expect
          .poll(async () => {
            const field = await trigger.locator('..').boundingBox();
            const popup = await menu.boundingBox();
            return field && popup
              ? Math.abs(field.width - popup.width)
              : Infinity;
          })
          .toBeLessThan(1);
      }
      const openai = menu.getByRole('button', { name: 'OpenAI 渠道' });
      const compatible = menu.getByRole('button', { name: 'OpenAI 兼容' });
      await expect(openai.locator(icon)).toBeVisible();
      await expect(compatible.locator(icon)).toBeVisible();
      const openaiLogo = await openai.locator(icon).innerHTML();
      const compatibleLogo = await compatible.locator(icon).innerHTML();
      expect(openaiLogo).not.toBe(compatibleLogo);
      expect(await selectedIcon.innerHTML()).toBe(openaiLogo);
      await compatible.click();
      const model = menu.getByRole('button', { name: 'shared-model' });
      await expect(model).not.toHaveClass(/\bselected\b/);
      await model.click();
      await expect(trigger).toHaveText('OpenAI 兼容 · shared-model');
      expect(await selectedIcon.innerHTML()).toBe(compatibleLogo);
    }
    await page.goto('./');
    await page.getByRole('button', { name: '诊断', exact: true }).click();
    await page.getByRole('button', { name: '新建诊断会话' }).first().click();
    await checkProviderSwitch('选择渠道和模型');
    await page.getByRole('button', { name: '巡检', exact: true }).click();
    await page.getByRole('button', { name: '新增巡检' }).click();
    await checkProviderSwitch('巡检模型');
  });

  test('opens the first provider editor from the empty channel list', async ({
    page
  }) => {
    await pageData(page, false, true);
    await page.route('**/api/v1/providers?**', (route) =>
      route.fulfill({ json: collection([]) })
    );
    await page.goto('./');
    await page.getByRole('button', { name: '模型', exact: true }).click();
    const list = page.locator('.provider-list-scroll');
    const create = list.getByRole('button', { name: '新增渠道' });
    const drawer = page.locator('.provider-drawer');
    for (const width of [1440, 390]) {
      await page.setViewportSize({ width, height: 844 });
      await expect(create).toBeInViewport();
      await create.click();
      await expect(drawer.locator('#provider-editor')).toBeVisible();
      await drawer.getByRole('button', { name: '取消', exact: true }).click();
      await expect(drawer).toBeHidden();
    }
    await expect(create).toBeVisible();
  });

  test('hides provider creation in a read-only empty channel list', async ({
    page
  }) => {
    await pageData(page);
    await page.route('**/api/v1/providers?**', (route) =>
      route.fulfill({ json: collection([]) })
    );
    await page.goto('./');
    await page.getByRole('button', { name: '模型', exact: true }).click();
    await expect(page.getByText('当前级别暂无渠道。')).toBeVisible();
    await expect(page.getByRole('button', { name: '新增渠道' })).toHaveCount(0);
  });

  test('fits the engine bar and channel list beside the existing provider editor', async ({
    page
  }) => {
    await pageData(page, false, true);
    const tags = ['general', 'diagnosis', 'inspection', 'workflow'];
    const engines = Array.from({ length: 5 }, (_, i) => ({
      id: 'engine-' + i,
      name: i ? 'Engine ' + i : 'ADK Engine',
      status: 'active',
      tags: i ? [] : tags,
      description: '执行引擎',
      config: { capabilities: ['工具调用', '流式事件'] }
    }));
    let count = 1;
    await page.route('**/api/v1/engines?**', (route) =>
      route.fulfill({ json: collection(engines.slice(0, count)) })
    );
    await page.route('**/api/v1/providers?**', (route) =>
      route.fulfill({
        json: collection(
          Array.from({ length: 18 }, (_, i) => ({
            id: 'provider-' + i,
            name: i ? 'OpenAI ' + i : 'DeepSeek',
            scope_id: ids.platform,
            status: i === 1 ? 'disabled' : 'active',
            tags: i === 2 ? tags : tags.slice(0, 2),
            config: {
              provider_type: i ? 'openai' : 'deepseek',
              default_model: i === 1 ? '' : 'test-model',
              base_url: 'https://llm.test',
              models: Array.from({ length: i === 1 ? 24 : 1 }, (_, index) => ({
                name: index ? 'test-model-' + index : 'test-model',
                tags: ['text'],
                status: 'active',
                context_window_tokens: 8192
              }))
            },
            last_connection_test: { status: 'succeeded', latency_ms: 186 }
          }))
        )
      })
    );
    const models = page.getByRole('button', { name: '模型', exact: true });
    await page.setViewportSize({ width: 1440, height: 850 });
    await page.goto('./');
    await models.click();
    const bar = page.locator('.engine-frame');
    const rows = page.locator('.provider-row');
    await expect(bar).toContainText('ADK Engine');
    await expect(rows.first()).toContainText('186 ms');
    const search = page.getByPlaceholder('搜索渠道或模型');
    await search.fill('missing-provider');
    await expect(page.getByText('没有匹配的渠道。')).toBeVisible();
    await expect(page.locator('.provider-list-scroll button')).toHaveCount(0);
    await search.clear();
    await expect(rows.nth(1)).toContainText('已停用');
    await expect(
      rows.first().locator('strong + .scope-level-badge')
    ).toHaveText('平台');
    await expect(rows.first().locator('.provider-default-model')).toHaveText(
      'test-model'
    );
    await expect(rows.nth(1).locator('.provider-default-model')).toHaveText(
      '无默认模型'
    );
    await expect(
      rows.first().locator('.provider-model-summary small')
    ).toHaveText('1 个模型');
    await expect(rows.nth(2).locator('.provider-meta .tag-chip')).toHaveCount(
      4
    );
    async function checkProviderLogo() {
      const [logo, name, meta] = await rows
        .nth(2)
        .locator('.provider-logo, .provider-line')
        .evaluateAll((items) =>
          items.map((item) => item.getBoundingClientRect().toJSON())
        );
      expect(logo.x + logo.width).toBeLessThan(name.x);
      expect(meta.x).toBe(name.x);
      expect(
        Math.abs(logo.y + logo.height / 2 - (name.y + meta.y + meta.height) / 2)
      ).toBeLessThan(1);
    }
    for (const width of [1280, 1440, 1680]) {
      await page.setViewportSize({ width, height: 850 });
      await checkProviderLogo();
      const centers = await rows
        .nth(2)
        .locator('.provider-meta small, .provider-meta .tag-chip')
        .evaluateAll((items) =>
          items.map((item) => {
            const rect = item.getBoundingClientRect();
            return rect.top + rect.height / 2;
          })
        );
      expect(centers).toHaveLength(6);
      expect(Math.max(...centers) - Math.min(...centers)).toBeLessThan(1);
    }
    await page.setViewportSize({ width: 1440, height: 850 });
    for (const colorScheme of ['dark', 'light'] as const) {
      await page.emulateMedia({ colorScheme });
      await expect(page.locator('html')).toHaveAttribute(
        'data-theme',
        colorScheme
      );
      await rows.nth(1).hover();
      for (const logo of [
        rows.first().locator('.provider-logo'),
        rows.nth(1).locator('.provider-logo'),
        page.locator('.drawer-title .provider-logo')
      ]) {
        await expect(logo).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
      }
    }
    await expect(
      page.locator('.drawer-heading-actions .danger-button + .primary')
    ).toHaveText('编辑');
    const list = page.locator('.provider-list-scroll');
    await expect(list).toBeVisible();
    await expect(list).toHaveCSS('scrollbar-width', 'thin');
    const modelList = page.locator('.model-editor-list');
    async function checkModelOverflow(scrollable: boolean) {
      const overflow = await page
        .locator(
          '.provider-drawer-scroll, .model-editor-list, .provider-drawer .tag-row'
        )
        .evaluateAll((els) => els.map((el) => el.scrollWidth - el.clientWidth));
      expect(Math.max(...overflow)).toBe(0);
      expect(
        await modelList.evaluate((el) => el.scrollHeight > el.clientHeight)
      ).toBe(scrollable);
    }
    const drawer = page.locator('.provider-drawer');
    for (const width of [1440, 1280, 768, 450, 390, 320]) {
      await page.setViewportSize({ width, height: 850 });
      if (!(await drawer.isVisible())) await rows.first().click();
      await checkModelOverflow(false);
      await drawer.getByRole('button', { name: '编辑', exact: true }).click();
      await checkModelOverflow(false);
      if (width === 1440) {
        await drawer.getByRole('button', { name: '新增模型' }).click();
        await expect(modelList.locator('.model-card')).toHaveCount(2);
        await checkModelOverflow(false);
      }
      await drawer.getByRole('button', { name: '取消', exact: true }).click();
    }
    await page.setViewportSize({ width: 1440, height: 850 });
    expect(await list.evaluate((el) => el.scrollHeight > el.clientHeight)).toBe(
      true
    );
    const main = page.locator('.main-content');
    expect(
      await main.evaluate((el) => el.scrollHeight - el.clientHeight)
    ).toBeLessThanOrEqual(1);
    await bar.getByText('2 项能力').click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toContainText('流式事件');
    await dialog.getByRole('button', { name: '编辑引擎' }).click();
    await expect(dialog.locator('#engine-editor')).toBeVisible();
    await dialog.getByRole('button', { name: '取消' }).click();
    await rows.nth(1).click();
    await expect(page.locator('.provider-heading h2')).toHaveText(
      '渠道 PROVIDERS'
    );
    await expect(page.locator('.provider-heading > span')).toHaveText(
      '18 个大模型渠道'
    );
    async function checkProviderLayout() {
      const fields = await drawer
        .locator('.provider-basic-grid > *')
        .evaluateAll((els) =>
          els.map((el) => el.getBoundingClientRect().toJSON())
        );
      expect(fields).toHaveLength(8);
      for (let i = 0; i < 4; i++) {
        expect(fields[i].top).toBe(fields[0].top);
        expect(fields[i + 4].top).toBe(fields[4].top);
        expect(fields[i].left).toBe(fields[i + 4].left);
        expect(fields[i].width).toBe(fields[i + 4].width);
        if (i < 3)
          expect(Math.abs(fields[i].width - fields[0].width)).toBeLessThan(1);
      }
      await expect(
        drawer.locator('.provider-basic-grid > :nth-child(4)')
      ).toContainText('状态');
      await expect(
        drawer.locator('.provider-basic-grid > :last-child')
      ).toContainText('连接');
      const credentials = await drawer
        .locator('.provider-connection-row > *')
        .evaluateAll((els) =>
          els.map((el) => el.getBoundingClientRect().toJSON())
        );
      expect(credentials).toHaveLength(4);
      expect(
        credentials.every((field) => field.top === credentials[0].top)
      ).toBe(true);
      expect(credentials[1].width).toBeGreaterThan(credentials[0].width);
      expect(credentials[3].width).toBeGreaterThan(credentials[2].width);
      await expect(drawer.locator('.drawer-section').last()).toHaveCSS(
        'border-bottom-width',
        '0px'
      );
    }
    await expect(drawer.locator('h2')).toHaveText('OpenAI 1');
    async function checkModelScroll() {
      await checkModelOverflow(true);
      await expect(modelList).toHaveCSS('scrollbar-width', 'thin');
      await expect(modelList.locator('.model-card')).toHaveCount(24);
      await modelList.scrollIntoViewIfNeeded();
      const offset = await modelList.evaluate((el) => {
        el.scrollTop = el.scrollHeight;
        return el.scrollTop;
      });
      expect(offset).toBeGreaterThan(0);
      await expect(modelList.locator('.model-card').last()).toBeInViewport();
      const overflow = await page
        .locator('html, .main-content')
        .evaluateAll((els) =>
          els.map((el) => el.scrollHeight - el.clientHeight)
        );
      expect(Math.max(...overflow)).toBeLessThanOrEqual(1);
      if (page.viewportSize()!.width >= 1280) {
        await expect(
          modelList.locator('.model-columns-header')
        ).toBeInViewport();
        expect(
          await drawer
            .locator('.provider-drawer-scroll')
            .evaluate((el) => el.scrollHeight - el.clientHeight)
        ).toBeLessThanOrEqual(1);
      }
    }
    await checkModelScroll();
    await checkProviderLayout();
    await drawer.getByRole('button', { name: '编辑', exact: true }).click();
    await expect(drawer.locator('#provider-editor')).toBeVisible();
    await checkModelScroll();
    await checkProviderLayout();
    await modelList.evaluate((el) => (el.scrollTop = 0));
    await drawer.getByRole('button', { name: '新增模型' }).click();
    const added = modelList.locator('.model-name-field input').last();
    await expect(added).toBeFocused();
    await expect(added).toBeInViewport();
    await drawer.getByRole('button', { name: '取消', exact: true }).click();
    for (count of [3, 5]) {
      await page.getByRole('button', { name: '巡检', exact: true }).click();
      await models.click();
      if (count === 3) {
        await expect(page.locator('.engine-card')).toHaveCount(3);
        await page.setViewportSize({ width: 1000, height: 600 });
        await expect(drawer).toBeHidden();
        await rows.first().click();
        await expect(drawer).toBeVisible();
        await page.getByRole('button', { name: '渠道列表' }).click();
      }
      await bar.getByText('全部引擎 (' + count + ')').click();
      await expect(dialog.locator('.engine-card')).toHaveCount(count);
      await dialog.getByRole('button', { name: '关闭' }).click();
      expect(
        await main.evaluate((el) => el.scrollHeight - el.clientHeight)
      ).toBeLessThanOrEqual(1);
    }
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(
      rows.first().locator('.provider-meta .tag-chip').first()
    ).toBeVisible();
    await checkProviderLogo();
    await rows.nth(1).click();
    await expect(drawer).toBeVisible();
    await checkModelScroll();
    await drawer.getByRole('button', { name: '编辑', exact: true }).click();
    await checkModelScroll();
    await drawer.getByRole('button', { name: '取消', exact: true }).click();
    await page.getByRole('button', { name: '渠道列表' }).click();
    await expect(rows.first()).toBeVisible();
  });

  test('keeps search text width when the clear button appears', async ({
    page
  }) => {
    await pageData(page);
    await page.goto('/');
    for (const [view, name] of [
      ['模型', '搜索渠道'],
      ['技能', '搜索技能']
    ]) {
      await page.getByRole('button', { name: view, exact: true }).click();
      const input = page.getByRole('textbox', { name, exact: true });
      const search = page.locator('.search-input').filter({ has: input });
      const clear = search.getByRole('button', { name: '清空搜索' });
      await expect(input).toBeVisible();
      await expect(clear).toHaveCount(0);
      const width = () => input.evaluate((el) => el.clientWidth);
      const initial = await width();
      const channelCount = page.locator('.provider-heading > span');
      if (view === '模型')
        await expect(channelCount).toHaveText('1 个大模型渠道');
      await input.fill('查询较长的搜索内容'.repeat(6));
      if (view === '模型')
        await expect(channelCount).toHaveText('0 个大模型渠道');
      await expect(clear).toBeVisible();
      await expect(clear).toHaveCSS('position', 'absolute');
      expect(await width()).toBe(initial);
      const edge = await clear.evaluate(
        (el) => el.getBoundingClientRect().right
      );
      expect(edge).toBeLessThanOrEqual(
        await input.evaluate((el) => el.getBoundingClientRect().left)
      );
      await clear.click();
      await expect(input).toHaveValue('');
      await expect(input).toBeFocused();
      if (view === '模型')
        await expect(channelCount).toHaveText('1 个大模型渠道');
      expect(await width()).toBe(initial);
    }
  });

  test('shows provider and Skill versions', async ({ page }) => {
    await pageData(page);
    await page.goto('/');
    await expect(
      page.getByRole('button', { name: '模型', exact: true })
    ).toBeVisible();
    await page.getByRole('button', { name: '技能', exact: true }).click();
    await page
      .locator('.skill-name-cell')
      .filter({ hasText: 'Default Diagnostic' })
      .click();
    await expect(page.locator('.skill-version-timeline')).toBeVisible();
  });

  test('opens the independent Expert management page', async ({ page }) => {
    await pageData(page);
    await page.goto('/');
    await page.getByRole('button', { name: '专家' }).click();
    await expect(
      page.getByRole('heading', { name: '专家协同', exact: true })
    ).toBeVisible();
    await expect(
      page.getByRole('button', { name: /Default Diagnostic/ })
    ).toBeVisible();
  });

  test('loads diagnosis options independently of management lists', async ({
    page
  }) => {
    await pageData(page);
    await page.goto('/');
    await page.getByRole('button', { name: '诊断', exact: true }).click();
    const composer = page.getByRole('textbox', { name: '输入诊断问题' });
    await composer.fill('/');
    await page.getByRole('option', { name: /数据库核查/ }).click();
    await expect(composer).toContainText('/db(数据库核查)');
  });
  test('uses compact conversation scrollbars and highlights session sharing controls', async ({
    page
  }) => {
    await pageData(page);
    const session = {
      id: ids.session,
      scope_id: ids.project,
      actor_user_id: user.id,
      title: '支付服务诊断',
      status: 'succeeded',
      scope_shared: false,
      created_at: user.created_at,
      updated_at: user.updated_at
    };
    await page.route('**/api/v1/diagnosis-sessions?*', (route) =>
      route.fulfill({ json: collection([session]) })
    );
    await page.route(
      '**/api/v1/diagnosis-sessions/' + ids.session + '/',
      (route) =>
        route.fulfill({
          json: {
            session,
            targets: [],
            messages: [],
            events: [],
            evidence: [],
            causal_chains: [],
            runs: []
          }
        })
    );
    await page.route(
      '**/api/v1/diagnosis-sessions/' + ids.session + '/sharing',
      (route) =>
        route.fulfill({
          json: { ...session, ...route.request().postDataJSON() }
        })
    );
    await page.goto('/');
    await page.getByRole('button', { name: '诊断', exact: true }).click();
    const messages = page.locator('.diagnosis-message-list-f');
    await expect(messages).toHaveCSS('scrollbar-width', 'thin');
    const row = page.locator('.diagnosis-session-item').first();
    await row.hover();
    const share = row.locator('.share-action');
    const edit = row.locator('.edit-action');
    await edit.hover();
    const background = await edit.evaluate(
      (el) => getComputedStyle(el).backgroundColor
    );
    expect(background).not.toBe('rgba(0, 0, 0, 0)');
    await expect(share).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
    await share.hover();
    await expect(share).toHaveCSS('background-color', background);
    await page.mouse.down();
    await expect(share).toHaveCSS('background-color', background);
    await page.mouse.up();
    await expect(share).toHaveAttribute('aria-label', '取消按当前范围共享');
    await expect(share).toHaveCSS('background-color', background);
    await edit.hover();
    await expect(share).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
  });

  test('keeps the active history row in sync with the live diagnosis phase', async ({
    page
  }) => {
    await pageData(page);
    await page.addInitScript(() => {
      class SessionEvents extends EventTarget {
        constructor() {
          super();
          window.addEventListener('diagnosis-test-event', this.relay);
        }
        relay = (event: Event) => {
          if (event instanceof CustomEvent)
            this.dispatchEvent(
              new MessageEvent(event.detail.type, event.detail)
            );
        };
        close() {
          window.removeEventListener('diagnosis-test-event', this.relay);
        }
      }
      Object.defineProperty(window, 'EventSource', { value: SessionEvents });
    });
    const session = {
      id: ids.session,
      scope_id: ids.project,
      title: '支付服务诊断',
      status: 'queued',
      created_at: user.created_at,
      updated_at: user.updated_at
    };
    await page.route('**/api/v1/diagnosis-sessions?*', (route) =>
      route.fulfill({ json: collection([session]) })
    );
    await page.route(
      '**/api/v1/diagnosis-sessions/' + ids.session + '/',
      (route) =>
        route.fulfill({
          json: {
            session,
            targets: [],
            messages: [],
            events: [],
            evidence: [],
            causal_chains: [],
            runs: [
              {
                id: 'live',
                session_id: ids.session,
                sequence: 1,
                attempt: 0,
                status: 'queued'
              }
            ]
          }
        })
    );
    await page.goto('/');
    await page.getByRole('button', { name: '诊断', exact: true }).click();
    const header = page.locator('.diagnosis-head-status');
    const history = page.locator(
      '.diagnosis-session-row-f.active .diagnosis-session-status-f'
    );
    await expect(
      page.getByRole('heading', { name: session.title })
    ).toBeVisible();
    await expect(header).toHaveText('排队中');
    await expect(history).toHaveText('排队中');
    let id = 0;
    for (const [type, payload, label] of [
      ['phase.changed', { phase: 'planning' }, '规划中'],
      [
        'execution.skill.activated',
        { name: '数据库排查', reason: '核对访问延迟', duration_us: 5200 },
        '规划中'
      ],
      [
        'execution.skill.activated',
        { name: '主机排查', duration_us: 6700 },
        '规划中'
      ],
      ['phase.changed', { phase: 'collecting' }, '采集中'],
      ['assistant.delta', { text: '正在分析结果' }, '回答中'],
      [
        'tool.requested',
        { tool: 'mysql_query', call_id: 'a', purpose: '查询活跃连接' },
        '采集中'
      ],
      ['tool.started', { tool: 'mysql_query', call_id: 'a' }, '采集中'],
      [
        'tool.started',
        { tool: 'mysql_query', call_id: 'b', purpose: '查询锁等待' },
        '采集中'
      ],
      [
        'tool.completed',
        { tool: 'mysql_query', call_id: 'a', duration_ms: 420 },
        '采集中'
      ],
      [
        'tool.completed',
        { tool: 'mysql_query', call_id: 'b', duration_ms: 560 },
        '采集中'
      ],
      [
        'tool.failed',
        {
          tool: 'mysql_query',
          call_id: 'c',
          purpose: '核查订单库的连接池和等待锁的会话'.repeat(8)
        },
        '采集中'
      ],
      ['tool.started', { tool: 'mysql_query', call_id: 'd' }, '采集中'],
      ['tool.completed', { tool: 'mysql_query', call_id: 'd' }, '采集中'],
      ['phase.changed', { phase: 'analyzing' }, '分析中']
    ] as const) {
      await page.evaluate(
        (detail) =>
          window.dispatchEvent(
            new CustomEvent('diagnosis-test-event', { detail })
          ),
        {
          type,
          data: JSON.stringify({ run_id: 'live', attempt: 1, ...payload }),
          lastEventId: String(++id)
        }
      );
      await expect(header).toHaveText(label);
      await expect(history).toHaveText(label);
      const active = page.locator('.diagnosis-live-action.running');
      const group = page
        .locator('.diagnosis-live-action.summary')
        .filter({ hasText: '调用工具' });
      const children = page.locator('.diagnosis-live-action.child');
      if (type === 'tool.started' && payload.call_id === 'd') {
        const statuses = children.locator('.diagnosis-live-action-status');
        await expect(statuses).toHaveText([
          '已完成',
          '已完成',
          '已失败',
          '执行中'
        ]);
        const colors = await statuses.evaluateAll((nodes) =>
          nodes.map((node) => getComputedStyle(node).color)
        );
        expect(new Set(colors).size).toBe(3);
        const desktop = page.viewportSize();
        for (const width of [1280, 390]) {
          await page.setViewportSize({ width, height: 850 });
          const failed = statuses.nth(2);
          await expect(failed).toBeVisible();
          expect(
            await failed.evaluate((node) => {
              const bounds = node.getBoundingClientRect();
              const row = node.closest('button')?.getBoundingClientRect();
              if (!row) return false;
              return (
                node.scrollWidth <= node.clientWidth &&
                bounds.left >= row.left &&
                bounds.right <= row.right &&
                bounds.right <= window.innerWidth
              );
            })
          ).toBe(true);
        }
        if (desktop) await page.setViewportSize(desktop);
      }
      if (type === 'tool.completed' && payload.call_id === 'd') {
        await expect(group.locator('.diagnosis-live-action-status')).toHaveText(
          '已失败'
        );
      }
      if (
        type === 'execution.skill.activated' &&
        payload.name === '数据库排查'
      ) {
        const skill = page
          .locator('.diagnosis-live-action')
          .filter({ hasText: '加载技能 数据库排查' });
        await expect(skill).toContainText('核对访问延迟');
        await expect(skill).toContainText('5ms');
        await expect(skill.locator('svg')).toBeVisible();
      }
      if (type === 'execution.skill.activated' && payload.name === '主机排查') {
        const skills = page
          .locator('.diagnosis-live-action.summary')
          .filter({ hasText: '加载技能' });
        await expect(skills).toContainText('加载技能 · 2 个动作');
        await expect(skills).toContainText('12ms');
        await expect(skills).toHaveAttribute('aria-expanded', 'false');
        await expect(children).toHaveCount(0);
        await skills.click();
        await expect(children).toHaveCount(2);
        await expect(children.first()).toContainText('数据库排查');
        await expect(children.last()).toContainText('主机排查');
        await children.first().click();
        await expect(page.locator('.diagnosis-live-action-detail')).toHaveCount(
          1
        );
        await children.first().click();
        await expect(skills).toHaveAttribute('aria-expanded', 'true');
        await expect(page.locator('.diagnosis-live-action-detail')).toHaveCount(
          0
        );
        await skills.click();
      }
      if (type === 'tool.started' && payload.call_id === 'b') {
        await expect(active).toHaveCount(2);
        await expect(active.first()).toContainText(
          'mysql_query · 查询活跃连接'
        );
        await expect(
          active.first().locator('.diagnosis-live-action-label')
        ).toHaveCSS('animation-name', 'diagnosis-action-shine');
        await active.first().hover();
        await expect(active.first()).not.toHaveCSS(
          'background-color',
          'rgba(0, 0, 0, 0)'
        );
        await expect(active.last()).toHaveCSS(
          'background-color',
          'rgba(0, 0, 0, 0)'
        );
        await page.emulateMedia({ reducedMotion: 'reduce' });
        await expect(
          active.first().locator('.diagnosis-live-action-label')
        ).toHaveCSS('animation-name', 'none');
        await group.click();
        await expect(group).toHaveAttribute('aria-expanded', 'false');
        await expect(children).toHaveCount(0);
        await expect(group.locator('.current-action')).toHaveText([
          '调用工具 mysql_query · 查询活跃连接',
          '调用工具 mysql_query · 查询锁等待'
        ]);
      }
      if (type === 'tool.completed' && payload.call_id === 'a') {
        await expect(group.locator('.current-action')).toHaveText([
          '调用工具 mysql_query · 查询锁等待'
        ]);
        await group.click();
        await expect(active).toHaveCount(1);
        await expect(active).toContainText('查询锁等待');
        await expect(page.getByText('420ms', { exact: true })).toBeVisible();
        await group.click();
      }
      if (type === 'tool.completed' && payload.call_id === 'b') {
        await expect(active).toHaveCount(0);
        await expect(group).toContainText('2 个动作');
        await expect(group.locator('.current-action')).toHaveCount(0);
        await group.click();
        await expect(children).toHaveCount(2);
        const details = page.locator('.diagnosis-live-action-detail');
        await expect(details).toHaveCount(0);
        await children.first().click();
        await expect(details).toHaveCount(1);
        await children.first().click();
        await expect(group).toHaveAttribute('aria-expanded', 'true');
        await expect(children).toHaveCount(2);
        await expect(details).toHaveCount(0);
      }
    }
    const button = page.locator('.diagnosis-send-button');
    await expect(button).toHaveText('停止');
    await page.evaluate(
      (id) =>
        window.dispatchEvent(
          new CustomEvent('diagnosis-test-event', {
            detail: {
              type: 'assistant.completed',
              data: JSON.stringify({
                run_id: 'live',
                attempt: 1,
                text: '检查完成'
              }),
              lastEventId: String(id)
            }
          })
        ),
      ++id
    );
    await expect(button).toHaveText('发送');
  });

  test('shows a saved skill action and copies code from the enlarged button', async ({
    page
  }) => {
    await pageData(page);
    await page.addInitScript(() => {
      Object.defineProperty(navigator, 'clipboard', {
        value: {
          writeText: async (text: string) => {
            document.body.dataset.copied = text;
          }
        }
      });
    });
    const session = {
      id: ids.session,
      scope_id: ids.project,
      actor_user_id: user.id,
      title: '支付服务诊断',
      status: 'succeeded',
      created_at: user.created_at,
      updated_at: user.updated_at
    };
    await page.route(
      '**/api/v1/diagnosis-sessions/' + session.id + '/',
      (route) =>
        route.fulfill({
          json: {
            session,
            targets: [],
            evidence: [],
            causal_chains: [],
            events: [
              {
                id: 1,
                session_id: session.id,
                type: 'execution.skill.activated',
                created_at: user.created_at,
                payload: {
                  run_id: 'first',
                  attempt: 1,
                  name: '数据库排查',
                  source: 'user',
                  duration_us: 3300
                }
              },
              {
                id: 2,
                session_id: session.id,
                type: 'execution.skill.activated',
                created_at: user.created_at,
                payload: {
                  run_id: 'first',
                  attempt: 1,
                  name: '系统排查',
                  source: 'context',
                  duration_us: 2000
                }
              },
              {
                id: 3,
                session_id: session.id,
                type: 'execution.skill.activated',
                created_at: user.created_at,
                payload: {
                  run_id: 'first',
                  attempt: 1,
                  name: '锁分析',
                  activation: 'on_demand',
                  duration_us: 1000
                }
              }
            ],
            messages: [
              {
                id: 'answer',
                session_id: session.id,
                role: 'assistant',
                content: '```sql\nSELECT 1;\n```',
                created_at: user.created_at
              }
            ],
            runs: [
              {
                id: 'first',
                session_id: session.id,
                sequence: 1,
                attempt: 1,
                answer_message_id: 'answer',
                status: 'succeeded'
              }
            ]
          }
        })
    );
    await page.goto('/');
    await page.getByRole('button', { name: '诊断', exact: true }).click();
    const summary = page.locator('.diagnosis-process-summary');
    await expect(summary).toContainText('3 个动作');
    await summary.click();
    const skills = page.locator('.diagnosis-live-action.summary');
    await expect(skills).toHaveAttribute('aria-expanded', 'false');
    await expect(skills).toContainText('加载技能 · 2 个动作');
    await expect(page.getByText('加载技能 锁分析')).toBeVisible();
    await skills.click();
    const skill = page.locator('.diagnosis-live-action.child').first();
    await expect(skill).toContainText('加载技能 数据库排查');
    await skill.click();
    await expect(page.locator('.diagnosis-live-action-detail')).toContainText(
      'user'
    );
    await page.locator('.diagnosis-code-wrap').hover();
    const copy = page.getByRole('button', { name: '复制代码' });
    await expect(copy).toHaveCSS('width', '28px');
    await expect(copy.locator('.diagnosis-code-copy-icon')).toHaveCSS(
      'width',
      '16px'
    );
    await copy.click();
    await expect(page.locator('body')).toHaveAttribute(
      'data-copied',
      'SELECT 1;'
    );
    await expect(copy.locator('.diagnosis-code-copied-icon')).toBeVisible();
    await expect(copy.locator('.diagnosis-code-copy-icon')).toBeVisible();
  });

  test('forks a saved diagnosis answer and opens the private branch', async ({
    page
  }) => {
    await pageData(page);
    const source = {
      id: ids.session,
      scope_id: ids.project,
      actor_user_id: user.id,
      title: '支付服务诊断',
      status: 'succeeded',
      created_at: user.created_at,
      updated_at: user.updated_at
    };
    const branch = {
      ...source,
      id: 'new-session',
      title: '分叉 · 支付服务诊断'
    };
    for (const session of [source, branch]) {
      await page.route(
        '**/api/v1/diagnosis-sessions/' + session.id + '/',
        (route) =>
          route.fulfill({
            json: {
              session,
              targets: [],
              evidence: [],
              causal_chains: [],
              events: [],
              messages: [
                {
                  id: 'answer',
                  session_id: session.id,
                  role: 'assistant',
                  content: '服务运行正常',
                  created_at: new Date().toISOString()
                }
              ],
              runs: [
                {
                  id: 'first',
                  session_id: session.id,
                  sequence: 1,
                  answer_message_id: 'answer',
                  status: 'succeeded'
                }
              ]
            }
          })
      );
    }
    await page.route(
      '**/api/v1/diagnosis-sessions/' + source.id + '/messages/answer/fork',
      (route) => {
        expect(route.request().method()).toBe('POST');
        return route.fulfill({ status: 201, json: branch });
      }
    );
    await page.goto('/');
    await page.getByRole('button', { name: '诊断', exact: true }).click();
    await page.getByText('服务运行正常').hover();
    await page.getByRole('button', { name: '从此回答分叉' }).click();
    await expect(
      page.getByRole('heading', { name: branch.title })
    ).toBeVisible();
    await expect(page.locator('.diagnosis-session-row-f')).toHaveCount(2);
  });

  test('switches one diagnosis button from send to stop and back', async ({
    page
  }) => {
    await pageData(page);
    await page.route('**/api/v1/providers/available**', (route) =>
      route.fulfill({
        json: collection([
          {
            provider_id: ids.provider,
            name: 'Test Provider',
            models: [{ name: 'test-model', context_window: 8192 }],
            default: true
          }
        ])
      })
    );
    const message = {
      id: 'question',
      session_id: ids.session,
      role: 'user',
      content: '检查缓存',
      created_at: user.created_at
    };
    let status = 'succeeded';
    await page.route(
      '**/api/v1/diagnosis-sessions/' + ids.session + '**',
      (route) => {
        const path = new URL(route.request().url()).pathname;
        if (path.endsWith('/events')) return route.fallback();
        if (path.endsWith('/messages')) {
          status = 'collecting';
          return route.fulfill({ status: 201, json: message });
        }
        if (path.endsWith('/cancel')) {
          status = 'cancelled';
          return route.fulfill({ status: 204 });
        }
        return route.fulfill({
          json: {
            session: {
              id: ids.session,
              scope_id: ids.project,
              title: '支付服务诊断',
              status,
              provider_id: ids.provider,
              model_name: 'test-model',
              created_at: user.created_at,
              updated_at: user.updated_at
            },
            messages: status === 'succeeded' ? [] : [message],
            events: [],
            targets: [],
            evidence: [],
            causal_chains: [],
            runs:
              status === 'succeeded'
                ? []
                : [
                    {
                      id: 'active',
                      session_id: ids.session,
                      question_message_id: message.id,
                      status: status === 'collecting' ? 'running' : status,
                      sequence: 1,
                      attempt: 1
                    }
                  ]
          }
        });
      }
    );
    await page.goto('/');
    await page.getByRole('button', { name: '诊断', exact: true }).click();
    await expect(
      page.getByRole('heading', { name: '支付服务诊断' })
    ).toBeVisible();
    const input = page.getByRole('textbox', { name: '输入诊断问题' });
    const button = page.locator('.diagnosis-send-button');
    await input.fill(message.content);
    await expect(button).toBeEnabled();
    await expect(button).toHaveText('发送');
    await expect(button.locator('svg')).toBeVisible();
    const box = await button.boundingBox();
    await button.click();
    await expect(input.locator('.cm-placeholder')).toBeVisible();
    await expect(button).toHaveText('停止');
    await expect(button.locator('svg[fill="currentColor"]')).toBeVisible();
    await expect(
      page.getByRole('button', { name: '发送', exact: true })
    ).toHaveCount(0);
    await expect(page.getByRole('button', { name: '停止回答' })).toHaveCount(1);
    expect(await button.boundingBox()).toEqual(box);
    const cancelled = page.waitForRequest(
      (req) =>
        req.method() === 'POST' &&
        req.url().endsWith('/' + ids.session + '/cancel')
    );
    await button.click();
    await cancelled;
    await expect(button).toHaveText('发送');
    await expect(button).toBeDisabled();
  });

  for (const guidance of [false, true]) {
    test(`shows a follow-up in the ${guidance ? 'guidance queue' : 'conversation'} before snapshot refresh`, async ({
      page
    }) => {
      await pageData(page);
      await page.route('**/api/v1/providers/available**', (route) =>
        route.fulfill({
          json: collection([
            {
              provider_id: ids.provider,
              provider_name: 'Test Provider',
              models: [{ name: 'test-model', context_window: 8192 }]
            }
          ])
        })
      );
      let sent = false;
      let release = () => {};
      const refreshed = new Promise<void>((resolve) => {
        release = resolve;
      });
      const message = {
        id: 'followup',
        session_id: ids.session,
        role: 'user',
        content: '进一步查询缓存',
        created_at: user.created_at,
        guidance_for: guidance ? 'active' : undefined
      };
      await page.route(
        '**/api/v1/diagnosis-sessions/' + ids.session + '**',
        async (route) => {
          const path = new URL(route.request().url()).pathname;
          if (path.endsWith('/messages')) {
            sent = true;
            return route.fulfill({ status: 201, json: message });
          }
          if (path.endsWith('/events')) return route.fallback();
          if (sent) await refreshed;
          return route.fulfill({
            json: {
              session: {
                id: ids.session,
                scope_id: ids.project,
                title: '支付服务诊断',
                status: 'collecting',
                provider_id: ids.provider,
                model_name: 'test-model',
                created_at: user.created_at,
                updated_at: user.created_at
              },
              messages: sent && !guidance ? [message] : [],
              queued_messages: sent && guidance ? [message] : [],
              runs: [
                {
                  id: 'active',
                  session_id: ids.session,
                  status: 'running',
                  sequence: 1,
                  attempt: 1
                }
              ],
              events: [],
              targets: [],
              evidence: [],
              causal_chains: []
            }
          });
        }
      );
      await page.goto('/');
      await page.getByRole('button', { name: '诊断', exact: true }).click();
      await expect(
        page.getByRole('heading', { name: '支付服务诊断' })
      ).toBeVisible();
      const composer = page.getByRole('textbox', { name: '输入诊断问题' });
      await composer.fill(message.content);
      await composer.press('Enter');
      const bubble = page
        .locator('.diagnosis-message-f.user')
        .filter({ hasText: message.content });
      const queue = page
        .locator('.diagnosis-guidance-item')
        .filter({ hasText: message.content });
      try {
        await expect(guidance ? queue : bubble).toBeVisible();
        await expect(guidance ? bubble : queue).toHaveCount(0);
      } finally {
        release();
      }
      await expect(composer.locator('.cm-placeholder')).toBeVisible();
      await expect(guidance ? queue : bubble).toHaveCount(1);
    });
  }

  test('restores a diagnosis session and its SSE-backed workbench', async ({
    page
  }) => {
    await pageData(page);
    await page.goto('/');
    await page.getByRole('button', { name: '诊断', exact: true }).click();
    await expect(
      page.getByRole('heading', { name: '支付服务诊断' })
    ).toBeVisible();
    await expect(
      page.getByText('已完成', { exact: true }).first()
    ).toBeVisible();
    const expand = page.getByRole('button', { name: '展开诊断上下文' });
    if (await expand.isVisible()) await expand.click();
    const coverage = page.getByRole('region', { name: '对象覆盖状态' });
    await expect(coverage).toBeHidden();
    const panel = page.locator('.diagnosis-context-panel-f');
    const headerSize = () =>
      panel
        .locator('.diagnosis-panel-top, .diagnosis-context-tabs')
        .evaluateAll((els) =>
          els.map((el) => el.getBoundingClientRect().height)
        );
    const header = await headerSize();
    expect(header).toHaveLength(2);
    await page.getByRole('tab', { name: '证据链', exact: true }).click();
    await expect(
      coverage
        .getByRole('listitem')
        .filter({ hasText: /resource-1\s*读取完成/ })
    ).toBeVisible();
    await panel.locator('.diagnosis-evidence-pane').evaluate((el) => {
      const content = document.createElement('div');
      content.style.minHeight = '1600px';
      el.append(content);
    });
    expect(await headerSize()).toEqual(header);
    await page.getByRole('tab', { name: '上下文', exact: true }).click();
    expect(await headerSize()).toEqual(header);
  });
});

test('observability unifies user input and distinguishes every step kind', async ({
  page
}) => {
  await pageData(page, false, true);
  const record = {
    id: 'inspection:one',
    title: '主机巡检',
    kind: 'inspection',
    status: 'succeeded',
    created_at: user.created_at
  };
  const steps = [
    { kind: 'user_input', name: '人工输入', input: '检查内存' },
    {
      kind: 'user_input',
      name: '自动输入 · 巡检',
      input: '检查主机',
      metadata: { trigger: 'manual' }
    },
    {
      kind: 'tool',
      name: 'load_resource_context',
      input: { targets: ['target_1'] },
      metadata: {
        resource: { target: 'target_1', name: '订单库', kind: 'PostgreSQL' }
      }
    },
    ...[
      'execution',
      'skill',
      'expert',
      'model',
      'causal_chain',
      'knowledge',
      'workflow',
      'evidence'
    ].map((kind) => ({ kind, name: kind }))
  ].map((step, index) => ({
    ...step,
    id: String(index),
    started_at: user.created_at,
    status: 'succeeded'
  }));
  await page.route('**/observability/executions**', (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith('/stream'))
      return route.fulfill({
        contentType: 'text/event-stream',
        body: ': connected\n\n'
      });
    return route.fulfill({
      json: path.endsWith('/executions')
        ? {
            ...collection([record]),
            summary: {
              total: 1,
              succeeded: 1,
              active: 0,
              failed: 0,
              kind_counts: { inspection: 1 }
            }
          }
        : { record, steps }
    });
  });
  await page.goto('./');
  await page.getByRole('button', { name: '观测', exact: true }).click();
  for (const view of ['流程图', '瀑布图']) {
    await page.getByRole('button', { name: view, exact: true }).click();
    const inputs = page.locator('.trace-flow .trace-node-kind-user_input');
    await expect(inputs.locator('.trace-node-kind-label')).toHaveText([
      '用户输入',
      '用户输入'
    ]);
    const icons = await inputs
      .locator('svg')
      .evaluateAll((nodes) => nodes.map((node) => node.innerHTML));
    expect(icons).toHaveLength(2);
    expect(icons[0]).toBe(icons[1]);
    for (const theme of ['light', 'dark']) {
      await page.evaluate(
        (value) => (document.documentElement.dataset.theme = value),
        theme
      );
      const colors = await page
        .locator('.trace-flow .trace-node-kind-label')
        .evaluateAll((nodes) =>
          nodes.map((node) => getComputedStyle(node).color)
        );
      expect(colors[0]).toBe(colors[1]);
      expect(new Set(colors).size).toBe(10);
    }
    await inputs.first().click();
    const detail = page.locator('.trace-detail');
    await expect(detail).toContainText('检查内存');
    await inputs.last().click();
    await expect(detail).toContainText('手动触发');
    await expect(detail).toContainText('自动输入 · 巡检');
    await page.keyboard.press('Escape');
    await page
      .locator('.trace-flow')
      .getByText('加载订单库（PostgreSQL）')
      .click();
    await expect(detail.locator('.trace-payload').first()).toContainText(
      '订单库'
    );
    await expect(detail.locator('.trace-payload').first()).toContainText(
      'target_1'
    );
    await page.keyboard.press('Escape');
  }
});

test('observability fills remaining height and scrolls panels independently', async ({
  page
}) => {
  await pageData(page, false, true);
  const records = Array.from({ length: 50 }, (_, i) => ({
    id: String(i),
    title: '服务状态检查 ' + i,
    kind: 'inspection',
    status: 'succeeded',
    created_at: user.created_at
  }));
  const steps = records.map(({ id }) => ({
    id,
    kind: 'tool',
    name: '读取资源 ' + id,
    status: 'succeeded',
    started_at: user.created_at,
    error: '详细记录 '.repeat(600)
  }));
  await page.route('**/observability/executions**', (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith('/stream'))
      return route.fulfill({
        contentType: 'text/event-stream',
        body: ': connected\n\n'
      });
    return route.fulfill({
      json: path.endsWith('/executions')
        ? {
            ...collection(records),
            summary: {
              total: 50,
              succeeded: 50,
              active: 0,
              failed: 0,
              kind_counts: { inspection: 50 }
            }
          }
        : { record: records[0], steps }
    });
  });
  await page.goto('./');
  await page.getByRole('button', { name: '观测', exact: true }).click();
  const detail = page.locator('.trace-detail');
  const flow = page.locator('.trace-flow');
  const flowScroll = flow.locator('.trace-flow-scroll');
  const firstNode = flow.locator('.flow-select').first();
  await expect(firstNode).toBeVisible();
  await expect(flowScroll).toHaveCSS('scrollbar-width', 'thin');
  await expect(detail).toHaveCount(0);
  await expect(
    page.locator('.observability-toolbar .date-range-trigger')
  ).toHaveCSS('height', '35px');
  const workspace = page.locator('.observability-workspace');
  await expect(workspace.locator('.trace-flow-heading')).toHaveCSS(
    'border-bottom-width',
    '0px'
  );
  for (const [width, height] of [
    [1600, 900],
    [1600, 1440],
    [1600, 1600],
    [960, 1150],
    [390, 1450],
    [1280, 540]
  ]) {
    await page.setViewportSize({ width, height });
    await firstNode.click({ trial: true });
    const before = await flow.boundingBox();
    await firstNode.click();
    await expect(detail).toBeVisible();
    expect(await flow.boundingBox()).toEqual(before);
    const record = await workspace
      .locator('.trace-record')
      .first()
      .boundingBox();
    const summary = await workspace
      .locator('.trace-flow-summary')
      .boundingBox();
    expect(summary?.height).toBe(record?.height);
    expect(
      (await detail.locator('.trace-detail-heading').boundingBox())?.height
    ).toBe(record?.height);
    const box = await workspace.evaluate((el) => ({
      ...el.getBoundingClientRect().toJSON(),
      bottom: el.getBoundingClientRect().bottom,
      overflow: document.documentElement.scrollWidth - innerWidth
    }));
    const overlay = (await detail.boundingBox())!;
    expect(Math.abs(overlay.x + overlay.width - box.right)).toBeLessThan(1);
    expect(Math.abs(overlay.y + overlay.height - box.bottom)).toBeLessThan(1);
    expect(
      Math.abs(
        overlay.width - (width > 1100 ? (box.width - 30) / 4 : box.width)
      )
    ).toBeLessThan(1);
    const tracks = width > 1100 ? 1 : width > 760 ? 2 : 3;
    expect(
      Math.abs(overlay.height - ((box.height + 10) / tracks - 10))
    ).toBeLessThan(1);
    expect(Math.abs(before!.x + before!.width - box.right)).toBeLessThan(1);
    expect(box.overflow).toBeLessThanOrEqual(0);
    if (height > 540)
      expect(Math.abs(height - box.bottom - 24)).toBeLessThan(2);
    else expect(box.height).toBeGreaterThanOrEqual(320);
    await detail.getByRole('button', { name: '关闭节点详情' }).click();
    await expect(detail).toHaveCount(0);
  }
  await page.setViewportSize({ width: 1440, height: 900 });
  const zoomIn = flow.getByRole('button', { name: '放大画布' });
  const zoomOut = flow.getByRole('button', { name: '缩小画布' });
  const resetZoom = flow.getByRole('button', { name: '重置画布缩放' });
  const initial = (await firstNode.boundingBox())!;
  await zoomIn.click();
  await expect(resetZoom).toHaveText('110%');
  expect((await firstNode.boundingBox())!.width).toBeCloseTo(
    initial.width * 1.1,
    0
  );
  await firstNode.click();
  await detail.locator('.trace-detail-heading').click();
  await expect(detail).toBeVisible();
  await flow.locator('.flow-select').nth(1).click();
  await expect(detail.locator('.trace-detail-heading')).toContainText(
    '读取资源 1'
  );
  await flowScroll.click({ position: { x: 15, y: 15 } });
  await expect(detail).toHaveCount(0);
  await page.getByRole('button', { name: '瀑布图' }).click();
  await expect(resetZoom).toHaveText('100%');
  const waterfallNode = flow.locator('.trace-node').first();
  const original = (await waterfallNode.boundingBox())!;
  await zoomOut.click();
  await expect(resetZoom).toHaveText('90%');
  expect((await waterfallNode.boundingBox())!.height).toBeCloseTo(
    original.height * 0.9,
    0
  );
  await waterfallNode.click();
  await expect(detail).toBeVisible();
  await flowScroll.click({ position: { x: 15, y: 15 } });
  await expect(detail).toHaveCount(0);
  const viewportBox = (await flowScroll.boundingBox())!;
  const wheel = {
    clientX: viewportBox.x + 150,
    clientY: viewportBox.y + 90,
    deltaY: -100,
    ctrlKey: true
  };
  await flowScroll.dispatchEvent('wheel', wheel);
  await expect(resetZoom).toHaveText('100%');
  await flowScroll.dispatchEvent('wheel', wheel);
  await expect(resetZoom).toHaveText('110%');
  expect((await waterfallNode.boundingBox())!.width).toBeCloseTo(
    original.width * 1.1,
    0
  );
  await resetZoom.click();
  await expect(resetZoom).toHaveText('100%');
  await expect(flowScroll).toHaveCSS('scrollbar-width', 'thin');
  await flow.locator('.trace-node').first().click();
  await expect(detail).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(detail).toHaveCount(0);
  await page.getByRole('button', { name: '流程图', exact: true }).click();
  await expect(resetZoom).toHaveText('110%');
  await resetZoom.click();
  await expect(resetZoom).toHaveText('100%');
  await firstNode.click();
  const scrolls = workspace.locator(
    '.trace-list-scroll,.trace-flow-scroll,.trace-detail-scroll'
  );
  await expect(scrolls).toHaveCount(3);
  for (let i = 0; i < 3; i++) {
    const positions = await scrolls.evaluateAll((els, index) => {
      els[index].scrollTop = 40;
      return els.map((el) => el.scrollTop);
    }, i);
    expect(positions[i]).toBe(40);
    expect(positions.slice(i + 1).every((top) => top === 0)).toBeTruthy();
  }
  await workspace.locator('.trace-record').nth(1).click();
  await expect(detail).toHaveCount(0);
});

test('inspection links tasks and reports and preserves event paging and scroll', async ({
  page
}) => {
  await pageData(page, false, true);
  const task = {
    id: 'task-a',
    name: '核心服务检查',
    description: '检查核心服务',
    scope_id: ids.team,
    cron: '0 * * * *',
    status: 'active',
    target_scope_ids: [ids.team],
    target_resource_ids: [],
    target_application_ids: [],
    labels: { env: 'prod' },
    last_run: {
      id: 'run-a',
      window_start: user.created_at,
      status: 'succeeded'
    }
  };
  const event = {
    id: 'run-a',
    tid: task.id,
    task: '改名前任务',
    scope: 'team',
    sid: ids.team,
    sname: '生产',
    actor: '巡检员',
    trigger: 'manual',
    level: 'warning',
    duration: 1300,
    unchecked: ['网关'],
    ctime: user.created_at,
    content: '**检查完成**',
    labels: {},
    notification_status: 'skipped'
  };
  let params = new URLSearchParams();
  await page.route('**/inspection-tasks?**', (r) =>
    r.fulfill({ json: collection([task]) })
  );
  await page.route('**/inspection-runs?**', (r) =>
    r.fulfill({
      json: collection([
        {
          id: event.id,
          task_id: task.id,
          scope_id: ids.team,
          trigger: 'manual',
          status: 'succeeded',
          window_start: event.ctime,
          result_level: 'warning'
        }
      ])
    })
  );
  await page.route('**/inspection-events?**', (r) => {
    params = new URL(r.request().url()).searchParams;
    const next =
      params.has('cursor') || params.has('event_id') ? null : 'second';
    const items = next
      ? Array.from({ length: 20 }, (_, i) => ({
          ...event,
          level: ['warning', 'critical', 'notice', 'info'][i % 4],
          id: 'row-' + i
        }))
      : [event];
    return r.fulfill({ json: { items, total: null, next, has_more: !!next } });
  });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('./');
  await page.getByRole('button', { name: '巡检', exact: true }).click();
  const tasks = page.getByRole('tab', { name: '巡检任务' }),
    events = page.getByRole('tab', { name: '巡检事件' });
  const actions = page
    .locator('.inspection-task-panel .task-table-actions')
    .first();
  for (const name of ['任务标签', '任务状态']) {
    await expect(page.getByRole('columnheader', { name })).toBeVisible();
  }
  await expect(page.locator('.task-name-cell strong').first()).toHaveCSS(
    'font-size',
    '12px'
  );
  await expect(page.locator('.task-name-cell small').first()).toHaveCSS(
    'font-size',
    '10px'
  );
  await expect(actions).toHaveCSS('justify-content', 'center');
  await expect(page.locator('.inspection-task-panel th').last()).toHaveCSS(
    'text-align',
    'center'
  );
  await page.getByRole('button', { name: '查看事件', exact: true }).click();
  await expect(
    page.getByRole('button', { name: '取消关联筛选' })
  ).toBeVisible();
  expect(params.get('task_id')).toBe(task.id);
  const view = page.locator('.inspection-events');
  const heading = view.locator('.inspection-event-heading');
  const clear = heading.locator('.clear-filter');
  await expect(
    heading.locator('.clear-filter + .search-input-shell')
  ).toBeVisible();
  await expect(heading.locator('.date-range-trigger')).toHaveCSS(
    'height',
    '35px'
  );
  const refresh = heading
    .locator('.search-input-shell + .searchable-heading-actions')
    .getByRole('button', { name: '刷新巡检事件' });
  await expect(refresh).toBeVisible();
  const refreshed = page.waitForRequest('**/inspection-events?**');
  await refresh.click();
  expect(new URL((await refreshed).url()).searchParams.get('task_id')).toBe(
    task.id
  );
  await expect(clear).toBeVisible();
  const scroll = view.locator('.expandable-table-scroll');
  await view.getByRole('button', { name: '选择事件完成时间范围' }).click();
  await page.getByRole('button', { name: '近 1 小时', exact: true }).click();
  await expect.poll(() => params.get('from')).toBeTruthy();
  const from = params.get('from');
  await expect(view.locator('tbody > tr')).toHaveCount(20);
  const severity = view.locator('.inspection-severity').first();
  await expect(severity).toHaveText('警告');
  await expect(severity).toHaveCSS('font-size', '12px');
  await expect(view.locator('thead th').last()).toHaveCSS(
    'text-align',
    'center'
  );
  await expect(view.locator('tbody tr').first().locator('td').last()).toHaveCSS(
    'text-align',
    'center'
  );
  for (const theme of ['dark', 'light']) {
    await page.evaluate(
      (value) => (document.documentElement.dataset.theme = value),
      theme
    );
    const samples = await view
      .locator('.inspection-severity')
      .evaluateAll((nodes) => {
        const context = document.createElement('canvas').getContext('2d')!;
        function luminance(color: string) {
          context.fillStyle = color;
          context.fillRect(0, 0, 1, 1);
          const [r, g, b] = Array.from(
            context.getImageData(0, 0, 1, 1).data,
            (v) => {
              const c = v / 255;
              return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
            }
          );
          return 0.2126 * r + 0.7152 * g + 0.0722 * b;
        }
        return nodes.slice(0, 4).map((node) => {
          const color = getComputedStyle(node).color;
          const fg = luminance(color);
          const bg = luminance(
            getComputedStyle(node.closest('td')!).backgroundColor
          );
          return {
            color,
            ratio: (Math.max(fg, bg) + 0.05) / (Math.min(fg, bg) + 0.05)
          };
        });
      });
    expect(new Set(samples.map((sample) => sample.color)).size).toBe(4);
    for (const sample of samples)
      expect(sample.ratio, theme + ' ' + sample.color).toBeGreaterThanOrEqual(
        4.5
      );
  }
  expect(
    (await view.locator('.locate-task').first().boundingBox())!.height
  ).toBeLessThan(32);
  await scroll.evaluate((el) => (el.scrollTop = 90));
  await tasks.click();
  await tasks.press('ArrowRight');
  await expect(events).toHaveAttribute('aria-selected', 'true');
  expect(await scroll.evaluate((el) => el.scrollTop)).toBe(90);
  await view.getByRole('button', { name: '下一页' }).click();
  await expect(view.locator('.pagination')).toContainText('第 2 页');
  expect(params.get('cursor')).toBe('second');
  expect(params.get('from')).toBe(from);
  await view.getByRole('button', { name: '展开 改名前任务 的事件' }).click();
  await expect(view.locator('.event-report')).toContainText('检查完成');
  await tasks.click();
  await events.click();
  await expect(view.locator('.delivery-state')).toHaveText('不投递');
  await page.route('**/inspection-events/run-a/notifications?**', (route) =>
    route.fulfill({
      json: {
        total: 0,
        items: [],
        failed: 0,
        skip_reason: '手动巡检不执行通知投递。'
      }
    })
  );
  await view.getByRole('tab', { name: '通知记录' }).click();
  await expect(view.locator('.event-report')).toContainText(
    '手动巡检不执行通知投递'
  );
  await view.getByRole('tab', { name: '事件字段' }).click();
  await expect(view.locator('.event-fields tbody tr')).toHaveCount(23);
  await expect(view.locator('.event-fields')).not.toContainText('notify');
  await expect(view.locator('.event-fields')).toContainText('分级依据');
  const taskRequest = page.waitForRequest(
    (r) =>
      r.url().includes('inspection-tasks?') &&
      r.url().includes('task_id=task-a')
  );
  await view.getByRole('button', { name: '查看任务' }).click();
  await taskRequest;
  await expect(
    page.getByRole('button', { name: '折叠 核心服务检查' })
  ).toBeVisible();
  await expect(page.getByLabel('搜索巡检任务')).toHaveValue(event.task);
  await page.locator('.inspection-task-detail.description strong').hover();
  await expect(page.getByRole('tooltip')).toHaveCount(0);
  await expect(page.getByText('清空筛选')).toHaveCount(0);
  await page.getByRole('button', { name: '查看报告', exact: true }).click();
  await expect(view.locator('.event-report')).toContainText('网关');
  expect(params.get('event_id')).toBe(event.id);
  await page.getByRole('button', { name: '查看今日巡检事件' }).click();
  await expect.poll(() => params.has('event_id')).toBe(false);
  expect(params.get('to')).toBeTruthy();
  for (const width of [1440, 1024, 768, 390, 320]) {
    await page.setViewportSize({ width, height: 900 });
    const box = await page.locator('.inspection-content').boundingBox();
    expect(
      Math.abs(900 - box!.y - box!.height - 24),
      String(width)
    ).toBeLessThan(1);
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth)
    ).toBe(width);
    await expect(view.locator('.pagination')).toBeInViewport({ ratio: 1 });
    await expect(view.getByRole('textbox')).toBeInViewport({ ratio: 1 });
    const toolbarLayout = () =>
      heading.evaluate((el) => {
        const search = el
          .querySelector('.search-input-shell')!
          .getBoundingClientRect();
        const clear = el
          .querySelector('.clear-filter')!
          .getBoundingClientRect();
        return {
          height: el.clientHeight,
          sameLine:
            clear.right <= search.left &&
            clear.top < search.bottom &&
            search.top < clear.bottom
        };
      });
    const before = await toolbarLayout();
    expect(before.sameLine).toBe(true);
    if (width >= 1024) expect(before.height).toBe(60);
    await clear.click();
    await expect
      .poll(
        () => params.has('from') || params.has('to') || params.has('task_id')
      )
      .toBe(false);
    await expect(clear).toBeHidden();
    expect(await toolbarLayout()).toEqual(before);
    await heading.getByRole('button', { name: '警告' }).click();
    await expect.poll(() => params.get('level')).toBe('warning');
    expect(await toolbarLayout()).toEqual(before);
  }
});

test('inspection discovers new runs, separates attempt evidence and releases collapsed history', async ({
  page
}) => {
  await pageData(page, false, true);
  const task = {
    id: 'live-task',
    name: '自动巡检示例',
    description:
      '检查服务状态、最近一小时的请求时延和错误率。\n核对日志和指标，说明异常影响并给出处理建议。',
    scope_id: ids.team,
    cron: '* * * * *',
    status: 'active',
    labels: {},
    target_scope_ids: [],
    target_resource_ids: [],
    target_application_ids: []
  };
  const last = {
    id: 'live-run',
    window_start: user.created_at,
    status: 'running'
  };
  const overviewLoaded = page.waitForResponse('**/inspection-runs?**');
  await page.goto('./');
  await overviewLoaded;
  let historyReads = 0;
  let polls = 0;
  const directories: string[] = [];
  await page.route('**/inspection-tasks?**', (route) =>
    route.fulfill({ json: collection([task]) })
  );
  await page.route('**/inspection-summary?**', (route) => {
    const visible = new URL(route.request().url()).searchParams.getAll(
      'task_id'
    );
    if (visible.includes(task.id)) polls++;
    return route.fulfill({
      json: {
        latest_event_id: last.status === 'succeeded' ? last.id : '',
        last_runs: visible.includes(task.id) ? { [task.id]: last } : {}
      }
    });
  });
  await page.route('**/inspection-runs?**', (route) => {
    historyReads++;
    const query = new URL(route.request().url()).searchParams;
    if (query.get('view') === 'summary') {
      return route.fulfill({
        json: collection([
          {
            ...last,
            task_id: task.id,
            scope_id: ids.team,
            trigger: 'schedule',
            summary: true,
            result_level: 'info',
            estimated: true,
            total_tokens: 101
          }
        ])
      });
    }
    expect(query.get('run_id')).toBe(last.id);
    const done = last.status === 'succeeded';
    const attempts = [1, 2].slice(0, done ? 2 : 1).map((n) => ({
      attempt: n,
      error_code: n === 1 ? 'timeout' : '',
      completed_at: user.created_at,
      tool_call_count: 1,
      total_tokens: 10,
      execution_ids: ['exec-' + n]
    }));
    return route.fulfill({
      json: collection([
        {
          ...last,
          task_id: task.id,
          scope_id: ids.team,
          trigger: 'schedule',
          attempts,
          report_attempt: attempts.length,
          execution_ids: attempts.at(-1)?.execution_ids,
          content: done ? '新正文' : '首次正文',
          result_level: 'info'
        }
      ])
    });
  });
  await page.route('**/ai-executions/*/evidence?**', (route) => {
    directories.push(
      new URL(route.request().url()).pathname.split('/').at(-2) ?? ''
    );
    return route.fulfill({ json: collection([]) });
  });
  await page.getByRole('button', { name: '巡检', exact: true }).click();
  const row = page.getByRole('row').filter({ hasText: task.name }).first();
  await expect(row).toContainText('执行中', { timeout: 9000 });
  expect(historyReads).toBe(0);
  await row.getByRole('button', { name: /展开/ }).click();
  const details = page.locator('.inspection-task-details');
  const fields = details.locator('.inspection-task-detail');
  await expect(fields.locator('> span:first-child')).toHaveText([
    '任务描述',
    '定时计划',
    '巡检模型',
    '所属级别',
    '巡检目标',
    '使用技能',
    '使用专家（组）',
    '协同倾向',
    '执行预算',
    '调用 / Token 预算',
    '任务标签',
    '状态'
  ]);
  expect(
    await fields.evaluateAll((cells) => {
      const rows = new Map<number, number>();
      for (const cell of cells) {
        const y = cell.getBoundingClientRect().top;
        rows.set(y, (rows.get(y) ?? 0) + 1);
      }
      return [...rows.values()];
    })
  ).toEqual([4, 4, 4]);
  const description = details.locator('.description strong');
  await expect(description).toHaveCSS('text-overflow', 'ellipsis');
  await description.hover();
  const tooltip = page.getByRole('tooltip');
  await expect(tooltip).toHaveText(task.description);
  await expect(tooltip).toHaveCSS('white-space', 'pre-wrap');
  await page.mouse.move(0, 0);
  await expect(tooltip).toHaveCount(0);
  const article = page.locator('.history-run');
  await expect(article).toContainText('约 101 Tokens');
  await article.getByRole('button', { name: '查看执行详情' }).click();
  await expect(article).toContainText('报告来自第 1 次尝试');
  await article.getByText('巡检报告', { exact: true }).click();
  await expect(article).toContainText('首次正文');
  await expect.poll(() => directories).toEqual([]);
  last.status = 'succeeded';
  await expect(article).toContainText('报告来自第 2 次尝试', { timeout: 9000 });
  await article.getByText('巡检报告', { exact: true }).click();
  await expect(article).toContainText('新正文');
  await expect.poll(() => directories).toEqual([]);
  await expect(page.locator('#inspection-events-tab i')).toBeVisible();
  await row.getByRole('button', { name: /折叠/ }).click();
  await expect(article).toHaveCount(0);
  const count = historyReads;
  const before = polls;
  last.id = 'later-run';
  await expect.poll(() => polls, { timeout: 9000 }).toBeGreaterThan(before);
  expect(historyReads).toBe(count);
});

test('inspection uses the same scope for tasks, runs, summary and events without a toggle', async ({
  page
}) => {
  await pageData(page, false, true);
  await page.goto('./');
  await page.route('**/inspection-tasks?**', (route) =>
    route.fulfill({
      json: collection([
        {
          id: 'scope-task',
          scope_id: new URL(route.request().url()).searchParams.get('scope_id'),
          name: '范围巡检',
          target_scope_ids: [],
          target_resource_ids: [],
          target_application_ids: [],
          labels: {},
          status: 'active'
        }
      ])
    })
  );
  const requests = ['tasks', 'runs', 'summary', 'events'].map((name) =>
    page.waitForRequest((request) =>
      new URL(request.url()).pathname.endsWith('/inspection-' + name)
    )
  );
  await page.getByRole('button', { name: '巡检', exact: true }).click();
  await page.getByRole('button', { name: '展开 范围巡检' }).click();
  const urls = (await Promise.all(requests)).map(
    (request) => new URL(request.url())
  );
  expect(urls[0].searchParams.get('scope_id')).toBeTruthy();
  for (const url of urls) {
    expect(url.searchParams.get('scope_id')).toBe(
      urls[0].searchParams.get('scope_id')
    );
    expect(url.searchParams.has('current_only')).toBe(false);
  }
  await expect(page.getByRole('checkbox', { name: '仅当前范围' })).toHaveCount(
    0
  );
});

async function expectInspectionDialogFitsForm(page: Page) {
  const content = page.locator('.inspection-task-dialog .modal-dialog-content');
  const gap = await content.evaluate((el) => {
    const bottom = el.querySelector('form')?.getBoundingClientRect().bottom;
    if (!bottom) throw new Error('Missing inspection form');
    return el.getBoundingClientRect().bottom - bottom;
  });
  expect(gap).toBeGreaterThanOrEqual(0);
  expect(gap).toBeLessThanOrEqual(16);
}

test('inspection editor fills its row and displays localized application types', async ({
  page
}) => {
  await page.setViewportSize({ width: 1440, height: 1000 });
  await pageData(page, false, true);
  await page.route('**/inspection-applications?**', (route) =>
    route.fulfill({
      json: collection(
        ['virtual_machine', 'containerized', 'cloud_native'].map(
          (runtime_kind, i) => ({
            id: String(i),
            name: '测试应用' + i,
            runtime_kind,
            instances: []
          })
        )
      )
    })
  );
  await page.goto('./');
  await page.getByRole('button', { name: '巡检', exact: true }).click();
  await page.getByRole('button', { name: '新增巡检', exact: true }).click();
  const form = page.locator('#inspection-task-form');
  const fields = form.locator('.inspection-primary-fields > .form-field');
  await expect(fields).toHaveCount(4);
  await expect(fields.nth(2)).toContainText('巡检模型');
  await expect(fields.nth(3)).toContainText('任务级别');
  const second = form.locator('.inspection-target-fields > .form-field');
  await expect(second).toHaveCount(2);
  await expect(second.nth(0)).toContainText('巡检目标');
  await expect(second.nth(1)).toContainText('任务标签');
  const [target, tags] = await second.evaluateAll((els) =>
    els.map((el) => el.getBoundingClientRect().toJSON())
  );
  expect(Math.abs(target.width - tags.width)).toBeLessThan(1);
  expect(target.top).toBe(tags.top);
  const boxes = await fields.evaluateAll((els) =>
    els.map((el) => el.getBoundingClientRect().toJSON())
  );
  for (const box of boxes) {
    expect(Math.abs(box.width - boxes[0].width)).toBeLessThan(1);
    expect(Math.abs(box.top - boxes[0].top)).toBeLessThan(1);
  }
  const link = form
    .locator('.form-field-heading')
    .getByRole('button', { name: '插入模板' });
  await expect(link).toHaveCSS('font-size', '12px');
  const policy = form.getByRole('radiogroup', { name: '通知策略' });
  await expect(policy).toHaveCount(0);
  const templateRect = (await link.boundingBox())!;
  const headingRect = (await form
    .locator('.form-field-heading')
    .filter({ hasText: '插入模板' })
    .boundingBox())!;
  expect(
    Math.abs(
      templateRect.x + templateRect.width - headingRect.x - headingRect.width
    )
  ).toBeLessThan(2);
  const advanced = form.getByRole('button', { name: '高级设置' });
  await expect(advanced).toHaveCSS('font-size', '13px');
  const checkDebugAlignment = async () => {
    const [toggle, debug, container] = await Promise.all([
      advanced.boundingBox(),
      form.locator('.inspection-debug-button').boundingBox(),
      form.boundingBox()
    ]);
    if (!toggle || !debug || !container)
      throw new Error('Missing inspection controls');
    expect(
      Math.abs(toggle.y + toggle.height / 2 - debug.y - debug.height / 2)
    ).toBeLessThan(1);
    expect(
      Math.abs(container.x + container.width - debug.x - debug.width)
    ).toBeLessThan(1);
  };
  await checkDebugAlignment();
  await expectInspectionDialogFitsForm(page);
  await advanced.click();
  await expect(form.getByLabel('超时（秒）')).toBeVisible();
  await checkDebugAlignment();
  await expectInspectionDialogFitsForm(page);
  await advanced.click();
  await expect(form.getByLabel('超时（秒）')).toBeHidden();
  await expectInspectionDialogFitsForm(page);
  await link.click();
  await form.getByLabel('巡检目标', { exact: true }).first().click();
  for (const label of ['虚拟机', '容器化', '云原生'])
    await expect(
      page.getByText('应用 · ' + label, { exact: true }).first()
    ).toBeVisible();
  await page.keyboard.press('Escape');
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(fields.first()).toBeVisible();
  const content = page.locator('.inspection-task-dialog .modal-dialog-content');
  await expect(page.locator('.inspection-task-dialog')).toBeInViewport({
    ratio: 1
  });
  await advanced.scrollIntoViewIfNeeded();
  await expect(advanced).toBeInViewport();
  expect(await content.evaluate((el) => el.scrollTop)).toBeGreaterThan(0);
  await checkDebugAlignment();
  expect(
    await fields.evaluateAll((els) =>
      els.every((el) => el.clientWidth === els[0].clientWidth)
    )
  ).toBeTruthy();
});

test('inspection debug tracks one run across close and reopen and shows early failures', async ({
  page
}) => {
  await pageData(page, false, true);
  await page.route('**/providers/available?**purpose=inspection', (route) =>
    route.fulfill({
      json: collection(
        ['甲', '乙'].map((name) => ({
          provider_id: name,
          name: '渠道' + name,
          models: [{ name: '同名模型' }]
        }))
      )
    })
  );
  await page.route('**/inspection-applications?**', (route) =>
    route.fulfill({
      json: collection([
        {
          id: 'app-debug',
          name: '调试应用',
          runtime_kind: 'containerized',
          instances: []
        }
      ])
    })
  );
  let posts = 0;
  let finished = false;
  await page.route('**/expert-groups?**', (route) =>
    route.fulfill({
      json: collection([
        {
          id: 'ops-team',
          scope_id: ids.platform,
          name: '巡检专家组',
          status: 'active'
        }
      ])
    })
  );
  await page.route('**/inspection-tasks/debug', (route) => {
    expect(route.request().postDataJSON()).toMatchObject({
      timeout_seconds: 300,
      max_tool_calls: 64,
      expert_group_id: 'ops-team',
      collaboration: 4
    });
    expect(route.request().postDataJSON()).toMatchObject({
      provider_id: '乙',
      model_name: '同名模型'
    });
    return route.fulfill({ status: 202, json: { run_id: 'debug-' + ++posts } });
  });
  await page.route('**/inspection-runs/debug-1/debug?**', (route) =>
    route.fulfill({
      json: finished
        ? {
            status: 'succeeded',
            steps: [
              {
                sequence: 4,
                type: 'tool.completed',
                call_id: 'db',
                tool: 'database_status',
                text: '',
                output: '{"status":"ok"}',
                duration_ms: 123
              },
              {
                sequence: 5,
                type: 'knowledge.completed',
                call_id: 'kb',
                tool: 'search',
                text: '',
                output: '{"hits":1}',
                duration_ms: 78
              },
              {
                sequence: 6,
                type: 'model.completed',
                iteration: 1,
                text: '',
                input_tokens: 24,
                output_tokens: 8,
                duration_ms: 50
              }
            ],
            event: {
              id: 'debug-1',
              tid: '',
              task: '调试巡检',
              labels: { env: 'prod' },
              sid: 'team',
              scope: 'team',
              sname: '运维',
              trigger: 'debug',
              uid: 'admin',
              actor: '管理员',
              ctime: '2026-01-01T10:00:00Z',
              duration: 400,
              status: 'succeeded',
              level: 'info',
              content: '## 运行正常',
              unchecked: []
            }
          }
        : {
            status: 'running',
            executor_name: '管理员',
            steps: [
              {
                sequence: 1,
                type: 'model.started',
                iteration: 1,
                text: 'test-model'
              },
              {
                sequence: 2,
                call_id: 'db',
                input: '{"db":"orders"}',
                type: 'tool.requested',
                tool: 'database_status',
                text: '查询数据库状态'
              },
              {
                sequence: 3,
                type: 'knowledge.requested',
                call_id: 'kb',
                tool: 'search',
                text: '查询手册'
              },
              { type: 'report', text: '正在生成的报告内容' }
            ]
          }
    })
  );
  await page.route('**/inspection-runs/debug-2/debug?**', (route) =>
    route.fulfill({
      json: { status: 'failed', steps: [], error_message: '目标不可用' }
    })
  );
  await page.goto('./');
  await page.getByRole('button', { name: '巡检', exact: true }).click();
  await page.getByRole('button', { name: '新增巡检', exact: true }).click();
  const form = page.locator('#inspection-task-form');
  await form.getByLabel('任务名称').fill('调试巡检');
  const level = form.getByRole('button', { name: '协同倾向', exact: true });
  await expect(level).toBeDisabled();
  await form
    .getByRole('button', { name: '使用专家或专家组', exact: true })
    .click();
  await page.getByText('巡检专家组', { exact: true }).click();
  await expect(level).toHaveText('谨慎协同');
  await level.click();
  await expect(
    page
      .getByRole('option')
      .filter({ hasText: /严格串行|谨慎协同|适度协同|积极协同|并行优先/ })
  ).toHaveCount(5);
  await page.getByText('积极协同', { exact: true }).click();
  await expect(level.locator('svg rect[opacity="1"]')).toHaveCount(4);

  const model = form.getByRole('button', { name: '巡检模型', exact: true });
  await expect(model).toHaveText('渠道甲 · 同名模型');
  await model.click();
  await form.getByRole('button', { name: '渠道乙', exact: true }).click();
  await form.getByRole('button', { name: '同名模型', exact: true }).click();
  await expect(model).toHaveText('渠道乙 · 同名模型');
  await expect(form.getByLabel('超时（秒）')).toHaveValue('300');
  await form.getByRole('button', { name: '插入模板' }).click();
  await form.getByLabel('巡检目标', { exact: true }).first().click();
  await page.getByText('调试应用', { exact: true }).first().click();
  await page.keyboard.press('Escape');
  await expect(
    form.locator('.inspection-target-fields > .form-field')
  ).toHaveCount(2);
  const button = form.locator('.inspection-debug-button');
  const secondary = page.getByRole('button', { name: '暂存', exact: true });
  for (const prop of [
    'font-size',
    'font-weight',
    'border-radius',
    'color',
    'background-color',
    'padding',
    'height'
  ]) {
    await expect(button).toHaveCSS(
      prop,
      await secondary.evaluate(
        (el, key) => getComputedStyle(el).getPropertyValue(key),
        prop
      )
    );
  }
  await button.click();
  const details = page.getByRole('dialog', { name: '巡检调试详情' });
  await expect(details).toContainText('查询数据库状态');
  const status = details.locator('.debug-status');
  await expect(status).toContainText('执行人 管理员');
  for (const theme of ['dark', 'light']) {
    await page.evaluate(
      (value) => (document.documentElement.dataset.theme = value),
      theme
    );
    const foreground = await details.evaluate(
      (el) => getComputedStyle(el).color
    );
    await expect(status).toHaveCSS('color', foreground);
    await expect(status.locator('svg')).toHaveCSS('stroke', foreground);
    await expect(status.locator('small')).toHaveCSS('color', foreground);
  }
  await expect(details).toContainText('正在生成的报告内容');
  await expect(page.getByText(/已忽略定时计划/)).toHaveCount(0);
  await details.getByRole('button', { name: '关闭' }).click();
  await expect(button).toBeDisabled();
  await expect(form.getByRole('button', { name: '高级设置' })).toHaveAttribute(
    'aria-expanded',
    'false'
  );
  await expect(button).toContainText('巡检中');
  await expect(form.getByText('查看详情')).toHaveCSS(
    'color',
    await form
      .getByText('插入模板')
      .evaluate((el) => getComputedStyle(el).color)
  );
  await form.getByText('查看详情').click();
  await expect(details).toContainText('test-model');
  const tool = details
    .locator('details')
    .filter({ hasText: 'database_status' });
  await tool.locator('summary').click();
  await expect(tool).toContainText('orders');
  finished = true;
  await expect(tool).toHaveCount(1);
  await expect(tool).toContainText('123 ms');
  await expect(tool.locator('pre').last()).toBeVisible();
  await expect(tool.locator('pre').last()).toContainText('ok');
  await expect(details.locator('aside dt')).toHaveCount(23);
  await expect(details.locator('summary')).toHaveCount(3);
  await expect(details.getByText('检索知识', { exact: true })).toBeVisible();
  await expect(
    details.getByRole('heading', { name: '运行正常' })
  ).toBeVisible();
  const stream = details.locator('.debug-stream');
  const preview = details.locator('aside');
  const desktop = await stream.boundingBox();
  expect((await preview.boundingBox())!.x).toBeGreaterThanOrEqual(
    desktop!.x + desktop!.width - 1
  );
  await page.setViewportSize({ width: 390, height: 844 });
  const mobile = await stream.boundingBox();
  expect((await preview.boundingBox())!.y).toBeGreaterThanOrEqual(
    mobile!.y + mobile!.height - 1
  );
  await expect(preview).toBeInViewport();
  await page.setViewportSize({ width: 1280, height: 800 });
  expect(posts).toBe(1);
  await page.keyboard.press('Escape');
  await expect(button).toBeEnabled();
  await expect(form.getByLabel('任务名称')).toHaveValue('调试巡检');
  await button.click();
  await expect(details.getByRole('alert')).toHaveText('目标不可用');
  await expect(details).not.toContainText('运行正常');
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(details.getByRole('button', { name: '关闭' })).toBeInViewport();
  await details.getByRole('button', { name: '关闭' }).click();
  await expect(button).toBeEnabled();
  const heading = form.locator('.inspection-advanced-heading');
  await expect(heading.getByText('查看详情')).toBeVisible();
  expect(await heading.evaluate((el) => el.scrollWidth - el.clientWidth)).toBe(
    0
  );
  expect(
    await button.evaluate((el) => el.getBoundingClientRect().height)
  ).toBeLessThanOrEqual(40);
  expect(posts).toBe(2);
});

test.describe('I009 inspection console', () => {
  test('saves and edits an inspection draft', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 1000 });
    await pageData(page, false, true);
    await page.route('**/providers/available?**purpose=inspection', (route) =>
      route.fulfill({
        json: collection([
          {
            provider_id: 'channel',
            name: '巡检渠道',
            models: [{ name: '测试模型' }]
          }
        ])
      })
    );
    await page.route(
      /\/api\/v1\/inspection-(applications|summary|events)\?/,
      (route) =>
        route.fulfill({
          json: route.request().url().includes('summary') ? {} : collection([])
        })
    );
    let task: Record<string, unknown> | undefined;
    await page.route(/\/api\/v1\/inspection-tasks(?:[/?]|$)/, async (route) => {
      const request = route.request();
      if (request.method() === 'GET')
        return route.fulfill({
          json: {
            items: task ? [task] : [],
            total: task ? 1 : 0,
            has_more: false,
            next: null
          }
        });
      task = {
        ...task,
        ...request.postDataJSON(),
        id: 'task-draft',
        revision: Number(task?.revision ?? 0) + 1
      };
      return route.fulfill({ json: task, status: 201 });
    });
    await page.goto('/');
    await page.getByRole('button', { name: '巡检', exact: true }).click();
    await page.getByRole('button', { name: '新增巡检', exact: true }).click();
    const form = page.locator('#inspection-task-form');
    await form.getByLabel('任务名称').fill('待配置巡检');
    await expect(
      page.getByRole('button', { name: '暂存', exact: true })
    ).toBeEnabled();
    const level = form.getByRole('button', { name: '任务级别', exact: true });
    await expect(level).toContainText('平台 · 验收平台');
    await level.click();
    await form.getByText('团队 · 平台工程', { exact: true }).click();
    await expect(level).toContainText('团队 · 平台工程');
    const picker = form.getByRole('button', { name: '巡检模型', exact: true });
    await expect(picker).toContainText('测试模型');
    await page.getByRole('button', { name: '暂存', exact: true }).click();
    await expect(page.getByText('待配置巡检', { exact: true })).toBeVisible();
    expect(task?.status).toBe('draft');
    expect(task?.scope_id).toBe(ids.team);
    expect(task).toMatchObject({
      provider_id: 'channel',
      model_name: '测试模型'
    });
    await page.getByRole('button', { name: '编辑', exact: true }).click();
    await expect(picker).toHaveText('巡检渠道 · 测试模型');
    await expectInspectionDialogFitsForm(page);
    await expect(level).toBeDisabled();
    await expect(level).toContainText('团队 · 平台工程');
    await form.getByRole('button', { name: '插入模板' }).click();
    await page.getByRole('button', { name: '暂存', exact: true }).click();
    await expect.poll(() => task?.description).toContain('业务目标');
    expect(task?.scope_id).toBe(ids.team);
  });
  test('shows persisted candidate states and evidence in inspection history', async ({
    page
  }) => {
    await pageData(page);
    await page.route(
      /\/api\/v1\/inspection-(applications|summary|events)\?/,
      (route) =>
        route.fulfill({
          json: route.request().url().includes('summary')
            ? {}
            : route.request().url().includes('events')
              ? { items: [], total: null, has_more: false, next: null }
              : []
        })
    );
    await page.route('**/api/v1/inspection-tasks?**', (route) =>
      route.fulfill({
        json: {
          items: [
            {
              id: 'task-1',
              scope_id: ids.team,
              name: 'Hourly health',
              cron: '0 * * * *',
              status: 'active',
              target_scope_ids: [],
              target_resource_ids: [],
              target_application_ids: [],

              labels: {}
            }
          ],
          total: 1,
          has_more: false,
          next: null
        }
      })
    );
    await page.route(
      '**/api/v1/ai-executions/execution-1/evidence?**',
      (route) => {
        const detail = new URL(route.request().url()).searchParams.has('id');
        return route.fulfill({
          json: collection([
            {
              id: 'evidence-1',
              execution_id: 'execution-1',
              source: 'database_status',
              status: 'succeeded',
              summary: 'database is reachable',
              ...(detail ? { content: 'database is reachable' } : {})
            }
          ])
        });
      }
    );
    await page.route('**/api/v1/inspection-runs?**', (route) =>
      route.fulfill({
        json: {
          items: [
            {
              id: 'run-1',
              task_id: 'task-1',
              scope_id: ids.team,
              trigger: 'manual',
              status: 'failed',
              result_level: 'warning',
              execution_ids: ['execution-1'],
              window_start: user.created_at,
              target_states: [
                {
                  resource_id: 'resource-1',
                  status: 'succeeded',
                  tool_calls: 1
                },
                {
                  resource_id: 'resource-2',
                  status: 'not_checked',
                  tool_calls: 0
                }
              ]
            }
          ],
          total: null,
          has_more: false,
          next: null
        }
      })
    );
    await page.goto('/');
    await page.getByRole('button', { name: '巡检', exact: true }).click();
    const row = page.getByRole('row').filter({ hasText: 'Hourly health' });
    await row.getByRole('button', { name: /展开/ }).click();
    await page.getByText('候选目标与采集记录', { exact: true }).click();
    const targets = page.getByRole('article').getByRole('listitem');
    await expect(targets).toHaveText([
      'resource-1 · 已完成',
      'resource-2 · 未采集'
    ]);
    await page.getByText('执行证据', { exact: true }).click();
    await page.getByRole('button', { name: /database_status/ }).click();
    await expect(
      page.getByText('"database is reachable"', { exact: true })
    ).toBeVisible();
  });
});

test('notification channel toolbar matches the model channel icons and interaction states', async ({
  page
}) => {
  await pageData(page, false, true);
  await page.goto('./');
  async function toolbarStyles(tab: string, selector: string) {
    await page.getByRole('button', { name: tab, exact: true }).click();
    const buttons = page.locator(selector).locator('button.icon-button');
    await expect(buttons).toHaveCount(2);
    const states = [];
    for (const button of await buttons.all()) {
      await expect(button).toBeEnabled();
      const style = () =>
        button.evaluate((el) => {
          const {
            width,
            height,
            color,
            backgroundColor,
            borderRadius,
            padding
          } = getComputedStyle(el);
          const icon = el.querySelector('svg');
          return {
            width,
            height,
            color,
            backgroundColor,
            borderRadius,
            padding,
            icon: icon?.getAttribute('width'),
            shape: icon?.innerHTML
          };
        });
      await page.mouse.move(0, 0);
      states.push(await style());
      await button.hover();
      states.push(await style());
      await page.mouse.down();
      states.push(await style());
      await page.mouse.move(0, 0);
      await page.mouse.up();
    }
    return states;
  }
  const model = await toolbarStyles('模型', '.provider-list .list-toolbar');
  expect(await toolbarStyles('通知', '.notification-heading-actions')).toEqual(
    model
  );
  const heading = page.locator('.notification-channel-panel .panel-heading');
  for (const width of [1920, 1440, 1280, 1024, 961, 390]) {
    await page.setViewportSize({ width, height: 900 });
    await expect(heading.getByText('CHANNELS')).toBeVisible();
    expect(
      await heading.evaluate((el) => {
        const title = el.querySelector('h2')!.getBoundingClientRect();
        const search = el
          .querySelector('.search-input-shell')!
          .getBoundingClientRect();
        const actions = el
          .querySelector('.notification-heading-actions')!
          .getBoundingClientRect();
        return (
          (title.right <= search.left || title.bottom <= search.top) &&
          search.right <= actions.left &&
          el.querySelector('input')!.clientWidth >= 24 &&
          el.scrollWidth <= el.clientWidth
        );
      }),
      String(width)
    ).toBe(true);
  }
});

test('notification owner selectors show single-line options without help below', async ({
  page
}) => {
  await pageData(page, false, true);
  await page.route('**/notification-providers?**', (route) =>
    route.fulfill({ json: collection([]) })
  );
  await page.goto('./');
  const button = (name: string) =>
    page.getByRole('button', { name, exact: true });
  await button('通知').click();
  for (const kind of ['通道', '规则']) {
    await button('新增' + kind).click();
    const name = kind + '所属级别';
    const field = page.locator('.form-field').filter({ has: button(name) });
    await expect(field).toBeVisible();
    await expect(field.locator('.form-field-message')).toHaveCount(0);
    await button(name).click();
    const options = page.getByRole('listbox', { name }).getByRole('option');
    await expect(options.first()).toBeVisible();
    await expect(options.locator('small')).toHaveCount(0);
    await button(name).click();
    await button('取消').click();
  }
});

test('notification rule dialog opens over the right column and can be dragged across the page', async ({
  page
}) => {
  await pageData(page, false, true);
  await page.goto('./');
  const button = (name: string) =>
    page.getByRole('button', { name, exact: true });
  await button('通知').click();
  await button('新增规则').click();
  const panel = page.locator('.notification-rule-panel');
  const dialog = page.getByRole('dialog', { name: '新增规则' });
  await expect(dialog).toBeVisible();
  const bounds = (await panel.boundingBox())!;
  expect((await dialog.boundingBox())!.width).toBeCloseTo(
    bounds.width * 0.9,
    0
  );
  const mask = (await page.locator('.dialog-target-mask').boundingBox())!;
  expect(mask.x).toBeCloseTo(bounds.x, 0);
  expect(mask.width).toBeCloseTo(bounds.width, 0);
  await expect(dialog.locator('.form-grid .form-field-label')).toHaveText([
    /规则名称/,
    '有效期限',
    '所属级别'
  ]);
  const row = (await dialog.locator('.form-grid').boundingBox())!;
  const tags = (await dialog
    .locator('#notification-rule-form > .form-field')
    .first()
    .boundingBox())!;
  expect(tags.width).toBeCloseTo(row.width, 0);
  expect(tags.y).toBeGreaterThan(row.y + row.height);
  const initial = (await dialog.boundingBox())!;
  expect(initial.x).toBeGreaterThanOrEqual(bounds.x);
  expect(initial.y).toBeLessThan(bounds.y);
  await button('新增通道').click({ trial: true });
  await dialog.locator('h2').hover();
  await page.mouse.down();
  await page.mouse.move(1, 1, { steps: 5 });
  await page.mouse.up();
  const moved = (await dialog.boundingBox())!;
  expect(moved.x).toBeLessThan(bounds.x);
  expect(moved.x).toBeGreaterThanOrEqual(0);
  expect(moved.y).toBeLessThan(initial.y);
  await page.setViewportSize({ width: 390, height: 844 });
  await expect
    .poll(async () => {
      const box = (await dialog.boundingBox())!;
      return box.x + box.width <= 390 && box.y + box.height <= 844;
    })
    .toBe(true);
  await button('取消').click();
});

async function expectNotificationHoverContrast(page: Page, actions: Locator[]) {
  for (const colorScheme of ['dark', 'light'] as const) {
    await page.emulateMedia({ colorScheme });
    await expect(page.locator('html')).toHaveAttribute(
      'data-theme',
      colorScheme
    );
    for (const action of actions) {
      await action.hover();
      const ratio = await action.evaluate((el) => {
        function luminance(rgb: string) {
          const [r, g, b] = (rgb.match(/\d+/g) ?? []).map((value) => {
            const c = Number(value) / 255;
            return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
          });
          return 0.2126 * r + 0.7152 * g + 0.0722 * b + 0.05;
        }
        const style = getComputedStyle(el);
        const fg = luminance(style.color),
          bg = luminance(style.backgroundColor);
        return Math.max(fg, bg) / Math.min(fg, bg);
      });
      expect
        .soft(ratio, colorScheme + ' ' + (await action.innerText()))
        .toBeGreaterThanOrEqual(4.5);
    }
  }
}

test('notification rule records retry the failed page with readable controls', async ({
  page
}) => {
  await pageData(page, false, true);
  await page.route('**/inspection-notification-rules?**', (route) =>
    route.fulfill({
      json: collection([
        {
          id: 'report',
          name: '定时报告',
          scope_id: ids.platform,
          conditions: [],
          targets: [],
          status: 'active'
        }
      ])
    })
  );
  const requests: (string | null)[] = [];
  await page.route(
    '**/inspection-notification-rules/report/notifications?**',
    (route) => {
      const cursor = new URL(route.request().url()).searchParams.get('cursor');
      requests.push(cursor);
      if (requests.length % 2)
        return route.fulfill({
          status: 503,
          json: { error: { code: 'E0018', message: '读取通知记录失败' } }
        });
      return route.fulfill({
        json: {
          items: [
            {
              id: cursor ?? 'first',
              scope_id: ids.platform,
              channel_name: cursor ? '邮件' : 'Webhook',
              status: 'succeeded',
              subject: '巡检报告',
              created_at: user.created_at
            }
          ],
          has_more: !cursor,
          next: cursor ? null : 'older',
          total: null
        }
      });
    }
  );
  await page.goto('./');
  await page.getByRole('button', { name: '通知', exact: true }).click();
  await page.getByRole('button', { name: '展开 定时报告' }).click();
  await expect(page.locator('.rule-name + .rule-validity')).toHaveText(
    '长期有效'
  );
  await expect(page.locator('.scope-level-cell small')).toHaveText('验收平台');
  const records = page.locator('.notification-records');
  const retry = records.getByRole('button', { name: '重试' });
  await expectNotificationHoverContrast(page, [retry]);
  await retry.click();
  await expect(records.getByText('Webhook')).toBeVisible();
  await records.getByRole('button', { name: '加载更多通知记录' }).click();
  await retry.click();
  await expect(records.locator('strong')).toHaveText(['Webhook', '邮件']);
  expect(requests).toEqual([null, null, 'older', 'older']);
});

test('notification rule actions retain contrast on hover in both themes', async ({
  page
}) => {
  await pageData(page, false, true);
  await page.goto('./');
  await page.getByRole('button', { name: '通知', exact: true }).click();
  await page.getByRole('button', { name: '新增规则' }).click();
  const form = page.locator('#notification-rule-form');
  const active = form.getByRole('group', { name: '生效时段' });
  const except = form.getByRole('group', { name: '例外时段' });
  await except.getByRole('switch').click();
  const actions = [
    form.getByRole('button', { name: '添加条件' }),
    form.getByRole('button', { name: '添加通知目标' })
  ];
  for (const group of [active, except]) {
    await group.getByRole('button', { name: '每周' }).click();
    for (const name of ['工作日', '周末', '全选', '清空'])
      actions.push(group.getByRole('button', { name, exact: true }));
  }
  await expectNotificationHoverContrast(page, actions);
});

test('notification targets have separate panels and a thin full-width add button', async ({
  page
}) => {
  await pageData(page, false, true);
  await page.goto('./');
  const button = (name: string) =>
    page.getByRole('button', { name, exact: true });
  await button('通知').click();
  await button('新增规则').click();
  const group = page.getByRole('group', { name: '通知目标', exact: true });
  const add = button('添加通知目标');
  const panels = group.getByRole('region', { name: /通知目标 \d+/ });
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: 900 });
    await expect(add).toHaveCSS('text-align', 'center');
    await expect(add).toHaveCSS('height', '18px');
    await expect(add.locator('svg')).toBeVisible();
    const innerWidth = await group.evaluate((el) => {
      const style = getComputedStyle(el);
      return (
        el.clientWidth -
        parseFloat(style.paddingLeft) -
        parseFloat(style.paddingRight)
      );
    });
    await expect
      .poll(() => add.evaluate((el) => el.offsetWidth))
      .toBe(innerWidth);
    await add.click();
    await panels.first().getByLabel('通知标题').fill('第一条');
    await add.click();
    await expect(panels).toHaveCount(2);
    await panels.last().getByLabel('通知标题').fill('第二条');
    await expect(panels.first()).toHaveCSS('border-bottom-style', 'solid');
    const [first, second] = await panels.evaluateAll((nodes) =>
      nodes.map((node) => node.getBoundingClientRect())
    );
    expect(second.top - first.bottom).toBeGreaterThanOrEqual(10);
    expect(await add.evaluate((el) => el.offsetWidth)).toBeCloseTo(
      first.width,
      0
    );
    await button('删除目标 1').click();
    await expect(panels).toHaveCount(1);
    await expect(panels.first().getByLabel('通知标题')).toHaveValue('第二条');
    await button('删除目标 1').click();
    await expect(panels).toHaveCount(0);
  }
});

test('notification targets combine roles, manual recipients and tag templates', async ({
  page
}) => {
  await page.setViewportSize({ width: 1600, height: 1000 });
  await pageData(page, false, true);
  await page.route('**/notification-channels?**', (route) =>
    route.fulfill({
      json: collection([
        {
          id: 'hook',
          scope_id: ids.platform,
          kind: 'webhook',
          name: '告警',
          status: 'active'
        }
      ])
    })
  );
  await page.route('**/inspection-notification-rules', (route) =>
    route.fulfill({
      json: { id: 'new', ...route.request().postDataJSON() }
    })
  );
  await page.goto('./');
  const button = (name: string) =>
    page.getByRole('button', { name, exact: true });
  await button('通知').click();
  await button('新增规则').click();
  const form = page.locator('#notification-rule-form');
  await form.getByLabel(/规则名称/).fill('告警路由');
  await button('添加通知目标').click();
  await button('通知渠道').click();
  await page.getByRole('option', { name: /告警/ }).click();
  const recipients = form.getByRole('textbox', {
    name: '通知对象',
    exact: true
  });
  const widths = await form
    .locator('.target .pair')
    .first()
    .locator('.form-field')
    .evaluateAll((nodes) => nodes.map((n) => n.getBoundingClientRect().width));
  expect(widths[1]).toBeCloseTo(2 * widths[0], 0);
  await recipients.click();
  for (const name of [
    '事件触发者',
    '项目技术负责人',
    '项目运维负责人',
    '团队负责人'
  ])
    await expect(button(name)).toBeVisible();
  await button('事件触发者').click();
  await button('团队负责人').click();
  await recipients.fill('ops,db');
  await recipients.press('Enter');
  await expect(form.locator('.token.automatic')).toHaveCount(2);
  await expect(form.locator('.token:not(.automatic)')).toHaveCount(2);
  await button('移除团队负责人').click();
  const tags = form.getByRole('textbox', { name: '通知标签' });
  await tags.fill('invalid');
  await expect(button('创建')).toBeDisabled();
  await expect(button('暂存')).toBeDisabled();
  await tags.fill('env:prod\n{{printf "%s-level" .project}}: ');
  await form.getByRole('button', { name: '事件级别' }).click();
  await expect(tags).toHaveValue(
    'env:prod\n{{printf "%s-level" .project}}: {{.level}}'
  );
  const creating = page.waitForRequest(
    (req) =>
      req.method() === 'POST' &&
      req.url().endsWith('/inspection-notification-rules')
  );
  await button('创建').click();
  expect((await creating).postDataJSON().targets).toMatchObject([
    {
      recipients: ['@actor', 'ops', 'db'],
      tags: { env: 'prod', '{{printf "%s-level" .project}}': '{{.level}}' }
    }
  ]);
});

test('notification schedule validates custom intervals and submits selected dates', async ({
  page
}) => {
  await page.clock.setFixedTime(new Date('2024-02-15T12:00:00Z'));
  await pageData(page, false, true);
  await page.route('**/notification-providers?**', (route) =>
    route.fulfill({ json: collection([]) })
  );
  await page.route('**/notification-channels?**', (route) =>
    route.fulfill({
      json: collection([
        {
          id: 'mail-a',
          scope_id: ids.platform,
          kind: 'mail',
          name: '邮件',
          status: 'active',
          labels: { team: 'ops', region: 'east', env: 'prod' }
        }
      ])
    })
  );
  await page.route('**/inspection-notification-rules', (route) =>
    route.fulfill({ json: { id: 'rule-a', ...route.request().postDataJSON() } })
  );
  await page.goto('./');
  const button = (name: string) =>
    page.getByRole('button', { name, exact: true });
  await button('通知').click();
  await button('新增规则').click();
  const form = page.locator('#notification-rule-form');
  const schedule = form.getByRole('group', { name: '生效时段' });
  await expect(schedule).toContainText('每日 · 全天');
  await form.getByLabel(/规则名称/).fill('值班通知');
  const validity = button('有效期限');
  await expect(validity).toHaveText('长期有效');
  await validity.click();
  const calendar = form.getByRole('group', { name: '选择有效期限' });
  await expect(calendar.locator('input')).toHaveCount(0);
  await expect(
    calendar.getByRole('button', { name: /^\d{4}-\d{2}-\d{2}$/ })
  ).toHaveCount(42);
  await expect(button('确定')).toBeDisabled();
  await button('2024-02-29').click();
  await expect(button('确定')).toBeEnabled();
  await button('下个月').click();
  await button('2024-03-12').click();
  await expect(button('2024-03-01')).toHaveAttribute('aria-pressed', 'true');
  await expect(calendar).toContainText('2024-02-29 至 2024-03-12');
  await button('2024-03-12').click();
  await expect(button('2024-03-01')).toHaveAttribute('aria-pressed', 'false');
  await button('上个月').click();
  await button('2024-02-29').click();
  await button('确定').click();
  await expect(validity).toHaveText('2024-02-29 至 2024-03-12');
  await validity.click();
  await button('2024-02-10').click();
  await page.keyboard.press('Escape');
  await expect(validity).toHaveText('2024-02-29 至 2024-03-12');
  const tags = form.getByLabel('规则标签', { exact: true });
  await tags.fill('team=dba');
  await tags.press('Enter');
  await button('添加通知目标').click();
  await button('通知渠道').click();
  const search = page.getByLabel('搜索通知渠道', { exact: true });
  await search.fill('env=staging');
  await expect(page.getByRole('option', { name: /邮件/ })).toHaveCount(0);
  await search.fill('env=prod');
  await page.getByRole('option', { name: /邮件/ }).click();
  await expect(button('创建')).toBeEnabled();
  const datesMode = schedule.getByRole('group', { name: '日期模式' });
  const timeMode = schedule.getByRole('group', { name: '时间模式' });
  await datesMode.getByRole('button', { name: '自定义' }).click();
  await expect(button('创建')).toBeDisabled();
  await expect(button('暂存')).toBeDisabled();
  const dates = schedule.getByRole('button', { name: /^\d{4}-\d{2}-\d{2}$/ });
  const selected = await dates.evaluateAll((nodes) =>
    nodes.slice(10, 13).map((node) => node.getAttribute('aria-label'))
  );
  await dates.nth(10).click();
  await dates.nth(12).click({ modifiers: ['Shift'] });
  await expect(schedule).toContainText('已选 3 天');
  await button('每周').click();
  await expect(
    schedule
      .getByRole('group', { name: '选择星期' })
      .getByRole('button', { pressed: true })
  ).toHaveText(['周一', '周二', '周三', '周四', '周五']);
  await button('夜间').click();
  await expect(schedule).toContainText('周一至周五 · 18:00–次日 06:00');
  await datesMode.getByRole('button', { name: '自定义' }).click();
  await timeMode.getByRole('button', { name: '自定义' }).click();
  const ranges = schedule.getByRole('textbox');
  await expect(ranges).toHaveCount(1);
  await expect(ranges.first()).toHaveValue('18:00 -- 06:00');
  await button('添加时段').click();
  const interval = ranges.nth(1);
  await expect(interval).toBeFocused();
  await expect(interval).toHaveAttribute('placeholder', '00:00 -- 00:00');
  await interval.pressSequentially('09000900');
  await expect(interval).toHaveValue('09:00 -- 09:00');
  await expect(schedule.getByRole('alert')).toContainText('起止时间不能相同');
  await expect(button('创建')).toBeDisabled();
  await interval.fill('09:00 -- 24:10');
  await expect(schedule.getByRole('alert')).toContainText('24 小时制');
  await expect(button('暂存')).toBeDisabled();
  await interval.click();
  await interval.pressSequentially('09001100');
  await expect(interval).toHaveValue('09:00 -- 11:00');
  await interval.press('Home');
  await interval.pressSequentially('08');
  await expect(interval).toHaveValue('08:00 -- 11:00');
  await interval.press('Backspace');
  await expect(button('创建')).toBeDisabled();
  await interval.press('9');
  await button('选择第 2 个时间段').click();
  await schedule.getByLabel('结束分钟').selectOption('30');
  await expect(interval).toHaveValue('09:00 -- 11:30');
  await schedule.getByLabel('结束分钟').press('Escape');
  await expect(interval).toBeFocused();
  await button('全天').click();
  await timeMode.getByRole('button', { name: '自定义' }).click();
  await expect(interval).toHaveValue('09:00 -- 11:30');
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.setViewportSize({ width: 390, height: 850 });
  await button('选择第 2 个时间段').click();
  await expect(schedule.getByLabel('开始小时')).toHaveValue('09');
  await expect(schedule.getByLabel('结束分钟')).toHaveValue('30');
  await expect
    .poll(() => schedule.evaluate((el) => el.scrollWidth - el.clientWidth))
    .toBe(0);
  await button('选择第 2 个时间段').click();
  const except = form.getByRole('group', { name: '例外时段' });
  const enableException = except.getByRole('switch');
  await expect(enableException).not.toBeChecked();
  await enableException.click();
  for (const group of [schedule, except]) {
    const columns = await group
      .locator('.choices > .selection')
      .evaluateAll((nodes) =>
        nodes.map((el) => {
          const { width, top } = el.getBoundingClientRect();
          return { width, top };
        })
      );
    expect(columns).toHaveLength(2);
    expect(columns[0].top).toBeCloseTo(columns[1].top, 0);
    expect(columns[0].width).toBeCloseTo(columns[1].width, 0);
  }
  await expect(button('创建')).toBeDisabled();
  await expect(except.getByRole('button', { name: '夜间' })).toHaveAttribute(
    'aria-pressed',
    'true'
  );
  await except.getByRole('button', { name: '每周' }).click();
  const selectedWeekdays = except
    .getByRole('group', { name: '选择星期' })
    .getByRole('button', { pressed: true });
  await expect(selectedWeekdays).toHaveText(['周六', '周日']);
  await expect(except).toContainText('周六、周日 · 18:00–次日 06:00');
  await except.getByRole('button', { name: '周五' }).click();
  await except.getByRole('button', { name: '每日' }).click();
  await except.getByRole('button', { name: '每周' }).click();
  await expect(selectedWeekdays).toHaveText(['周五', '周六', '周日']);
  await except.getByRole('button', { name: '每月' }).click();
  await expect(
    except.getByRole('group', { name: '选择每月日期' }).getByRole('button')
  ).toHaveCount(31);
  await except.getByRole('button', { name: '31 日', exact: true }).click();
  await except.getByRole('button', { name: '1 日', exact: true }).click();
  await expect(except).toContainText('每月 1、31 日 · 18:00–次日 06:00');
  await expect
    .poll(() => except.evaluate((el) => el.scrollWidth - el.clientWidth))
    .toBe(0);
  await enableException.click();
  await enableException.click();
  await expect(
    except.getByRole('button', { name: '31 日', exact: true })
  ).toHaveAttribute('aria-pressed', 'true');
  const create = page.waitForRequest(
    (req) =>
      req.url().endsWith('/inspection-notification-rules') &&
      req.method() === 'POST'
  );
  await button('创建').click();
  expect((await create).postDataJSON()).toMatchObject({
    labels: { team: 'dba' },
    valid_from: '2024-02-29',
    valid_until: '2024-03-12',
    active_days: ['specific_date'],
    active_dates: selected,
    exception_schedule: {
      days: ['monthly'],
      day_numbers: [1, 31],
      ranges: [{ start: '18:00', end: '06:00' }]
    },
    active_ranges: [
      { start: '18:00', end: '06:00' },
      { start: '09:00', end: '11:30' }
    ]
  });
  await expect(form).toHaveCount(0);
});

test('notification schedule edits weekly and monthly selections and clears an exception', async ({
  page
}) => {
  await pageData(page, false, true);
  const rule = {
    id: 'weekly',
    scope_id: ids.platform,
    name: '值班',
    valid_from: '2024-02-29',
    valid_until: '2099-12-31',
    labels: { team: 'dba' },
    status: 'active',
    active_days: ['weekly'],
    active_day_numbers: [2, 4, 7],
    active_dates: [],
    active_ranges: [],
    exception_schedule: { days: ['specific_date'], dates: ['2027-10-01'] },
    conditions: [],
    targets: [
      {
        channel_id: 'mail-a',
        enabled: true,
        recipients: [],
        subject_template: '巡检',
        body_template: '{{.content}}',
        body_format: 'plain'
      }
    ]
  };
  await page.route('**/inspection-notification-rules?**', (route) =>
    route.fulfill({ json: collection([rule]) })
  );
  await page.route('**/inspection-notification-rules/weekly', (route) =>
    route.fulfill({ json: { ...rule, ...route.request().postDataJSON() } })
  );
  await page.goto('./');
  const button = (name: string) =>
    page.getByRole('button', { name, exact: true });
  await button('通知').click();
  await expect(page.getByText('例外 · 2027-10-01 · 全天')).toBeVisible();
  await expect(page.locator('.rule-labels')).toContainText('team=dba');
  await expect(page.locator('.rule-name + .rule-validity')).toHaveText(
    '2024-02-29 至 2099-12-31'
  );
  await button('编辑 值班').click();
  await expect(button('有效期限')).toHaveText('2024-02-29 至 2099-12-31');
  await button('有效期限').click();
  const calendar = page.getByRole('group', { name: '选择有效期限' });
  await expect(calendar).toContainText('2024-02-29 至 2099-12-31');
  await expect(
    calendar.getByRole('button', { name: '2024-02-29' })
  ).toHaveAttribute('aria-pressed', 'true');
  await page.keyboard.press('Escape');
  await button('清除有效期限').click();
  await expect(page.getByText('长期有效')).toBeVisible();
  await page.locator('#notification-rule-form .text-input-tag').hover();
  await button('移除 team=dba').click();
  const active = page.getByRole('group', { name: '生效时段' });
  const except = page.getByRole('group', { name: '例外时段' });
  const pick = (name: string) =>
    active.getByRole('button', { name, exact: true }).click();
  await expect(active).toContainText('周二、周四、周日 · 全天');
  await expect(except.getByRole('button', { name: '全天' })).toHaveAttribute(
    'aria-pressed',
    'true'
  );
  await expect(
    except.getByRole('button', { name: '移除日期 2027-10-01' })
  ).toBeVisible();
  await pick('周日');
  await pick('周六');
  await pick('每月');
  await expect(button('保存')).toBeDisabled();
  await pick('15 日');
  await pick('每周');
  await expect(active).toContainText('周二、周四、周六 · 全天');
  await except.getByRole('button', { name: '每月' }).click();
  await except.getByRole('button', { name: '1 日', exact: true }).click();
  await except.getByRole('button', { name: '15 日', exact: true }).click();
  await except.getByRole('button', { name: '31 日', exact: true }).click();
  await except
    .getByRole('group', { name: '时间模式' })
    .getByRole('button', { name: '自定义' })
    .click();
  await except.getByRole('textbox').fill('12:00 -- 13:30');
  await active
    .getByRole('group', { name: '时间模式' })
    .getByRole('button', { name: '日间' })
    .click();
  await expect(except).toContainText('每月 1、15、31 日 · 12:00–13:30');
  await except.getByRole('switch').click();
  const update = page.waitForRequest(
    (req) =>
      req.method() === 'PATCH' &&
      req.url().endsWith('/inspection-notification-rules/weekly')
  );
  await button('保存').click();
  const patch = (await update).postDataJSON();
  expect(patch.labels).toEqual({});
  expect(patch.active_day_numbers).toEqual([2, 4, 6]);
  expect(patch.exception_schedule).toEqual({});
  expect(patch.valid_from).toBe('');
  expect(patch.valid_until).toBe('');
});

test('notification validity can start on a date without an end and can be cleared', async ({
  page
}) => {
  await pageData(page, false, true);
  let rule = {
    id: 'period',
    scope_id: ids.platform,
    name: '新排班',
    valid_from: '2028-02-29',
    valid_until: '2028-03-10',
    revision: 1,
    status: 'active',
    active_days: ['everyday'],
    active_dates: [],
    active_ranges: [],
    conditions: [],
    targets: [
      {
        channel_id: 'hook',
        enabled: true,
        recipients: [],
        subject_template: '巡检',
        body_template: '{{.content}}',
        body_format: 'plain'
      }
    ]
  };
  await page.route('**/inspection-notification-rules?**', (route) =>
    route.fulfill({ json: collection([rule]) })
  );
  await page.route('**/inspection-notification-rules/period', (route) => {
    rule = { ...rule, ...route.request().postDataJSON() };
    return route.fulfill({ json: rule });
  });
  await page.goto('./');
  const button = (name: string) =>
    page.getByRole('button', { name, exact: true });
  const noEnd = page.getByRole('switch', { name: '不设截止日' });
  await button('通知').click();
  await button('新增规则').click();
  await button('有效期限').click();
  await noEnd.click();
  await expect(button('确定')).toBeDisabled();
  await page.keyboard.press('Escape');
  await button('取消').click();
  await button('编辑 新排班').click();
  await button('有效期限').click();
  await expect(noEnd).not.toBeChecked();
  await noEnd.click();
  await button('确定').click();
  await expect(button('有效期限')).toHaveText('2028-02-29 起长期有效');
  await button('保存').click();
  await expect(page.locator('.rule-name + .rule-validity')).toHaveText(
    '2028-02-29 起长期有效'
  );
  expect(rule.valid_until).toBe('');
  await button('编辑 新排班').click();
  await button('有效期限').click();
  await expect(noEnd).toBeChecked();
  await button('2028-02-15').click();
  await button('确定').click();
  await expect(button('有效期限')).toHaveText('2028-02-15 起长期有效');
  await button('清除有效期限').click();
  await expect(button('有效期限')).toHaveText('长期有效');
  await button('保存').click();
  await expect.poll(() => rule.valid_from).toBe('');
});

test('notification schedule clears ranges when switching to all day', async ({
  page
}) => {
  await pageData(page, false, true);
  const rule = {
    id: 'legacy',
    scope_id: ids.platform,
    name: '夜班',
    valid_until: '2099-12-31',
    status: 'active',
    active_days: ['workday'],
    active_dates: [],
    revision: 3,
    active_ranges: [{ start: '22:00', end: '02:00' }],
    conditions: [],
    targets: [
      {
        channel_id: 'mail-a',
        enabled: true,
        recipients: [],
        subject_template: '巡检',
        body_template: '{{.content}}',
        body_format: 'plain'
      }
    ]
  };
  await page.route('**/inspection-notification-rules?**', (route) =>
    route.fulfill({ json: collection([rule]) })
  );
  await page.route('**/inspection-notification-rules/legacy', (route) =>
    route.fulfill({ json: { ...rule, ...route.request().postDataJSON() } })
  );
  await page.goto('./');
  const button = (name: string) =>
    page.getByRole('button', { name, exact: true });
  await button('通知').click();
  await expect(page.getByText('周一至周五 · 22:00–次日 02:00')).toBeVisible();
  await expect(page.getByText('有效至 2099-12-31')).toBeVisible();
  await button('编辑 夜班').click();
  await expect(button('有效期限')).toHaveText('有效至 2099-12-31');
  await expect(
    page.getByRole('textbox', { name: '第 1 个时间段' })
  ).toHaveValue('22:00 -- 02:00');
  const labels = page.getByLabel('规则标签', { exact: true });
  await labels.fill('night');
  await labels.press('Enter');
  const metadata = page.waitForRequest(
    (req) =>
      req.method() === 'PATCH' &&
      req.url().endsWith('/inspection-notification-rules/legacy')
  );
  await button('保存').click();
  expect((await metadata).postDataJSON()).toEqual({
    scope_id: ids.platform,
    revision: 3,
    labels: { night: '' }
  });
  await button('编辑 夜班').click();
  await button('有效期限').click();
  await button('上一年').click();
  await button('2098-12-28').focus();
  await page.keyboard.press('ArrowRight');
  await expect(button('2098-12-29')).toBeFocused();
  await page.keyboard.press('Enter');
  await button('确定').click();
  await expect(button('有效期限')).toHaveText('2098-12-29');
  await button('全天').click();
  const update = page.waitForRequest(
    (req) =>
      req.method() === 'PATCH' &&
      req.url().endsWith('/inspection-notification-rules/legacy')
  );
  await button('保存').click();
  expect((await update).postDataJSON()).toEqual({
    scope_id: ids.platform,
    revision: 3,
    active_ranges: [],
    valid_from: '2098-12-29',
    valid_until: '2098-12-29'
  });
});

test('notification management includes descendants but rule targets only use local and inherited channels', async ({
  page
}) => {
  await pageData(page, false, true);
  await page.route('**/notification-providers?**', (route) =>
    route.fulfill({ json: collection([]) })
  );
  const owners = [ids.platform, ids.team, ids.project];
  const names = ['平台', '团队', '项目'];
  await page.route('**/notification-access', (route) =>
    route.fulfill({
      json: {
        'notification:read': owners,
        'notification:rule:manage': owners.slice(0, 2),
        'notification:channel:use': owners.slice(0, 2),
        'notification:channel:manage': [ids.team],
        'notification:delivery:read': [ids.team],
        'notification:test': [ids.team]
      }
    })
  );
  await page.route('**/notification-channels?**', (route) => {
    const team =
      new URL(route.request().url()).searchParams.get('scope_id') === ids.team;
    return route.fulfill({
      json: collection(
        owners.map((scope_id, i) => ({
          id: 'channel-' + i,
          scope_id,
          name: names[i] + '告警',
          kind: 'webhook',
          status: 'active',
          inherited: team && i === 0
        }))
      )
    });
  });
  await page.route('**/inspection-notification-rules?**', (route) =>
    route.fulfill({
      json: collection(
        owners.map((scope_id, i) => ({
          id: 'rule-' + i,
          scope_id,
          name: names[i] + '规则',
          status: 'active',
          conditions: [],
          targets: [],
          revision: 1
        }))
      )
    })
  );
  await page.goto('./');
  const button = (name: string) =>
    page.getByRole('button', { name, exact: true });
  await button('通知').click();
  await expect(button('编辑通道 团队告警')).toBeEnabled();
  await expect(button('测试通道 团队告警，未测试')).toBeEnabled();
  await expect(button('编辑通道 项目告警')).toHaveCount(0);
  await expect(button('编辑 团队规则')).toBeEnabled();
  await expect(button('编辑 项目规则')).toBeDisabled();
  await expect(button('展开 项目规则')).toHaveCount(0);
  const records = page.waitForRequest(
    '**/inspection-notification-rules/rule-1/notifications?**'
  );
  await button('展开 团队规则').click();
  expect(new URL((await records).url()).searchParams.get('scope_id')).toBe(
    ids.team
  );
  const table = page.locator('.notification-rule-panel table');
  await expect(
    table.getByRole('columnheader', { name: '规则级别' })
  ).toBeVisible();
  await expect(
    table.locator('.scope-level-cell .scope-level-badge')
  ).toHaveText(['平台', '团队', '项目']);
  await expect(table.locator('.scope-level-cell small')).toHaveText([
    '验收平台',
    '平台工程',
    '支付服务'
  ]);
  await table.locator('thead input[type=checkbox]').check();
  await expect(table.locator('tbody input[type=checkbox]:checked')).toHaveCount(
    2
  );
  await button('编辑 团队规则').click();
  await expect(button('规则所属级别')).toContainText('平台工程');
  await button('添加通知目标').click();
  await button('通知渠道').click();
  await expect(page.getByRole('option', { name: /团队告警/ })).toBeVisible();
  await expect(page.getByRole('option', { name: /平台告警/ })).toBeVisible();
  await expect(page.getByRole('option', { name: /项目告警/ })).toHaveCount(0);
  await page.getByRole('option', { name: /团队告警/ }).click();
  await button('取消').click();
  await button('新增规则').click();
  await button('添加通知目标').click();
  await button('通知渠道').click();
  await expect(page.getByRole('option', { name: /平台告警/ })).toBeVisible();
  await expect(
    page.getByRole('option', { name: /团队告警|项目告警/ })
  ).toHaveCount(0);
});

test('notification viewer can read summaries without management or testing actions', async ({
  page
}) => {
  await pageData(page);
  await page.route('**/notification-channels?**', (route) =>
    route.fulfill({
      json: collection([
        {
          id: 'mail',
          name: '值班',
          scope_id: ids.team,
          status: 'active',
          kind: 'mail',
          labels: {}
        }
      ])
    })
  );
  await page.route('**/inspection-notification-rules?**', (route) =>
    route.fulfill({
      json: collection([
        {
          id: 'rule',
          name: '值班规则',
          scope_id: ids.team,
          conditions: [],
          targets: [],
          target_count: 2,
          status: 'active'
        }
      ])
    })
  );
  await page.goto('./');
  await page.getByRole('button', { name: '通知', exact: true }).click();
  await expect(
    page.locator('.notification-rule-panel .rule-name').first()
  ).toHaveCSS('font-size', '12px');
  await expect(page.locator('.rule-validity').first()).toHaveCSS(
    'font-size',
    '10px'
  );
  await expect(page.getByText('2 个目标')).toBeVisible();
  await expect(
    page.getByRole('button', { name: '展开 值班规则' })
  ).toBeVisible();
  await expect(
    page.getByRole('button', {
      name: /新增规则|新增通道|克隆通道|编辑通道|测试通道|删除规则|编辑 值班规则/
    })
  ).toHaveCount(0);
  await expect(
    page.locator('.notification-rule-panel input[type=checkbox]')
  ).toHaveCount(0);
});

test('notification provider options and selected value show local brand logos', async ({
  page
}) => {
  await pageData(page, false, true);
  const brands = {
    dingding: 'DingTalk',
    lark: 'Lark',
    slack: 'Slack',
    telegram: 'Telegram',
    wechat: 'WeChat Official Account',
    discord: 'Discord',
    msteams: 'Microsoft Teams',
    bark: 'Bark',
    fcm: 'Firebase Cloud Messaging',
    googlechat: 'Google Chat',
    mailgun: 'Mailgun',
    mailtrap: 'Mailtrap',
    matrix: 'Matrix',
    pagerduty: 'PagerDuty',
    plivo: 'Plivo SMS',
    pushbullet: 'Pushbullet',
    pushover: 'Pushover',
    rocketchat: 'Rocket.Chat',
    sendgrid: 'SendGrid',
    textmagic: 'TextMagic',
    twilio: 'Twilio SMS',
    viber: 'Viber'
  };
  const providers = {
    ...brands,
    mail: 'SMTP Email',
    webhook: 'Webhook',
    future: 'Future'
  };
  await page.route('**/notification-providers?**', (route) =>
    route.fulfill({
      json: collection(
        Object.entries(providers).map(([kind, name]) => ({
          kind,
          name,
          supported: true,
          fields: []
        }))
      )
    })
  );
  await page.route('**/notification-channels?**', (route) =>
    route.fulfill({
      json: collection([
        {
          id: 'lark-1',
          scope_id: ids.platform,
          name: '值班群',
          kind: 'lark',
          status: 'active',
          labels: {}
        }
      ])
    })
  );
  await page.goto('./');
  const button = (name: string) =>
    page.getByRole('button', { name, exact: true });
  await button('通知').click();
  await button('新增通道').click();
  const trigger = button('通知 Provider');
  await expect(trigger).toHaveText('DingTalk');
  await trigger.click();
  const options = page
    .getByRole('listbox', { name: '通知 Provider' })
    .getByRole('option');
  await expect(options).toHaveText(Object.values(providers));
  const logos = options.locator('.dropdown-select-icon svg');
  await expect(logos).toHaveCount(Object.keys(providers).length);
  const shapes = await logos.evaluateAll((nodes) =>
    nodes.map((node) => node.innerHTML)
  );
  expect(new Set(shapes).size).toBe(shapes.length);
  for (const colorScheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme });
    await expect(options.locator('img')).toHaveCount(0);
    expect(
      await logos.evaluateAll((nodes) =>
        nodes.every((node) => {
          const color = getComputedStyle(node).color;
          return [...node.querySelectorAll('path')].every((path) => {
            const style = getComputedStyle(path);
            return (
              style.fill === color ||
              (style.fill === 'none' && style.stroke === color)
            );
          });
        })
      )
    ).toBe(true);
  }
  const selected = trigger.locator('.dropdown-select-icon svg');
  expect(await selected.innerHTML()).toBe(shapes[0]);
  await page.getByRole('option', { name: 'Lark', exact: true }).click();
  await expect(trigger).toHaveText('Lark');
  expect(await selected.innerHTML()).toBe(shapes[1]);
  await button('取消').click();
  await button('编辑通道 值班群').click();
  await expect(trigger).toBeDisabled();
  expect(await selected.innerHTML()).toBe(shapes[1]);
});

test('notification compact rows show scope, provider and persisted connection tests', async ({
  page
}) => {
  await pageData(page, false, true);
  const channel = {
    id: 'hook',
    name: '生产告警 Webhook',
    scope_id: ids.platform,
    kind: 'webhook',
    status: 'active',
    labels: { env: 'prod' },
    config: { url: 'configured' },
    revision: 3
  };
  await page.route('**/notification-providers?**', (route) =>
    route.fulfill({
      json: collection([
        {
          kind: 'webhook',
          name: 'Webhook',
          supported: true,
          fields: [
            {
              name: 'url',
              type: 'url',
              label: 'Webhook URL',
              required: true,
              secret: true
            }
          ]
        }
      ])
    })
  );
  let calls = 0;
  let release!: () => void;
  const pending = new Promise<void>((resolve) => {
    release = resolve;
  });
  const result = (success: boolean) => ({
    status: success ? 'succeeded' : 'failed',
    latency_ms: 137,
    message: success ? '测试通知已发送' : '测试通知发送失败',
    checked_at: '2026-12-30T10:20:00Z'
  });
  await page.route('**/notification-channels?**', (route) =>
    route.fulfill({
      json: collection([
        {
          ...channel,
          last_connection_test: calls ? result(calls === 1) : undefined
        },
        {
          ...channel,
          id: 'mail',
          name: '测试环境通知',
          kind: 'mail',
          status: 'disabled'
        },
        {
          ...channel,
          id: 'inherited',
          name: 'SRE 值班群',
          scope_id: ids.team,
          kind: 'lark',
          inherited: true,
          last_connection_test: result(true)
        }
      ])
    })
  );
  await page.route('**/notification-channels/hook/test?**', async (route) => {
    expect(route.request().method()).toBe('POST');
    expect(new URL(route.request().url()).searchParams.get('scope_id')).toBe(
      ids.platform
    );
    calls++;
    if (calls === 1) {
      await pending;
      return route.fulfill({ json: { status: 'sent' } });
    }
    return route.fulfill({
      status: 400,
      json: { error: { code: 'E0024', message: '测试通知发送失败' } }
    });
  });
  let draft: unknown;
  await page.route('**/notification-channels/test', (route) => {
    draft = route.request().postDataJSON();
    return route.fulfill({ json: { status: 'sent' } });
  });
  await page.goto('./');
  await page.getByRole('button', { name: '通知', exact: true }).click();
  const rows = page.locator('.notification-channel-panel .channel-row');
  const row = rows.first();
  await expect(rows).toHaveCount(3);
  await expect(row.locator('.scope-platform')).toHaveText('平台');
  await expect(
    row.getByRole('img', { name: 'Webhook' }).locator('svg')
  ).toBeVisible();
  const testAction = row.getByRole('button', { name: /测试通道/ });
  await expect(testAction).toHaveText('未测试');
  await expect(rows.nth(1).locator('.service-state')).toHaveText('已停用');
  await expect(rows.nth(2).locator('.service-state')).toHaveText('137 ms');
  await expect(rows.getByRole('button', { name: /测试通道/ })).toHaveCount(1);
  for (const width of [1440, 1280, 1024, 390]) {
    await page.setViewportSize({ width, height: 900 });
    await expect(row.locator('.channel-meta small')).toBeVisible();
    expect(
      await row.evaluate((el) => {
        const title = el.querySelector('.channel-title')!;
        const meta = el.querySelector('.channel-meta')!;
        return (
          title.getBoundingClientRect().bottom <=
            meta.getBoundingClientRect().top &&
          [el, title, meta, meta.querySelector('small')!].every(
            (n) => n.scrollWidth <= n.clientWidth
          )
        );
      })
    ).toBe(true);
  }
  await page.setViewportSize({ width: 1440, height: 900 });
  expect(calls).toBe(0);
  await testAction.click();
  await expect(testAction).toHaveText('测试中');
  await expect(testAction).toBeDisabled();
  await expect(rows.nth(1).getByRole('switch')).toBeEnabled();
  release();
  await expect(row.locator('.service-state.healthy')).toHaveText('137 ms');
  await page.mouse.move(0, 0);
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.setViewportSize({ width: 1024, height: 900 });
  await expect(testAction).toHaveText('137 ms');
  await testAction.press('Enter');
  await expect(row.locator('.service-state.failed')).toHaveText('连接失败');
  await expect(testAction).toHaveAttribute('data-tooltip', /测试通知发送失败/);
  await row.getByRole('button', { name: /编辑通道/ }).click();
  const dialog = page.getByRole('dialog', { name: '编辑通道' });
  await dialog.getByRole('button', { name: '连接测试' }).click();
  await expect(dialog.locator('output')).toContainText('测试通知已发送');
  expect(draft).toMatchObject({
    channel_id: 'hook',
    revision: 3,
    scope_id: ids.platform,
    kind: 'webhook',
    clear_tls: false
  });
  expect(JSON.stringify(draft)).not.toContain('configured');
  await dialog.getByRole('button', { name: '取消' }).click();
  await expect(testAction).toHaveText('连接失败');
  expect(calls).toBe(2);

  const clone = row.getByRole('button', { name: '克隆通道 生产告警 Webhook' });
  await expect(
    row.locator(
      '.channel-meta button[aria-label^="克隆通道"] + button[aria-label^="编辑通道"]'
    )
  ).toHaveCount(1);
  await clone.click();
  const copy = page.getByRole('dialog', { name: '新增通道' });
  await expect(copy.getByLabel('通道名称', { exact: true })).toHaveValue(
    channel.name + '（副本）'
  );
  await expect(copy.getByLabel('Webhook URL', { exact: true })).toHaveValue('');
  await copy
    .getByLabel('Webhook URL', { exact: true })
    .fill('https://example.test/new');
  let created: unknown;
  await page.route('**/api/v1/notification-channels', (route) => {
    expect(route.request().method()).toBe('POST');
    created = route.request().postDataJSON();
    return route.fulfill({ json: { ...channel, id: 'copy' } });
  });
  await copy.getByRole('button', { name: '创建', exact: true }).click();
  await expect(copy).toBeHidden();
  expect(created).toEqual({
    scope_id: ids.platform,
    kind: 'webhook',
    status: 'active',
    name: channel.name + '（副本）',
    labels: channel.labels,
    rate_limit_per_minute: 1000,
    config: { url: 'https://example.test/new' }
  });
});

test('notification connection test uses only the current draft and selected scope permissions', async ({
  page
}) => {
  await pageData(page, false, true);
  await page.route('**/notification-access', (route) =>
    route.fulfill({
      json: {
        'notification:read': [ids.platform, ids.team],
        'notification:channel:manage': [ids.platform, ids.team],
        'notification:test': [ids.platform]
      }
    })
  );
  await page.route('**/notification-providers?**', (route) =>
    route.fulfill({
      json: collection([
        {
          kind: 'webhook',
          tls_endpoint: 'url',
          name: 'Webhook',
          supported: true,
          fields: [
            {
              name: 'url',
              label: 'Webhook URL',
              type: 'url',
              required: true,
              secret: true
            },
            {
              name: 'signing_secret',
              label: 'Signing Secret',
              type: 'password',
              required: false,
              secret: true
            }
          ]
        }
      ])
    })
  );
  const requests: unknown[] = [];
  let release!: () => void;
  const pending = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route('**/notification-channels/test', async (route) => {
    requests.push(route.request().postDataJSON());
    if (requests.length === 1) await pending;
    if (requests.length === 2)
      return route.fulfill({
        status: 400,
        json: { error: { code: 'E0024', message: '测试通知发送失败' } }
      });
    return route.fulfill({ json: { status: 'sent' } });
  });
  let saved: unknown;
  await page.route('**/notification-channels', (route) => {
    saved = route.request().postDataJSON();
    return route.fulfill({ json: {} });
  });
  const button = (name: string) =>
    page.getByRole('button', { name, exact: true });
  await page.goto('./');
  await button('通知').click();
  await button('新增通道').click();
  const dialog = page.getByRole('dialog', { name: '新增通道' });
  const heading = dialog.locator('.connection-test-heading');
  const result = heading.locator('output');
  const action = heading.getByRole('button', { name: '连接测试' });
  await expect(action).toBeVisible();
  await expect(action).toHaveCSS('height', '30px');
  await action.click();
  await expect(result).toContainText('请填写 Webhook URL');
  expect(requests).toHaveLength(0);
  const url = dialog.getByLabel('Webhook URL', { exact: true });
  const ca = dialog.getByPlaceholder(/粘贴CA 证书/);
  const cert = dialog.getByPlaceholder(/粘贴客户端证书/);
  const key = dialog.getByPlaceholder(/粘贴客户端私钥/);
  await expect(ca).toBeDisabled();
  await url.fill('http://example.invalid/notify');
  await expect(cert).toBeDisabled();
  await url.fill('https://example.invalid/notify');
  await expect(ca).toBeEnabled();
  await expect(dialog.locator('.basics input').last()).toHaveAttribute(
    'aria-label',
    '每分钟上限'
  );
  const pairNotes = dialog.locator(
    '.tls-credential-field .form-field-label-note'
  );
  for (const label of ['客户端证书', '客户端私钥']) {
    const note = dialog
      .locator('.form-field-heading')
      .filter({ hasText: label })
      .locator('.form-field-label-note');
    await note.hover();
    await expect(page.getByRole('tooltip')).toContainText(
      /服务端.*验证客户端身份.*成对提供/
    );
  }
  for (const field of [cert, key]) {
    await field.fill('Y2VydA==');
    await expect(pairNotes.and(dialog.locator('.warning'))).toHaveCount(2);
    await expect(dialog.locator('.channel-tls [role="alert"]')).toHaveCount(0);
    await expect(action).toBeDisabled();
    await field.clear();
    await expect(action).toBeEnabled();
  }
  await action.click();
  await expect(button('测试中…')).toBeDisabled();
  await url.fill('https://example.invalid/ops');
  release();
  await expect(action).toBeEnabled();
  await expect(result).toBeEmpty();
  expect(requests).toEqual([
    {
      scope_id: ids.platform,
      kind: 'webhook',
      config: { url: 'https://example.invalid/notify' }
    }
  ]);
  await action.click();
  await expect(result).toContainText('测试通知发送失败');
  await dialog.getByLabel('Signing Secret', { exact: true }).fill('sample');
  await expect(result).toBeEmpty();
  await dialog.getByLabel('通道名称', { exact: true }).fill('生产值守群');
  await ca.fill('Y2E=');
  await cert.fill('Y2VydA==');
  await expect(button('创建')).toBeDisabled();
  await key.fill('a2V5');
  await expect(pairNotes.and(dialog.locator('.warning'))).toHaveCount(0);
  const skip = dialog.getByRole('switch', { name: '跳过服务端证书校验' });
  const caWarning = dialog
    .locator('.form-field-heading')
    .filter({ hasText: 'CA 证书' })
    .getByLabel(/无法确认服务器身份/);
  await expect(skip).not.toBeChecked();
  await expect(caWarning).toHaveCount(0);
  await skip.click();
  await expect(skip).toBeChecked();
  await expect(dialog.getByText(/无法确认服务器身份/)).toHaveCount(0);
  await expect(caWarning).toBeVisible();
  await caWarning.hover();
  await expect(page.getByRole('tooltip')).toContainText('无法确认服务器身份');
  await skip.click();
  await expect(caWarning).toHaveCount(0);
  await action.click();
  await expect(result).toContainText('测试通知已发送');
  await expect(button('创建')).toBeEnabled();
  expect(requests[2]).toEqual({
    scope_id: ids.platform,
    kind: 'webhook',
    config: {
      url: 'https://example.invalid/ops',
      signing_secret: 'sample',
      tls_ca: 'Y2E=',
      tls_cert: 'Y2VydA==',
      tls_key: 'a2V5'
    }
  });
  expect(saved).toBeUndefined();
  const httpConfig = {
    url: 'http://example.invalid/ops',
    signing_secret: 'sample'
  };
  await url.fill(httpConfig.url);
  await expect(dialog.getByLabel(/HTTP 明文传输/)).toBeVisible();
  await expect(ca).toBeDisabled();
  await action.click();
  await expect(result).toContainText('测试通知已发送');
  expect(requests[3]).toEqual({
    scope_id: ids.platform,
    kind: 'webhook',
    config: httpConfig
  });
  await button('通道所属级别').click();
  await page.getByRole('option', { name: /团队/ }).first().click();
  await expect(action).toHaveCount(0);
  await expect(result).toHaveCount(0);
  await button('创建').click();
  await expect(dialog).toHaveCount(0);
  expect(saved).toHaveProperty('config', httpConfig);
});

test('notification editing retains masked HTTPS credentials and supports explicit TLS removal', async ({
  page
}) => {
  await pageData(page, false, true);
  const channel = {
    id: 'tls-channel',
    revision: 7,
    name: '生产监控',
    scope_id: ids.platform,
    kind: 'webhook',
    status: 'active',
    rate_limit_per_minute: 42,
    config: {
      url: 'configured',
      tls_https: 'true',
      tls_ca: 'configured',
      tls_cert: 'configured',
      tls_key: 'configured'
    }
  };
  await page.route('**/notification-providers?**', (route) =>
    route.fulfill({
      json: collection([
        {
          kind: 'webhook',
          name: 'Webhook',
          supported: true,
          tls_endpoint: 'url',
          fields: [
            {
              name: 'url',
              label: 'Webhook URL',
              type: 'url',
              required: true,
              secret: true
            }
          ]
        }
      ])
    })
  );
  await page.route('**/notification-channels?**', (route) =>
    route.fulfill({ json: collection([channel]) })
  );
  const changes: unknown[] = [];
  await page.route('**/notification-channels/tls-channel', (route) => {
    changes.push(route.request().postDataJSON());
    return route.fulfill({ json: channel });
  });
  const button = (name: string) =>
    page.getByRole('button', { name, exact: true });
  await page.goto('./');
  await button('通知').click();
  const dialog = page.getByRole('dialog', { name: '编辑通道' });
  const key = dialog.getByPlaceholder(/粘贴客户端私钥/);
  await button('编辑通道 生产监控').click();
  await expect(key).toBeEnabled();
  await expect(key).toHaveValue('');
  const skip = dialog.getByRole('switch', { name: '跳过服务端证书校验' });
  const caNote = dialog
    .locator('.form-field-heading')
    .filter({ hasText: 'CA 证书' })
    .locator('.form-field-label-note');
  await skip.click();
  await expect(caNote).toHaveAttribute(
    'data-tooltip',
    /无法确认服务器身份。TLS 凭据已加密保存/
  );
  await skip.click();
  await expect(caNote).toHaveAttribute('data-tooltip', /^TLS 凭据已加密保存/);
  await expect(dialog.getByLabel('Webhook URL', { exact: true })).toHaveValue(
    ''
  );
  const rate = dialog.getByLabel('每分钟上限', { exact: true });
  await rate.fill('0');
  await expect(button('保存')).toBeDisabled();
  await rate.fill('42');
  await button('保存').click();
  await expect(dialog).toHaveCount(0);
  expect(changes[0]).toMatchObject({
    revision: 7,
    clear_tls: false,
    rate_limit_per_minute: 42
  });
  expect(changes[0]).toHaveProperty('config', {});
  await page.setViewportSize({ width: 390, height: 844 });
  await button('编辑通道 生产监控').click();
  await dialog
    .getByLabel('Webhook URL', { exact: true })
    .fill('http://example.invalid/ops');
  await expect(button('保存')).toBeDisabled();
  await dialog.getByRole('checkbox', { name: /清除已保存的/ }).check();
  await expect(key).toBeDisabled();
  expect(
    await dialog
      .locator('.modal-dialog-content')
      .evaluate((el) => el.scrollWidth <= el.clientWidth)
  ).toBe(true);
  await button('保存').click();
  await expect(dialog).toHaveCount(0);
  expect(changes[1]).toMatchObject({
    clear_tls: true,
    rate_limit_per_minute: 42
  });
  expect(changes[1]).toHaveProperty('config', {
    url: 'http://example.invalid/ops'
  });
});

test('notification channel dialog groups provider fields, persists tags and drops stale credentials', async ({
  page
}) => {
  await pageData(page, false, true);
  const field = (
    name: string,
    label: string,
    type = 'string',
    required = true,
    secret = false
  ) => ({ name, label, type, required, secret });
  await page.route('**/notification-providers?**', (route) =>
    route.fulfill({
      json: collection([
        {
          kind: 'googlechat',
          name: 'Google Chat',
          supported: true,
          fields: [
            field(
              'credentials_json',
              'Service Account JSON',
              'textarea',
              true,
              true
            ),
            field('space', 'Space')
          ]
        },
        {
          kind: 'mail',
          name: 'SMTP Email',
          supported: true,
          fields: [
            field('sender_address', 'Sender Address', 'email'),
            field('smtp_host', 'SMTP Host'),
            field('smtp_port', 'SMTP Port', 'number', false),
            field('receivers', 'Recipients'),
            field('smtp_user', 'SMTP User', 'string', false),
            field('smtp_password', 'SMTP Password', 'password', false, true)
          ]
        }
      ])
    })
  );
  const channels: Record<string, unknown>[] = [];
  await page.route('**/notification-channels?**', (route) =>
    route.fulfill({ json: collection(channels) })
  );
  await page.route('**/notification-channels', (route) => {
    const body = route.request().postDataJSON();
    const item = {
      ...body,
      id: 'mail-1',
      config: { ...body.config, smtp_password: 'configured' }
    };
    channels.push(item);
    return route.fulfill({ json: item });
  });
  await page.goto('./');
  const button = (name: string) =>
    page.getByRole('button', { name, exact: true });
  await button('通知').click();
  await button('新增通道').click();
  const dialog = page.getByRole('dialog', { name: '新增通道' });
  const input = (name: string) => page.getByLabel(name, { exact: true });
  await expect(input('Service Account JSON')).toBeVisible();
  const layout = await dialog
    .locator('.basics .form-field')
    .evaluateAll((fields) =>
      fields.map((field) => ({
        y: field.getBoundingClientRect().top,
        name: field.querySelector('.form-field-heading')?.textContent?.trim()
      }))
    );
  expect(layout.map(({ name }) => name)).toEqual([
    '通道名称*',
    'Provider*',
    '每分钟上限*',
    '所属级别*'
  ]);
  const basics = (await dialog.locator('.basics').boundingBox())!;
  const labels = (await dialog
    .locator('.channel-labels .form-field')
    .boundingBox())!;
  expect(labels.width).toBeCloseTo(basics.width, 0);
  expect(labels.y).toBeGreaterThan(basics.y + basics.height);
  expect(new Set(layout.map(({ y }) => y)).size).toBe(1);
  expect((await dialog.boundingBox())!.width).toBeCloseTo(780, 0);
  await expect(input('每分钟上限')).toHaveValue('1000');
  await input('每分钟上限').fill('2345');
  await input('通道名称').fill('生产值守邮箱');
  await input('通道标签').fill('env=prod');
  await input('通道标签').press('Enter');
  await input('Service Account JSON').fill('{"type": "service_account"}');
  await button('通知 Provider').click();
  await page.getByRole('option', { name: 'SMTP Email' }).click();
  await expect(input('Service Account JSON')).toHaveCount(0);
  await input('SMTP Host').fill('smtp.example.com');
  await input('SMTP Port').fill('587');
  await input('SMTP User').fill('ops');
  await input('SMTP Password').fill('example');
  await input('Sender Address').fill('ops@example.com');
  await input('Recipients').fill('oncall@example.com');
  expect(
    await dialog
      .locator('.field-row')
      .evaluateAll((rows) => rows.map((row) => row.children.length))
  ).toEqual([4, 4, 2]);
  await page.setViewportSize({ width: 390, height: 844 });
  await expect
    .poll(() =>
      dialog.evaluate((el) => {
        const content = el.querySelector('.modal-dialog-content')!;
        const fields = el.querySelectorAll('.basics .form-field');
        return (
          content.scrollWidth <= content.clientWidth &&
          el.getBoundingClientRect().width <= 390 &&
          fields[1].getBoundingClientRect().top >
            fields[0].getBoundingClientRect().top
        );
      })
    )
    .toBe(true);
  await button('创建').click();
  await expect(button('编辑通道 生产值守邮箱')).toBeVisible();
  expect(channels[0]).toMatchObject({
    kind: 'mail',
    labels: { env: 'prod' },
    config: {
      smtp_host: 'smtp.example.com',
      smtp_port: '587',
      receivers: 'oncall@example.com'
    }
  });
  expect(channels[0].config).not.toHaveProperty('credentials_json');
  expect(channels[0]).toHaveProperty('rate_limit_per_minute', 2345);
  await page.setViewportSize({ width: 1280, height: 800 });
  await input('搜索通知通道').fill('env=dev');
  await expect(button('编辑通道 生产值守邮箱')).toHaveCount(0);
  await input('搜索通知通道').fill('env=prod');
  await button('编辑通道 生产值守邮箱').click();
  await expect(button('通道所属级别')).toBeDisabled();
  await expect(input('每分钟上限')).toHaveValue('2345');
  await expect(input('SMTP Password')).toHaveValue('');
  await expect(input('SMTP Password')).toHaveAttribute(
    'placeholder',
    '留空保留原值'
  );
  await expect(button('移除 env=prod')).toHaveCount(1);
});

test('notification channel manager creates a channel without sharing options and cannot edit rules', async ({
  page
}) => {
  await pageData(page, false, true);
  await page.route('**/notification-access', (route) =>
    route.fulfill({
      json: {
        'notification:read': [ids.platform, ids.team],
        'notification:channel:manage': [ids.platform, ids.team],
        'notification:test': [ids.platform, ids.team]
      }
    })
  );
  await page.route('**/notification-providers?**', (route) =>
    route.fulfill({
      json: collection([
        { kind: 'mail', name: '邮件', supported: true, fields: [] }
      ])
    })
  );
  await page.route('**/notification-channels', (route) =>
    route.fulfill({
      json: { id: 'channel', ...route.request().postDataJSON() }
    })
  );
  await page.goto('./');
  const button = (name: string) =>
    page.getByRole('button', { name, exact: true });
  await button('通知').click();
  await button('新增通道').click();
  await expect(button('新增规则')).toHaveCount(0);
  await page.getByLabel('通道名称', { exact: true }).fill('通道一');
  await expect(button('通道可用范围')).toHaveCount(0);
  await expect(button('指定下级范围')).toHaveCount(0);
  const create = page.waitForRequest(
    (r) => r.url().endsWith('/notification-channels') && r.method() === 'POST'
  );
  await button('创建').click();
  const channel = (await create).postDataJSON();
  expect(channel.scope_id).toBe(ids.platform);
  expect(channel).not.toHaveProperty('share_mode');
  expect(channel).not.toHaveProperty('shared_scope_ids');
});

test('notification retry uses the delivery owner and recorded attempt after confirmation', async ({
  page
}) => {
  await pageData(page, false, true);
  await page.route('**/inspection-notification-rules?**', (route) =>
    route.fulfill({
      json: collection([
        {
          id: 'r',
          name: '巡检',
          scope_id: ids.platform,
          conditions: [],
          targets: [],
          status: 'active'
        }
      ])
    })
  );
  await page.route(
    '**/inspection-notification-rules/r/notifications?**',
    (route) =>
      route.fulfill({
        json: collection([
          {
            id: 'd',
            scope_id: ids.team,
            channel_name: '邮件',
            subject: '告警',
            message: '巡检正文',
            retry_attempt: 3,
            status: 'failed',
            created_at: user.created_at
          }
        ])
      })
  );
  await page.route('**/notification-deliveries/d/retry', (route) =>
    route.fulfill({ status: 202, json: { status: 'queued' } })
  );
  await page.goto('./');
  const button = (name: string) =>
    page.getByRole('button', { name, exact: true });
  await button('通知').click();
  await button('展开 巡检').click();
  await button('重新投递').click();
  await expect(page.getByText(/可能产生重复通知/)).toBeVisible();
  const retry = page.waitForRequest((r) =>
    r.url().endsWith('/notification-deliveries/d/retry')
  );
  await button('确认投递').click();
  expect((await retry).postDataJSON()).toEqual({
    scope_id: ids.team,
    attempt: 3
  });
});

for (const [tab, endpoint, region] of [
  ['资源', 'resources', '.resource-catalog-row'],
  ['通知', 'notification-channels', '.notification-channel-panel'],
  ['通知', 'inspection-notification-rules', '.notification-rule-panel'],
  ['巡检', 'inspection-tasks', '#inspection-tasks'],
  ['技能', 'skills', '.skill-list-panel'],
  ['专家', 'experts', '.expert-card-grid'],
  ['专家', 'expert-groups', '.expert-card-grid']
] as const) {
  test(`status changes preserve rows and isolate pending switches in ${endpoint}`, async ({
    page
  }) => {
    await pageData(page, false, true);
    await page.route('**/api/v1/roles/', (route) =>
      route.fulfill({
        json: collection([
          {
            id: 'role',
            name: 'Manager',
            scope_type: 'platform',
            permissions: ['skill:manage', 'inspection:manage']
          }
        ])
      })
    );
    if (tab === '通知')
      await page.route('**/notification-providers?**', (route) =>
        route.fulfill({ json: collection([]) })
      );
    if (endpoint === 'expert-groups')
      await page.route('**/api/v1/experts?**', (route) =>
        route.fulfill({ json: collection([]) })
      );
    const fields: Record<string, object> = {
      resources: {
        kind: 'Redis',
        form: 'Direct',
        config: { host: 'cache.local' },
        permissions: ['resource:read', 'resource:update', 'resource:delete']
      },
      'notification-channels': { kind: 'webhook', rate_limit_per_minute: 1000 },
      'inspection-notification-rules': {
        conditions: [],
        targets: [],
        active_days: [],
        active_dates: [],
        active_ranges: []
      },
      'inspection-tasks': {
        revision: 1,
        cron: '0 * * * *',
        target_scope_ids: [],
        target_resource_ids: [],
        target_application_ids: []
      }
    };
    const rows = ['one', 'two'].map((id) => ({
      id,
      name: id,
      status: 'active',
      scope_id: ids.platform,
      ...(fields[endpoint] ?? { source: 'user', tags: [], config: {} })
    }));
    let reads = 0;
    const updates: string[] = [];
    let release!: () => void;
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    await page.route(`**/api/v1/${endpoint}?**`, (route) => {
      reads++;
      return route.fulfill({ json: collection(rows) });
    });
    const suffix =
      endpoint === 'resources'
        ? '/'
        : endpoint === 'inspection-tasks'
          ? '/status'
          : '';
    await page.route(`**/api/v1/${endpoint}/*${suffix}`, async (route) => {
      if (route.request().method() !== 'PATCH') return route.fallback();
      const id = new URL(route.request().url()).pathname
        .split(`/${endpoint}/`)[1]
        .split('/')[0];
      const status = route.request().postDataJSON().status;
      updates.push(id);
      if (id === 'one') await pending;
      if (id === 'two')
        return route.fulfill({
          status: 400,
          json: { error: { code: 'E0024', message: '状态更新失败' } }
        });
      rows[0].status = status;
      return route.fulfill(
        endpoint === 'inspection-tasks' ? { status: 204 } : { json: rows[0] }
      );
    });
    await page.goto('./');
    await page.getByRole('button', { name: tab, exact: true }).click();
    const controls = page.locator(region).getByRole('switch');
    await expect(controls).toHaveCount(2);
    const first = controls.first(),
      second = controls.last();
    if (endpoint === 'inspection-notification-rules') {
      const toggle = page.getByRole('button', { name: '展开 one' });
      const checkbox = page.getByRole('checkbox', { name: '选择 one' });
      const icon = (await toggle.locator('svg').boundingBox())!;
      const cell = (await toggle.locator('..').boundingBox())!;
      expect(icon.x + icon.width / 2).toBeCloseTo(cell.x + cell.width / 2, 0);
      expect(cell.x + cell.width).toBeLessThanOrEqual(
        (await checkbox.boundingBox())!.x
      );
      await checkbox.check();
      await toggle.click();
    }
    const original = await first.elementHandle();
    const initialReads = reads;
    await first.click();
    await expect(first).not.toBeChecked();
    await expect(first).toHaveAttribute('aria-busy', 'true');
    await expect(first).toHaveCSS('opacity', '1');
    await expect(second).toBeEnabled();
    await expect(second).toHaveCSS('opacity', '1');
    await first.evaluate((el) => (el as HTMLButtonElement).click());
    await second.click();
    await expect.poll(() => updates.length).toBe(2);
    await expect(second).toBeChecked();
    await expect(second).toBeEnabled();
    await expect(first).not.toBeChecked();
    release();
    await expect(first).toBeEnabled();
    await expect(first).not.toBeChecked();
    await expect(second).toBeChecked();
    expect(updates).toEqual(['one', 'two']);
    if (endpoint === 'inspection-tasks')
      await expect.poll(() => reads).toBe(initialReads + 1);
    else expect(reads).toBe(initialReads);
    expect(await original.evaluate((el) => el.isConnected)).toBe(true);
    await first.click();
    await expect(first).toBeChecked();
    await expect(first).toBeEnabled();
    expect(rows[0].status).toBe('active');
    if (endpoint === 'inspection-notification-rules') {
      await expect(
        page.getByRole('checkbox', { name: '选择 one' })
      ).toBeChecked();
      await expect(
        page.getByRole('button', { name: /折叠 one/ })
      ).toBeVisible();
    }
  });
}

test('filtered notification rules remain visible until the status search refresh completes', async ({
  page
}) => {
  await pageData(page, false, true);
  const rules = ['one', 'two'].map((id) => ({
    id,
    scope_id: ids.platform,
    name: id,
    status: 'active',
    conditions: [],
    targets: [],
    active_days: [],
    active_ranges: [],
    active_dates: []
  }));
  let release!: () => void;
  const pending = new Promise<void>((resolve) => {
    release = resolve;
  });
  let refreshing = false;
  await page.route('**/inspection-notification-rules?**', async (route) => {
    const query = new URL(route.request().url()).searchParams.get('q');
    if (query && rules[0].status === 'disabled') {
      refreshing = true;
      await pending;
    }
    return route.fulfill({
      json: collection(rules.filter((row) => row.status === query))
    });
  });
  await page.route('**/inspection-notification-rules/one', (route) => {
    rules[0].status = route.request().postDataJSON().status;
    return route.fulfill({ json: rules[0] });
  });
  await page.goto('./');
  await page.getByRole('button', { name: '通知', exact: true }).click();
  await page.getByRole('textbox', { name: '搜索通知规则' }).fill('active');
  const panel = page.locator('.notification-rule-panel');
  await panel.getByRole('button', { name: '展开 two' }).click();
  const original = await panel
    .getByRole('switch', { name: '停用 two' })
    .elementHandle();
  await panel.getByRole('switch', { name: '停用 one' }).click();
  await expect.poll(() => refreshing).toBe(true);
  await expect(panel.getByRole('switch', { name: '启用 one' })).toBeVisible();
  await expect(panel.getByRole('button', { name: '折叠 two' })).toBeVisible();
  release();
  await expect(panel.getByRole('switch')).toHaveCount(1);
  await expect(panel.getByRole('button', { name: '折叠 two' })).toBeVisible();
  expect(await original.evaluate((el) => el.isConnected)).toBe(true);
});
