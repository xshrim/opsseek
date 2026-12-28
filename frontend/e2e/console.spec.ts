import { collection } from './collection';
import { expect, test, type Page } from '@playwright/test';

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
            id: 'user-created',
            username: body.username,
            display_name: body.display_name || body.username,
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
          rate_limit_per_minute: 30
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
    await expect(row).toContainText('可管理');
    await row.getByRole('checkbox').check();
    await page.getByRole('button', { name: /切换范围：平台工程/ }).click();
    await page
      .locator('.global-scope-project-option')
      .filter({ hasText: '支付服务' })
      .click();
    await expect(row.getByRole('checkbox')).not.toBeChecked();
    await expect(row).toContainText('可管理');
    await expect(row.getByRole('checkbox')).toBeEnabled();
    await expect(
      row.locator('.resource-row-actions button:enabled')
    ).toHaveCount(3);
    await expect(page.locator('.resource-delete-selected')).toBeDisabled();
    await expect(page.locator('.catalog-root')).toContainText('1');
    await row.getByRole('button', { name: '编辑资源' }).click();
    const dialog = page.locator('.resource-workflow-dialog');
    await expect(dialog.getByRole('textbox', { name: '资源名称' })).toHaveValue(
      shared.name
    );
    await expect(dialog).toContainText('团队 · 平台工程');
    await dialog.getByRole('button', { name: '取消', exact: true }).click();
    await row.getByRole('button', { name: '停用资源' }).click();
    await expect(row.getByRole('button', { name: '启用资源' })).toBeEnabled();
    await expect(row).toContainText('可管理');
    await row.getByRole('checkbox').check();
    await expect(page.locator('.resource-delete-selected')).toBeEnabled();
    await row.getByRole('button', { name: '删除资源' }).click();
    await expect(page.getByText('删除资源“shared-cache”？')).toBeVisible();
  });

  test('edits Redis without replacing saved credentials', async ({ page }) => {
    await pageData(page, false, true);
    const resource = {
      id: 'redis-edit',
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
    await page.route('**/api/v1/connection-tests/draft?kind=redis', (route) => {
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
    await page.reload();
    await page.getByLabel('打开用户菜单').click();
    await page.getByRole('menuitem', { name: '个人中心' }).click();
    const profileToggle = page.getByRole('switch', {
      name: '自动滚动加载更多条目'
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
    await experts.click();
    await toggle.scrollIntoViewIfNeeded();
    await expect(toggle).not.toBeChecked();
    await page.getByRole('button', { name: '加载更多专家' }).click();
    await expect(page.getByText('已显示 20', { exact: true })).toBeVisible();
    expect(requests).toEqual([1, 2, 3, 3, 1, 2]);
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
    await page.getByRole('button', { name: '展开权限菜单' }).click();
    await page.getByRole('button', { name: '团队管理' }).click();
    await page.getByRole('button', { name: '添加团队' }).click();

    const dialog = page.getByRole('dialog', { name: '新增团队' });
    await expect(dialog.getByLabel('名称')).toBeVisible();
    await expect(dialog.getByLabel('团队名称')).toHaveCount(0);
    await dialog.getByLabel('选择团队图标').click();
    const picker = page.getByRole('dialog', { name: '选择图标' });
    await picker.getByLabel('搜索图标').fill('Activity');
    await picker.getByRole('button', { name: '选择图标 Activity' }).click();
    await dialog.getByLabel('选择团队图标').click();
    await picker.getByLabel('搜索图标').fill('Bot');
    await expect(
      picker.getByRole('button', { name: '选择图标 Bot', exact: true })
    ).toBeVisible();
    await picker
      .getByRole('button', { name: '选择图标 Bot', exact: true })
      .click();
    await dialog.getByLabel('名称').fill('数据库平台');
    await dialog.getByLabel('描述').fill('数据库平台团队');
    await dialog.getByRole('button', { name: '创建团队' }).click();
    await expect(page.getByText('团队“数据库平台”已创建')).toBeVisible();
  });

  test('creates a user with an auto-filled display name and inline password', async ({
    page
  }) => {
    await pageData(page, false, true);
    await page.goto('/');
    await page.getByRole('button', { name: '展开权限菜单' }).click();
    await page.getByRole('button', { name: '用户管理' }).click();
    await page.getByRole('button', { name: '添加用户' }).click();

    const dialog = page.getByRole('dialog', { name: '新增用户' });
    await dialog.getByLabel('用户名').fill('database-operator');
    await expect(dialog.getByLabel('显示名')).toHaveValue('database-operator');
    await expect(dialog.locator('.new-user-grant-header')).toContainText(
      '级别'
    );
    await expect(dialog.locator('.new-user-grant-header')).toContainText(
      '对象'
    );
    await expect(dialog.locator('.new-user-grant-header')).toContainText(
      '角色'
    );
    await dialog.getByLabel('授权级别').selectOption('team');
    await dialog.getByLabel('授权对象').selectOption(ids.team);
    await dialog.getByLabel('角色').selectOption('role-team-owner');
    await dialog.getByRole('button', { name: '创建用户并授权' }).click();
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
    await page.getByRole('button', { name: '展开权限菜单' }).click();
    await page.getByRole('button', { name: '用户管理' }).click();
    await page.getByRole('button', { name: '添加用户' }).click();

    const dialog = page.getByRole('dialog', { name: '新增用户' });
    await dialog.getByLabel('用户名').fill('project-viewer');
    await dialog.getByLabel('授权级别').selectOption('project');
    await dialog.getByLabel('授权对象').selectOption(ids.project);
    await dialog.getByLabel('角色').selectOption('role-project-viewer');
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
    await page.getByRole('button', { name: '展开权限菜单' }).click();
    await page.getByRole('button', { name: '用户管理' }).click();
    await page.getByLabel('编辑用户 支付负责人').click();

    const dialog = page.getByRole('dialog', { name: '编辑用户与授权' });
    await expect(dialog.getByLabel('用户名不可修改')).toBeDisabled();
    await expect(dialog.getByLabel('显示名')).toBeEditable();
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
      const channelCount = page.locator('.provider-list .list-toolbar strong');
      if (view === '模型') await expect(channelCount).toHaveText('1 个渠道');
      await input.fill('查询较长的搜索内容'.repeat(6));
      if (view === '模型') await expect(channelCount).toHaveText('0 个渠道');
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
      if (view === '模型') await expect(channelCount).toHaveText('1 个渠道');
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
    await expect(composer).toHaveValue(/\/db\(数据库核查\)/);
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
      }
      if (type === 'tool.completed' && payload.call_id === 'a') {
        await expect(active).toHaveCount(1);
        await expect(active).toContainText('查询锁等待');
        await expect(page.getByText('420ms', { exact: true })).toBeVisible();
      }
      if (type === 'tool.completed' && payload.call_id === 'b') {
        await expect(active).toHaveCount(0);
        await expect(
          page.locator('.diagnosis-live-action.summary')
        ).toContainText('2 个动作');
      }
    }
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
      await expect(composer).toHaveValue('');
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
    await page.getByRole('tab', { name: '证据链', exact: true }).click();
    await expect(
      coverage
        .getByRole('listitem')
        .filter({ hasText: /resource-1\s*读取完成/ })
    ).toBeVisible();
  });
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
  await expect(page.locator('.trace-detail-heading')).toBeVisible();
  const workspace = page.locator('.observability-workspace');
  for (const [width, height] of [
    [1600, 900],
    [1600, 1440],
    [1600, 1600],
    [960, 1150],
    [390, 1450],
    [1280, 540]
  ]) {
    await page.setViewportSize({ width, height });
    const box = await workspace.evaluate((el) => ({
      heights: Array.from(el.children, (c) => c.getBoundingClientRect().height),
      bottom: el.getBoundingClientRect().bottom,
      overflow: document.documentElement.scrollWidth - innerWidth
    }));
    expect(Math.max(...box.heights) - Math.min(...box.heights)).toBeLessThan(1);
    expect(box.overflow).toBeLessThanOrEqual(0);
    if (height > 540)
      expect(Math.abs(height - box.bottom - 24)).toBeLessThan(2);
    else expect(box.heights[0]).toBeGreaterThanOrEqual(320);
  }
  await page.setViewportSize({ width: 1440, height: 900 });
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
});

test('inspection event heading shrinks the search box without wrapping', async ({
  page
}) => {
  await pageData(page, false, true);
  await page.goto('./');
  await page.getByRole('button', { name: '巡检', exact: true }).click();
  const panel = page.locator('.inspection-events');
  const heading = panel.locator('.inspection-event-heading');
  const desktopWidth = await panel.evaluate((el) => {
    el.style.width = '600px';
    return el.querySelector('.search-input-shell')!.getBoundingClientRect()
      .width;
  });
  for (const width of [490, 450, 400, 390, 360, 320]) {
    await panel.evaluate((el, w) => (el.style.width = w + 'px'), width);
    const [title, search, filter] = await heading
      .locator(':scope > *')
      .evaluateAll((items) =>
        items.map((item) => item.getBoundingClientRect())
      );
    expect(title.right).toBeLessThan(search.left);
    expect(search.right).toBeLessThan(filter.left);
    expect(search.top).toBeLessThan(filter.bottom);
    expect(search.bottom).toBeGreaterThan(filter.top);
    expect(search.width).toBeLessThan(desktopWidth);
    expect(filter.right - title.left).toBeLessThan(width);
    await expect(heading.getByRole('textbox')).toBeVisible();
  }
});

test('inspection scope toggle applies to tasks, runs, summary and events', async ({
  page
}) => {
  await pageData(page, false, true);
  await page.goto('./');
  await page.getByRole('button', { name: '巡检', exact: true }).click();
  const requests = ['tasks', 'runs', 'summary', 'events'].map((name) =>
    page.waitForRequest((request) => {
      const url = new URL(request.url());
      return (
        url.pathname.endsWith('/inspection-' + name) &&
        url.searchParams.get('current_only') === 'true'
      );
    })
  );
  await page.getByRole('checkbox', { name: '仅当前范围' }).check();
  await Promise.all(requests);
});

test('inspection editor fills its row and displays localized application types', async ({
  page
}) => {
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
    .getByRole('button', { name: '插入描述模板' });
  await expect(link).toHaveCSS('font-size', '12px');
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
  await advanced.click();
  await expect(form.getByLabel('超时（秒）')).toBeVisible();
  await checkDebugAlignment();
  await advanced.click();
  await expect(form.getByLabel('超时（秒）')).toBeHidden();
  await link.click();
  await form.getByLabel('巡检目标', { exact: true }).first().click();
  for (const label of ['虚拟机', '容器化', '云原生'])
    await expect(
      page.getByText('应用 · ' + label, { exact: true }).first()
    ).toBeVisible();
  await page.keyboard.press('Escape');
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(fields.first()).toBeVisible();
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
  await page.route('**/inspection-tasks/debug', (route) => {
    expect(route.request().postDataJSON()).toMatchObject({
      timeout_seconds: 300,
      max_tool_calls: 24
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
              level: 'normal',
              content: '## 运行正常',
              unchecked: [],
              notify: false,
              reason: '仅生成报告'
            }
          }
        : {
            status: 'running',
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
  const model = form.getByRole('button', { name: '巡检模型', exact: true });
  await expect(model).toHaveText('渠道甲 · 同名模型');
  await model.click();
  await form.getByRole('button', { name: '渠道乙', exact: true }).click();
  await form.getByRole('button', { name: '同名模型', exact: true }).click();
  await expect(model).toHaveText('渠道乙 · 同名模型');
  await expect(form.getByLabel('超时（秒）')).toHaveValue('300');
  await form.getByRole('button', { name: '插入描述模板' }).click();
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
      .getByText('插入描述模板')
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
  await expect(details.locator('aside dt')).toHaveCount(18);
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
  test('saves and edits a disabled inspection task', async ({ page }) => {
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
      task = { ...request.postDataJSON(), id: 'task-draft' };
      return route.fulfill({ json: task, status: 201 });
    });
    await page.goto('/');
    await page.getByRole('button', { name: '巡检', exact: true }).click();
    await page.getByRole('button', { name: '新增巡检', exact: true }).click();
    const form = page.locator('#inspection-task-form');
    await form.getByLabel('任务名称').fill('待配置巡检');
    await expect(
      page.getByRole('button', { name: '暂存', exact: true })
    ).toBeDisabled();
    const level = form.getByRole('button', { name: '任务级别', exact: true });
    await expect(level).toContainText('平台 · 验收平台');
    await level.click();
    await form.getByText('团队 · 平台工程', { exact: true }).click();
    await expect(level).toContainText('团队 · 平台工程');
    const picker = form.getByRole('button', { name: '巡检模型', exact: true });
    await picker.click();
    await form.getByRole('button', { name: '测试模型', exact: true }).click();
    await page.getByRole('button', { name: '暂存', exact: true }).click();
    await expect(page.getByText('待配置巡检', { exact: true })).toBeVisible();
    expect(task?.status).toBe('disabled');
    expect(task?.scope_id).toBe(ids.team);
    expect(task).toMatchObject({
      provider_id: 'channel',
      model_name: '测试模型'
    });
    await page.getByRole('button', { name: '编辑', exact: true }).click();
    await expect(picker).toHaveText('巡检渠道 · 测试模型');
    await expect(level).toBeDisabled();
    await expect(level).toContainText('团队 · 平台工程');
    await form.getByRole('button', { name: '插入描述模板' }).click();
    await page.getByRole('button', { name: '暂存', exact: true }).click();
    await expect.poll(() => task?.description).toContain('业务目标');
    expect(task?.scope_id).toBe(ids.team);
  });
  test('shows persisted target coverage in inspection history', async ({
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
              window_end: user.updated_at,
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
    await expect(page.getByText('1 / 2 个目标完成')).toBeVisible();
    await page.getByText('执行证据', { exact: true }).click();
    await page.getByRole('button', { name: '加载证据目录' }).click();
    await page.getByRole('button', { name: /database_status/ }).click();
    await expect(
      page.getByText('"database is reachable"', { exact: true })
    ).toBeVisible();
  });
});
