import { collection } from './collection';
import { readFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';

const imports = [
  ...readFileSync('src/main.ts', 'utf8').matchAll(/import '(\.\/[^']+\.css)'/g)
]
  .map((m) => `import '/opsseek/src/${m[1].slice(2)}';`)
  .join('\n');
const description = '完整描述'.repeat(100);
const allowedTools = 'repository_search repository_file '.repeat(40);
const documentText = `---\nname: custom-skill\ndescription: Inspect evidence.\nmetadata:\n  version: 1.0.0\n  objects: Application\n  tags: 诊断\n---\n# 检查指南\n**重要**：读取证据。\n\`\`\`go\nfunc main() {}\n\`\`\`\n`;
function version(id: string, status = 'published') {
  const old = id.endsWith('v1');
  return {
    id,
    skill_id: id.startsWith('builtin') ? 'builtin' : 'custom',
    source_version_id: old ? '' : 'custom-v1',
    version: old ? 1 : 2,
    status,
    origin: 'test.zip',
    created_at: '2026-01-01T00:00:00Z',
    published_at: '2026-01-02T00:00:00Z',
    published_by: old ? '张三' : '李四',
    release_note: old ? '首次发布' : '增强巡检能力',
    content_sha256: 'a'.repeat(64),
    document: {
      frontmatter: {
        name: 'custom-skill',
        description,
        license: 'MIT',
        compatibility: '跨平台',
        allowed_tools: allowedTools,
        metadata: {
          version: old ? '1.0.0' : '1.1.0',
          objects: old ? 'Application' : 'PostgreSQL',
          tags: old ? '诊断' : '巡检'
        },
        fields: { name: 'custom-skill', description }
      },
      body: '# 检查指南',
      content_sha256: 'b'.repeat(64)
    },
    issues: [],
    files: [
      { path: 'SKILL.md', size: documentText.length, sha256: 'a'.repeat(64) },
      { path: 'assets/binary.dat', size: 2, sha256: 'b'.repeat(64) },
      { path: 'assets/image.svg', size: 96, sha256: 'c'.repeat(64) },
      ...(!old
        ? [{ path: 'references/check.md', size: 12, sha256: 'd'.repeat(64) }]
        : [])
    ]
  };
}

test.beforeEach(async ({ page }) => {
  await page.route('**/skill-registry.html*', (route) =>
    route.fulfill({
      contentType: 'text/html',
      body: `<html><body><main id="fixture" style="display:flex;flex-direction:column;height:100dvh"></main><output id="notice"></output><script type="module">${imports}import '/opsseek/e2e/fixtures/skill-registry.ts';</script></body></html>`
    })
  );
  await page.route('**/api/v1/**', (route) =>
    route.fulfill({
      json: { items: [], total: 0, has_more: false, next: null }
    })
  );
  await page.route('**/api/v1/skills/*/versions', (route) =>
    route.fulfill({
      json: collection(
        (route.request().url().includes('/builtin/')
          ? [version('builtin-v1')]
          : [version('custom-v2'), version('custom-v1')]
        ).map((item) => ({ ...item, files: null }))
      )
    })
  );
  await page.route('**/api/v1/skill-versions/*', (route) =>
    route.fulfill({ json: version(route.request().url().split('/').pop()!) })
  );
  await page.route('**/api/v1/skill-versions/*/file?*', (route) => {
    const path = new URL(route.request().url()).searchParams.get('path')!;
    return route.fulfill({
      contentType: 'application/octet-stream',
      body:
        path === 'SKILL.md'
          ? documentText
          : path.endsWith('.svg')
            ? '<svg xmlns="http://www.w3.org/2000/svg" width="160" height="80"><rect width="160" height="80" fill="blue"/></svg>'
            : path.endsWith('.md')
              ? '# 参考文档'
              : Buffer.from([0, 255])
    });
  });
  await page.goto('skill-registry.html');
});

test('disabled skill actions stay neutral on hover', async ({ page }) => {
  const actions = page.locator('.skill-list-actions').first();
  for (const name of ['编辑 内置示例', '删除 内置示例']) {
    const button = actions.getByRole('button', { name, exact: true });
    await expect(button).toBeDisabled();
    const idle = await button.evaluate((el) => {
      const { color, backgroundColor } = getComputedStyle(el);
      return { color, backgroundColor };
    });
    await button.hover();
    await expect(button).toHaveCSS('color', idle.color);
    await expect(button).toHaveCSS('background-color', idle.backgroundColor);
  }
});

test('version timeline selects independent snapshots without background highlighting in both themes', async ({
  page
}, testInfo) => {
  await page
    .getByRole('button', { name: '查看 自建示例', exact: true })
    .click();
  const details = page.getByRole('region', { name: '版本详情', exact: true });
  await expect(details).toContainText('PostgreSQL');
  await expect(details).toContainText('巡检');
  await expect(page.locator('.skill-package-tree > small')).toHaveText(
    '技能包 · 4 个文件'
  );
  expect(
    (await page.locator('.skill-package-tree > button').boundingBox())!.height
  ).toBeLessThanOrEqual(36);
  await expect(page.locator('.skill-timeline-node').first()).toContainText(
    '李四'
  );
  await expect(page.locator('.skill-timeline-node').first()).toContainText(
    '增强巡检能力'
  );
  await expect(page.locator('.skill-markdown-preview h1')).toHaveText(
    '检查指南'
  );
  await expect(page.locator('.skill-markdown-preview')).not.toContainText(
    'name: custom-skill'
  );
  await expect(page.locator('.skill-markdown-preview strong')).toHaveText(
    '重要'
  );
  for (const theme of ['light', 'dark']) {
    await page.evaluate(
      (value) => (document.documentElement.dataset.theme = value),
      theme
    );
    for (const selector of [
      '.skill-version-timeline',
      '.skill-timeline-node.selected',
      '.skill-package-workspace',
      '.skill-package-tree',
      '.skill-package-viewer',
      '.skill-markdown-preview',
      '.skill-markdown-preview pre'
    ]) {
      await expect(page.locator(selector)).toHaveCSS(
        'background-color',
        'rgba(0, 0, 0, 0)'
      );
    }
    const old = page.locator('.skill-timeline-node').last();
    await old.hover();
    await expect(old).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
    const dot = (await old.locator('.skill-timeline-dot').boundingBox())!;
    const rail = (await page.locator('.skill-timeline-rail').boundingBox())!;
    expect(dot.y + dot.height / 2).toBeCloseTo(rail.y + 18, 0);
    await old.click();
    await expect(details).toContainText('Application');
    await expect(details).toContainText('诊断');
    await expect(page.locator('.skill-package-tree > small')).toHaveText(
      '技能包 · 3 个文件'
    );
    await expect(
      page.getByRole('button', { name: '新版本', exact: true })
    ).toBeDisabled();
    await page.locator('.skill-timeline-node').first().click();
    await expect(details).toContainText('PostgreSQL');
    await page.screenshot({
      path: testInfo.outputPath(`skill-details-${theme}.png`),
      fullPage: true
    });
  }
  const overflow = await page
    .locator('.skill-version-description')
    .evaluate((el) => ({
      clipped: el.scrollWidth > el.clientWidth,
      tooltip: el.getAttribute('data-tooltip')
    }));
  expect(overflow.clipped).toBe(true);
  expect(overflow.tooltip).toBe(description);
  await expect(page.locator('.skill-version-tools b')).toHaveAttribute(
    'data-tooltip',
    allowedTools
  );
  await page.getByRole('button', { name: '源码', exact: true }).click();
  await expect(page.locator('.skill-file-preview')).toContainText(
    'name: custom-skill'
  );
  await expect(page.locator('.skill-file-preview')).toHaveCSS(
    'background-color',
    'rgba(0, 0, 0, 0)'
  );
  await page.getByRole('button', { name: '全部属性' }).click();
  const properties = page.getByRole('dialog', { name: '版本完整属性' });
  await expect(properties).toContainText(description);
  await expect(properties).toContainText(allowedTools.trim());
  await expect(properties).toContainText('李四');
  await properties.getByRole('button', { name: '关闭', exact: true }).click();
  await page.setViewportSize({ width: 390, height: 844 });
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth
    )
  ).toBe(true);
});

test('package viewer supports binary information, proportional images and read-only skills', async ({
  page
}) => {
  await page
    .getByRole('button', { name: '查看 内置示例', exact: true })
    .click();
  await expect(page.locator('.skill-markdown-preview h1')).toHaveText(
    '检查指南'
  );
  await page.getByRole('button', { name: 'binary.dat 2 B' }).click();
  await expect(page.locator('.skill-package-binary')).toContainText(
    '二进制文件'
  );
  await expect(page.locator('.skill-package-binary')).toContainText('SHA-256');
  await page.getByRole('button', { name: 'image.svg 96 B' }).click();
  const image = page.locator('.skill-package-image');
  await expect(image).toBeVisible();
  await expect(image).toHaveCSS('object-fit', 'contain');
  await expect
    .poll(() => image.evaluate((el: HTMLImageElement) => el.naturalWidth))
    .toBe(160);
  await expect(
    page.getByRole('button', { name: '新版本', exact: true })
  ).toHaveCount(0);
  await expect(
    page.locator('.skill-detail-footer [aria-label="删除技能"]')
  ).toHaveCount(0);
  await expect(
    page.getByRole('button', { name: /复制|设为范围默认/ })
  ).toHaveCount(0);
  const clone = page.getByRole('button', { name: '克隆技能 内置示例' });
  await expect(clone).toHaveAttribute('data-tooltip', '克隆技能');
  await clone.click();
  const dialog = page.getByRole('dialog', { name: '克隆技能' });
  await expect(dialog.getByLabel('克隆后的技能标识')).toHaveValue(
    'builtin-clone'
  );
  const request = page.waitForRequest('**/skill-versions/builtin-v1/copy');
  await dialog.getByRole('button', { name: '克隆技能' }).click();
  expect((await request).postDataJSON()).toEqual({
    scope_id: 'platform',
    name: 'builtin-clone'
  });
  await expect(page.locator('#notice')).toContainText('已克隆为可编辑草稿');
  await page.goto('skill-registry.html?readonly');
  await expect(
    page.getByRole('button', { name: '新增技能', exact: true })
  ).toHaveCount(0);
});

test('publish asks for a release note and failed publication can retry without duplicate drafts', async ({
  page
}) => {
  await page
    .getByRole('button', { name: '查看 自建示例', exact: true })
    .click();
  await expect(page.locator('.skill-markdown-preview')).toBeVisible();
  await page.getByRole('button', { name: '新版本', exact: true }).click();
  const editor = page.getByRole('dialog', { name: '编辑技能', exact: true });
  await expect(editor).toBeVisible();
  const source = editor.getByLabel('SKILL.md 内容', { exact: true });
  await source.fill(documentText + '\n保留本次修改。');
  let drafts = 0;
  let updates = 0;
  let publishes = 0;
  let releaseNote = '';
  let binaryAttachment = '';
  await page.route('**/api/v1/skills/custom/versions', (route) => {
    drafts++;
    binaryAttachment = route
      .request()
      .postDataJSON()
      .files.find(
        (file: { path: string }) => file.path === 'assets/binary.dat'
      ).content;
    return route.fulfill({ json: version('custom-v3', 'draft') });
  });
  await page.route('**/api/v1/skills/custom/versions/custom-v3', (route) => {
    updates++;
    return route.fulfill({ json: version('custom-v3', 'draft') });
  });
  await page.route(
    '**/api/v1/skills/custom/versions/custom-v3/publish',
    (route) => {
      publishes++;
      releaseNote = route.request().postDataJSON().release_note;
      return publishes === 1
        ? route.fulfill({
            status: 409,
            json: { error: { code: 'conflict', message: '版本已被引用' } }
          })
        : route.fulfill({ json: version('custom-v3') });
    }
  );
  await editor.getByRole('button', { name: '发布', exact: true }).click();
  let confirmation = page.getByRole('dialog', {
    name: '发布技能版本',
    exact: true
  });
  await expect(confirmation).toBeVisible();
  expect(drafts).toBe(0);
  await confirmation.getByRole('button', { name: '取消', exact: true }).click();
  await expect(editor).toBeVisible();
  await editor.getByRole('button', { name: '发布', exact: true }).click();
  confirmation = page.getByRole('dialog', {
    name: '发布技能版本',
    exact: true
  });
  await confirmation
    .getByLabel('版本说明', { exact: true })
    .fill('新增只读检查');
  await confirmation.getByRole('button', { name: '确认发布' }).click();
  await expect(editor).toBeVisible();
  await expect(editor.locator('.message-banner')).toBeVisible();
  await expect(source).toHaveValue(documentText + '\n保留本次修改。');
  expect(drafts).toBe(1);
  expect(binaryAttachment).toBe('AP8=');
  expect(releaseNote).toBe('新增只读检查');
  await editor.getByRole('button', { name: '发布', exact: true }).click();
  await expect(
    page
      .getByRole('dialog', { name: '发布技能版本', exact: true })
      .getByLabel('版本说明', { exact: true })
  ).toHaveValue('新增只读检查');
  await page
    .getByRole('dialog', { name: '发布技能版本', exact: true })
    .getByRole('button', { name: '确认发布' })
    .click();
  await expect(editor).toHaveCount(0);
  expect(drafts).toBe(1);
  expect(updates).toBe(1);
  expect(publishes).toBe(2);
  await expect(page.locator('#notice')).toContainText('技能已发布');
});

test('new skill publication reuses its imported draft after failure', async ({
  page
}) => {
  let imports = 0;
  let updates = 0;
  let publishes = 0;
  await page.route('**/api/v1/skills/import?*', (route) => {
    imports++;
    return route.fulfill({ json: { items: [version('custom-v3', 'draft')] } });
  });
  await page.route('**/api/v1/skills/custom/versions/custom-v3', (route) => {
    updates++;
    return route.fulfill({ json: version('custom-v3', 'draft') });
  });
  await page.route(
    '**/api/v1/skills/custom/versions/custom-v3/publish',
    (route) => {
      publishes++;
      return publishes === 1
        ? route.fulfill({
            status: 409,
            json: { error: { code: 'conflict', message: '发布冲突' } }
          })
        : route.fulfill({ json: version('custom-v3') });
    }
  );
  await page.getByRole('button', { name: '新增技能', exact: true }).click();
  const editor = page.getByRole('dialog', { name: '新增技能', exact: true });
  for (let attempt = 0; attempt < 2; attempt++) {
    await editor.getByRole('button', { name: '发布', exact: true }).click();
    const confirmation = page.getByRole('dialog', {
      name: '发布技能版本',
      exact: true
    });
    await confirmation.getByLabel('版本说明', { exact: true }).fill('初次发布');
    await confirmation.getByRole('button', { name: '确认发布' }).click();
    if (!attempt) await expect(editor.locator('.message-banner')).toBeVisible();
  }
  await expect(editor).toHaveCount(0);
  expect(imports).toBe(1);
  expect(updates).toBe(1);
  expect(publishes).toBe(2);
});

test('version navigation keeps its scroll offset when switching snapshots', async ({
  page
}) => {
  await page.route('**/api/v1/skills/custom/versions', (route) =>
    route.fulfill({
      json: collection(
        Array.from({ length: 8 }, (_, index) => ({
          ...version(`custom-v${8 - index}`),
          files: null
        }))
      )
    })
  );
  await page
    .getByRole('button', { name: '查看 自建示例', exact: true })
    .click();
  const timeline = page.locator('.skill-version-timeline');
  const scroll = page.locator('.skill-timeline-scroll');
  await expect(timeline).toHaveAttribute('aria-busy', 'false');
  await page
    .getByRole('button', { name: '查看较早的版本', exact: true })
    .click();
  await expect
    .poll(() => scroll.evaluate((element) => element.scrollLeft))
    .toBe(280);
  await page.locator('.skill-timeline-node').nth(4).click();
  await expect(timeline).toHaveAttribute('aria-busy', 'false');
  await expect(page.locator('.skill-timeline-node').nth(4)).toHaveAttribute(
    'aria-current',
    'true'
  );
  expect(await scroll.evaluate((element) => element.scrollLeft)).toBe(280);
});
