import { collection } from './collection';
import { expect, test } from '@playwright/test';

test('successive team creation preserves the workspace scope and existing teams without reloading', async ({
  page
}) => {
  const timestamp = '2026-01-01T00:00:00Z';
  const user = {
    id: 'admin',
    username: 'admin',
    display_name: '管理员',
    status: 'active',
    created_at: timestamp,
    updated_at: timestamp
  };
  const team = (id: string, name: string) => ({
    id,
    name,
    platform_id: 'platform',
    scope: {
      id: `scope-${id}`,
      type: 'team',
      parent_id: 'platform',
      status: 'active'
    },
    description: '',
    icon: 'lucide:Building',
    labels: {},
    owner_ids: [],
    status: 'active',
    created_at: timestamp,
    updated_at: timestamp
  });
  const teams = [team('existing', '已有团队')];
  let teamReads = 0;
  let createRequests = 0;
  let failCreate = false;
  let releaseCreate: (() => void) | undefined;
  await page.route('**/api/v1/**', async (route) => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    const json = (body: unknown, status = 200) =>
      route.fulfill({ status, json: body });
    if (path.endsWith('/auth/bootstrap')) return json({ required: false });
    if (path.endsWith('/auth/me/context'))
      return json({ platform_admin: true, platform_role: true });
    if (path.endsWith('/auth/me')) return json(user);
    if (path.endsWith('/auth/me/preferences'))
      return json({
        theme: 'light',
        sidebar_mode: 'fixed',
        sidebar_collapsed: false
      });
    if (path.endsWith('/platform'))
      return json({
        id: 'platform',
        name: '平台',
        code: 'default',
        scope: { id: 'platform', type: 'platform', status: 'active' },
        status: 'active'
      });
    if (path.endsWith('/teams/')) {
      if (request.method() === 'POST') {
        createRequests++;
        if (failCreate)
          return json(
            { error: { code: 'conflict', message: '团队名称已存在' } },
            409
          );
        await new Promise<void>((resolve) => {
          releaseCreate = resolve;
        });
        const created = team(
          `created-${createRequests}`,
          request.postDataJSON().name
        );
        teams.push(created);
        return json(created, 201);
      }
      teamReads++;
      return json({
        items: teams,
        total: teams.length,
        has_more: false,
        next: null
      });
    }
    if (path.endsWith('/users/')) return json(collection([user]));
    if (
      [
        'groups',
        'roles',
        'role-bindings',
        'resource-roles',
        'resource-role-bindings'
      ].some((name) => path.endsWith('/' + name + '/')) ||
      path.endsWith('/resources/schemas')
    )
      return json(collection([]));
    return json({ items: [], total: 0, has_more: false, next: null });
  });
  await page.goto('./');
  await expect(
    page.getByRole('button', { name: '切换范围：全部团队，全部项目' })
  ).toBeVisible();
  await page.getByRole('button', { name: '权限', exact: true }).click();
  await expect(page.locator('.access-scope-team-list')).toContainText(
    '已有团队'
  );
  const readsBefore = teamReads;
  for (const name of ['新增团队一', '新增团队二']) {
    releaseCreate = undefined;
    await page.getByRole('button', { name: '新增团队', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: '新增团队', exact: true });
    await dialog.getByLabel('团队名称', { exact: true }).fill(name);
    await dialog.getByRole('button', { name: '创建', exact: true }).click();
    await expect.poll(() => Boolean(releaseCreate)).toBe(true);
    await expect(dialog).toBeVisible();
    await expect(
      dialog.getByRole('button', { name: '创建', exact: true })
    ).toBeDisabled();
    await expect(page.locator('.access-scope-team-list')).toContainText(
      '已有团队'
    );
    releaseCreate!();
    await expect(dialog).not.toBeVisible();
    await expect(page.locator('.access-scope-team-list')).toContainText(name);
    await expect(
      page.getByRole('button', { name: '切换范围：全部团队，全部项目' })
    ).toBeVisible();
  }
  await expect(page.locator('.access-scope-team-node')).toHaveCount(3);
  expect(teamReads).toBe(readsBefore);
  expect(createRequests).toBe(2);

  await page
    .getByRole('button', { name: '切换范围：全部团队，全部项目' })
    .click();
  await page
    .locator('.global-scope-team-row')
    .filter({ hasText: '已有团队' })
    .click();
  await page
    .getByRole('button', { name: '切换到已有团队下的全部项目', exact: true })
    .click();
  await expect(page.locator('.access-scope-team-node')).toHaveCount(1);
  await page.getByRole('button', { name: '新增团队', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: '新增团队', exact: true });
  await dialog.getByLabel('团队名称', { exact: true }).fill('失败团队');
  failCreate = true;
  await dialog.getByRole('button', { name: '创建', exact: true }).click();
  await expect(
    dialog.getByRole('button', { name: '创建', exact: true })
  ).toBeEnabled();
  await expect(dialog).toBeVisible();
  await expect(page.locator('.access-scope-team-node')).toHaveCount(1);
  await expect(
    page.getByRole('button', { name: '切换范围：已有团队，全部项目' })
  ).toBeVisible();
  await expect(page.locator('.access-scope-team-list')).not.toContainText(
    '失败团队'
  );
});
