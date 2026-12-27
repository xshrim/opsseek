import { readFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';

const imports = readFileSync('src/main.ts', 'utf8')
  .split('\n')
  .filter((line) => line.startsWith("import './") && line.includes(".css'"))
  .map((line) => line.replace("'./", "'/opsseek/src/"))
  .join('\n');

for (const theme of ['light', 'dark']) {
  test(
    'compact topology nodes and endpoint tooltips (' + theme + ')',
    async ({ page }) => {
      const errors: string[] = [];
      page.on('pageerror', (error) => errors.push(error.message));
      await page.route('**/topology-nodes.html', (route) =>
        route.fulfill({
          contentType: 'text/html',
          body:
            '<html data-theme="' +
            theme +
            '"><body><main id="fixture"></main><script type="module">' +
            imports +
            "import '/opsseek/e2e/fixtures/topology-nodes.ts';</script></body></html>"
        })
      );
      await page.goto('topology-nodes.html');
      const app = page.locator('[data-topology-node="orders-api"]');
      const primary = app.locator('.topology-node-primary');
      await expect(primary).toContainText('订单服务');
      await expect(primary.locator('.topology-scope-badge')).toHaveCount(0);
      await expect(primary.locator('.project-node-status')).toHaveText('事件');
      await expect(primary.locator('.project-node-status svg')).toHaveCount(1);
      await expect(app.locator('.topology-node-secondary')).toHaveText(
        '跨项目订单平台 项目外'
      );
      const endpoint = app.locator('.topology-node-endpoint');
      await expect(endpoint).toHaveText(
        'service-with-a-long-domain.example.com:8080'
      );
      const count = app.locator('.topology-instance-count');
      await expect(count).toHaveText('10');
      await count.hover();
      const detail = page.locator('.topology-detail-float');
      await expect(detail).toHaveCount(0);
      await expect(page.getByRole('tooltip')).toContainText('实例9');
      await expect(page.getByRole('tooltip')).toContainText(
        '[2001:db8::1]:8080'
      );
      await expect(page.getByRole('tooltip')).toHaveCSS(
        'white-space',
        'pre-wrap'
      );
      await endpoint.hover();
      await expect(detail).toHaveCount(0);
      await expect(page.getByRole('tooltip')).toHaveText(
        'service-with-a-long-domain.example.com:8080'
      );
      await page.mouse.move(0, 0);
      await app.locator('.topology-node-main').focus();
      await expect(page.getByRole('tooltip')).toHaveCount(0);
      await expect(
        page.locator('[data-topology-node="entity"] .topology-node-secondary')
      ).toHaveText('合作方 外部');
      await expect(
        page.locator('[data-topology-node="resource"] .topology-node-secondary')
      ).toHaveText('研发团队 团队');
      await expect(
        page.locator('[data-topology-node="entity"] .topology-node-instances')
      ).toHaveCount(0);
      await expect(
        page.locator('[data-topology-node="pending"] .topology-node-endpoint')
      ).toHaveText('获取中…');
      await expect(
        page.locator('[data-topology-node="empty"] .topology-instance-count')
      ).toHaveText('0');
      await expect(
        page.locator('[data-topology-node="external"] .topology-node-endpoint')
      ).toHaveText('10.0.0.1:8080');
      const layout = await app.evaluate((node) => {
        const rect = (selector: string) =>
          node.querySelector(selector)!.getBoundingClientRect();
        const endpoint = node.querySelector(
          '.topology-node-endpoint'
        ) as HTMLElement;
        return {
          width: node.getBoundingClientRect().width,
          rail: rect('.topology-node-type-rail').width,
          height: node.getBoundingClientRect().height,
          iconLeft: rect('.topology-node-icon').left,
          secondLeft: rect('.topology-node-secondary').left,
          thirdLeft: rect('.topology-node-endpoints').left,
          statusTop: rect('.project-node-status').top,
          primaryTop: rect('.topology-node-primary').top,
          primaryHeight: rect('.topology-node-primary').height,
          statusHeight: rect('.project-node-status').height,
          statusTransform: getComputedStyle(
            node.querySelector('.project-node-status')!
          ).transform,
          secondTop: rect('.topology-node-secondary').top,
          dividerTop: rect('.topology-node-divider').top,
          overflow: endpoint.scrollWidth > endpoint.clientWidth,
          countWidth: rect('.topology-node-instances').width,
          gap:
            rect('.topology-node-instances').left -
            rect('.topology-node-endpoint').right,
          endpointBottom: rect('.topology-node-endpoint').bottom,
          bottom: node.getBoundingClientRect().bottom
        };
      });
      expect(layout.width).toBe(200);
      expect(layout.rail).toBe(22);
      expect(layout.secondLeft).toBe(layout.iconLeft);
      expect(layout.thirdLeft).toBe(layout.iconLeft);
      expect(layout.statusTransform).toBe('matrix(1, 0, 0, 1, 0, -3)');
      expect(layout.secondTop).toBeLessThan(layout.dividerTop);
      expect(layout.height).toBe(72);
      expect(layout.overflow).toBe(true);
      expect(layout.countWidth).toBeLessThan(60);
      expect(layout.gap).toBeGreaterThanOrEqual(4);
      expect(layout.endpointBottom).toBeLessThan(layout.bottom);
      await expect(
        page.locator('.topology-edges path.edge-depends_on')
      ).toHaveAttribute('d', /^M/);
      await primary.locator('.project-node-status').hover();
      await expect(page.getByRole('tooltip')).toHaveCount(0);
      await expect(detail.locator('.topology-detail-actions')).toHaveCount(0);
      await expect(detail.locator('.topology-detail-identity')).toHaveText(
        '订单服务 orders-api'
      );
      await expect(detail.locator('dt')).toHaveText([
        '项目',
        '实例',
        '端点',
        '负责',
        '标签',
        '状态',
        '描述'
      ]);
      await expect(detail.locator('dd').nth(3)).toHaveText(
        '技术 张三 | 运维 李四'
      );
      await expect(detail.locator('dd').last()).toHaveText('处理订单');
      await expect(
        detail
          .locator('dt')
          .filter({ hasText: /^状态$/ })
          .locator('+ dd')
      ).toHaveText('事件');
      await expect(detail.locator('.project-node-status')).toHaveCount(0);
      const resource = page.locator('[data-topology-node="resource"]');
      await expect(resource.locator('.project-node-status')).toHaveText('异常');
      await expect(resource.locator('.project-node-status svg')).toHaveCount(1);
      await resource.hover();
      await expect(detail.locator('dt')).toHaveText([
        '资源',
        '端点',
        '归属',
        '标签',
        '状态'
      ]);
      await expect(detail).toContainText('运行时 · Docker');
      await expect(detail).toContainText('Docker · Direct');
      await expect(detail).toContainText('团队 · 研发团队');
      await expect(detail.locator('dd').last()).toHaveText('异常');
      await expect(detail.locator('.project-node-status')).toHaveCount(0);
      const entity = page.locator('[data-topology-node="entity"]');
      await expect(entity.locator('.project-node-status')).toHaveText('正常');
      await entity.locator('.topology-node-object').hover();
      await expect(page.getByRole('tooltip')).toHaveCount(0);
      await expect(detail.locator('dt')).toHaveText([
        '项目',
        '应用',
        '端点',
        '描述'
      ]);
      await expect(detail.locator('dd')).toHaveText([
        '合作方',
        '支付服务',
        'https://payment.example/api',
        '外部依赖'
      ]);
      await page.setViewportSize({ width: 600, height: 800 });
      expect(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= window.innerWidth
        )
      ).toBe(true);
      expect(errors).toEqual([]);
    }
  );
}

test('snapped preview matches the saved curve and its detail clears the line', async ({
  page
}) => {
  await page.setViewportSize({ width: 720, height: 900 });
  await page.route(/topology-nodes.html[?]/, (route) =>
    route.fulfill({
      contentType: 'text/html',
      body:
        '<html><body><main id="fixture"></main><script type="module">' +
        imports +
        "import '/opsseek/e2e/fixtures/topology-nodes.ts';</script></body></html>"
    })
  );
  const nodes = [
    { id: 'a', name: 'A', kind: 'annotation', position: { x: 16, y: 40 } },
    { id: 'b', name: 'B', kind: 'annotation', position: { x: 128, y: 220 } }
  ];
  let saved: { id: string } | undefined;
  await page.route('**/api/v1/**', (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith('/workspace'))
      return route.fulfill({
        json: { summary: {}, resources: [], applications: [], events: [] }
      });
    if (path.endsWith('/topology/edges')) {
      saved = { id: 'topology:link', ...route.request().postDataJSON() };
      return route.fulfill({ json: saved });
    }
    if (path.endsWith('/topology'))
      return route.fulfill({ json: { nodes, edges: saved ? [saved] : [] } });
    return route.fulfill({
      json: { items: [], total: 0, has_more: false, next: null }
    });
  });
  await page.goto('topology-nodes.html?configure');
  await page.getByRole('tab', { name: '拓扑' }).click();
  const a = page.locator('[data-topology-node="a"]');
  const b = page.locator('[data-topology-node="b"]');
  await b.scrollIntoViewIfNeeded();
  const start = (await a.boundingBox())!;
  const end = (await b.boundingBox())!;
  await page.mouse.move(start.x + start.width - 3, start.y + start.height / 2);
  await page.mouse.down();
  const preview = page.locator('.connection-preview');
  await expect(preview).toHaveAttribute('d', /^M 216 76 /);
  await page.mouse.move(end.x + 35, end.y + 5, { steps: 8 });
  await expect(b).toHaveClass(/connection-target/);
  const curve = await preview.getAttribute('d');
  await page.mouse.up();
  const edge = page.locator('.topology-edges path[role="button"]');
  await expect(edge).toHaveAttribute('d', curve!);
  await page.mouse.move(0, 0);
  await expect(page.locator('.topology-node-detail')).toHaveCount(0);
  const points = await edge.evaluate((element: SVGPathElement) => {
    const matrix = element.getScreenCTM()!;
    const length = element.getTotalLength();
    return Array.from({ length: 101 }, (_, i) => {
      const { x, y } = element
        .getPointAtLength((length * i) / 100)
        .matrixTransform(matrix);
      return { x, y };
    });
  });
  await page.mouse.move(points[50].x, points[50].y);
  const panel = page.locator('.topology-edge-detail');
  await expect(panel).toBeVisible();
  const box = (await panel.boundingBox())!;
  for (const node of [start, end]) {
    expect(
      box.x >= node.x + node.width ||
        box.x + box.width <= node.x ||
        box.y >= node.y + node.height ||
        box.y + box.height <= node.y
    ).toBe(true);
  }
  expect(
    points.every(
      (p) =>
        p.x < box.x ||
        p.x > box.x + box.width ||
        p.y < box.y ||
        p.y > box.y + box.height
    )
  ).toBe(true);
});

test('application status column and entity configuration on a narrow viewport', async ({
  page
}) => {
  await page.setViewportSize({ width: 720, height: 600 });
  await page.route(/topology-nodes.html[?]/, (route) =>
    route.fulfill({
      contentType: 'text/html',
      body:
        '<html><body><main id="fixture"></main><script type="module">' +
        imports +
        "import '/opsseek/e2e/fixtures/topology-nodes.ts';</script></body></html>"
    })
  );
  let submitted: unknown;
  await page.route('**/api/v1/**', (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith('/workspace'))
      return route.fulfill({
        json: {
          summary: {},
          resources: [],
          events: [
            {
              id: 'event',
              target_resource_id: 'host',
              level: 'warning',
              title: '关联事件',
              status: 'active'
            }
          ],
          applications: ['active', 'disabled', 'healthy'].map(
            (status, index) => ({
              id: status,
              name: status,
              project_id: 'project',
              status,
              runtime_kind: 'virtual_machine',
              instances: [],
              dependencies: index < 2 ? [{ target_resource_id: 'host' }] : [],
              relations: [],
              technical_owner_ids: [],
              operations_owner_ids: []
            })
          )
        }
      });
    if (path.endsWith('/topology'))
      return route.fulfill({
        json: {
          nodes: [
            ...(submitted
              ? [{ id: 'entity', kind: 'annotation', name: '合作方' }]
              : []),
            { id: 'existing', kind: 'annotation', name: '已有实体' },
            { id: 'other', kind: 'annotation', name: '另一实体' }
          ],
          edges: [
            {
              id: 'edge',
              source_id: 'existing',
              target_id: 'other',
              relation: 'depends_on'
            }
          ]
        }
      });
    if (path.endsWith('/annotations')) {
      submitted = route.request().postDataJSON();
      return route.fulfill({ json: { id: 'entity', kind: 'annotation' } });
    }
    if (path.endsWith('/position')) return route.fulfill({ status: 204 });
    return route.fulfill({
      json: { items: [], total: 0, has_more: false, next: null }
    });
  });
  await page.goto('topology-nodes.html?configure');
  const statuses = page.locator(
    '.project-applications-panel .project-node-status'
  );
  await expect(statuses).toHaveText(['事件', '异常', '正常']);
  await expect(statuses.locator('svg')).toHaveCount(3);
  await page.getByRole('tab', { name: '拓扑' }).click();
  const existing = page.locator(
    '[data-topology-node="existing"] .topology-node-title'
  );
  const detail = page.locator('.topology-node-detail');
  await page.locator('.topology-zoom-controls [data-tooltip="放大"]').click();
  const card = page.locator('[data-topology-node="existing"]');
  const edge = page.locator('.topology-edges path[role="button"]');
  const before = await card.getAttribute('style');
  const path = await edge.getAttribute('d');
  await existing.hover();
  await expect(detail).toContainText('已有实体');
  await expect(detail.locator('.topology-detail-actions')).toHaveCount(0);
  const node = (await card.boundingBox())!;
  const panel = (await detail.boundingBox())!;
  expect(
    panel.x >= node.x + node.width ||
      panel.x + panel.width <= node.x ||
      panel.y >= node.y + node.height ||
      panel.y + panel.height <= node.y
  ).toBe(true);
  await existing.click();
  await expect(detail.getByRole('button', { name: '移除' })).toBeVisible();
  const dataTransfer = await page.evaluateHandle(() => new DataTransfer());
  await page
    .getByRole('button', { name: '实体', exact: true })
    .dispatchEvent('dragstart', { dataTransfer });
  await page
    .locator('.topology-canvas-wrap')
    .dispatchEvent('drop', { dataTransfer, clientX: 240, clientY: 400 });
  const form = page.getByRole('region', { name: '配置拓扑组件' });
  await form.getByLabel('项目（可选）').fill('合作方');
  await form.getByLabel('端点（可选）').fill('https://partner.example');
  await form.getByLabel('描述（可选）').fill('外部支付接入');
  await form.getByRole('button', { name: '确认并添加' }).click();
  await expect(form).not.toBeVisible();
  await expect(page.locator('[data-topology-node="entity"]')).toBeVisible();
  await expect(card).toHaveAttribute('style', before!);
  await expect(card).toHaveClass(/selected/);
  await expect(edge).toHaveAttribute('d', path!);
  await expect(page.locator('.topology-zoom-controls')).toContainText('110%');
  expect(submitted).toEqual({
    project_name: '合作方',
    application_name: '',
    endpoint: 'https://partner.example',
    description: '外部支付接入'
  });
});

test('single-page application editor keeps runtime controls visible while creating an application', async ({
  page
}) => {
  await page.route('**/application-editor.html', (route) =>
    route.fulfill({
      contentType: 'text/html',
      body:
        '<html><body><main id="fixture"></main><script type="module">' +
        imports +
        "import '/opsseek/e2e/fixtures/application-editor.ts';</script></body></html>"
    })
  );
  await page.goto('/opsseek/application-editor.html');
  const dialog = page.locator('.application-editor-dialog');
  await dialog.getByRole('button', { name: /Host/ }).first().click();
  await expect(dialog.getByPlaceholder('支付 API')).toBeVisible();
  await dialog
    .locator('.runtime-choice-grid button')
    .filter({ hasText: 'Docker' })
    .click();
  await dialog.getByRole('textbox', { name: '应用 ID' }).fill('orders');
  await dialog.getByPlaceholder('支付 API').fill('订单服务');
  await expect(dialog.getByText('下一步')).toHaveCount(0);
  await dialog.locator('.modal-dialog-actions .primary').click();
  await expect(page.locator('body')).toHaveAttribute(
    'data-saved',
    /containerized/
  );
});
