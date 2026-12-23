import { readFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';

const imports = [
  ...readFileSync('src/main.ts', 'utf8').matchAll(/import '(\.\/[^']+\.css)'/g)
]
  .map((match) => `import '/opsseek/src/${match[1].slice(2)}';`)
  .join('\n');

for (const mode of ['create', 'edit']) {
  test(`skill import and scope controls have identical sizes in ${mode} mode`, async ({
    page
  }) => {
    await page.route('**/skill-workspace.html*', (route) =>
      route.fulfill({
        contentType: 'text/html',
        body: `<html><body><main id="fixture"></main><script type="module">${imports}import '/opsseek/e2e/fixtures/skill-workspace.ts';</script></body></html>`
      })
    );
    await page.route('**/api/v1/**', (route) =>
      route.fulfill({
        json: { items: [], total: 0, has_more: false, next: null }
      })
    );
    await page.goto(`skill-workspace.html?${mode}`);
    const scope = page.locator(
      '.skill-metadata-scope .dropdown-select-trigger'
    );
    const upload = page.locator('.skill-workspace-import .bundle-file-control');
    await expect(scope).toBeVisible();
    await expect(upload).toBeVisible();
    await expect(page.locator('[data-file-tab="examples"]')).toBeVisible();
    const dialog = page.locator('.dialog.modal-dialog.skill-workspace-dialog');
    const fullscreen = page.getByRole('button', { name: '全页面编辑' });
    await fullscreen.click();
    await expect(dialog).toHaveClass(/skill-editor-fullscreen/);
    const viewport = page.viewportSize()!;
    await expect
      .poll(async () => (await dialog.boundingBox())!.width)
      .toBeCloseTo(viewport.width - 24, 0);
    await expect
      .poll(async () => (await dialog.boundingBox())!.height)
      .toBeCloseTo(viewport.height - 24, 0);
    await page.getByRole('button', { name: '退出全页面编辑' }).click();
    await expect(dialog).not.toHaveClass(/skill-editor-fullscreen/);
    await page.locator('[data-file-tab="references"]').click();
    const fileActions = page.locator('.skill-create-file-menu-actions');
    await expect(
      fileActions.getByRole('button', { name: '新增文件' })
    ).toBeVisible();
    await expect(fileActions.getByText('|', { exact: true })).toBeVisible();
    await expect(
      fileActions.getByText('上传文件', { exact: true })
    ).toBeVisible();
    await expect(fileActions.locator('.bundle-file-control')).toHaveCount(0);
    for (const width of [1280, 900]) {
      await page.setViewportSize({ width, height: 900 });
      for (const theme of ['light', 'dark']) {
        await page.evaluate(
          (theme) => (document.documentElement.dataset.theme = theme),
          theme
        );
        const scopeBox = (await scope.boundingBox())!;
        const uploadBox = (await upload.boundingBox())!;
        expect(uploadBox.width).toBe(scopeBox.width);
        expect(uploadBox.height).toBe(scopeBox.height);
        expect(uploadBox.x + uploadBox.width).toBeCloseTo(
          scopeBox.x + scopeBox.width,
          0
        );
        if (width === 1280) {
          const search = (await page
            .locator('.skill-tool-search')
            .boundingBox())!;
          const editor = (await page
            .locator('.markdown-editor .editor-surface')
            .boundingBox())!;
          expect(search.y).toBeCloseTo(editor.y, 0);
        }
      }
    }
    await fileActions.getByRole('button', { name: '新增文件' }).click();
    await expect(
      page.locator('input[aria-label="新建技能文件路径"]')
    ).toHaveValue('references/new.md');
    const pathInput = page.locator('input[aria-label="新建技能文件路径"]');
    const createFileButton = page.getByRole('button', { name: '保存' });
    const pathBox = (await pathInput.boundingBox())!;
    const createButtonBox = (await createFileButton.boundingBox())!;
    expect(createButtonBox.y + createButtonBox.height / 2).toBeCloseTo(
      pathBox.y + pathBox.height / 2,
      0
    );
    const filePanel = page.locator(
      '.skill-create-editor .skill-create-panel-body'
    );
    const fileEditor = page.locator('.markdown-editor .editor-surface').last();
    const panelBox = (await filePanel.boundingBox())!;
    const editorBox = (await fileEditor.boundingBox())!;
    expect(editorBox.y + editorBox.height).toBeCloseTo(
      panelBox.y + panelBox.height - 8,
      0
    );
    await expect(createFileButton).toBeDisabled();
    await expect(
      page.getByRole('button', { name: '删除 references/new.md' })
    ).toBeVisible();
    await page
      .locator('textarea[aria-label="编辑 references/new.md"]')
      .fill('示例内容');
    await expect(createFileButton).toBeEnabled();
    await createFileButton.click();
    await expect(createFileButton).toBeDisabled();
    await page.locator('[data-file-tab="references"]').click();
    const fileMenu = page.locator('.skill-create-file-menu');
    const fileRow = fileMenu.locator('.skill-create-file-menu-file');
    expect((await fileMenu.boundingBox())!.width).toBeLessThan(208);
    await expect(fileRow.locator('.skill-create-file-status')).toHaveCSS(
      'position',
      'absolute'
    );
    await expect(fileRow.locator('.delete-action')).toHaveCSS(
      'position',
      'absolute'
    );
    await fileActions.locator('input[type="file"]').setInputFiles({
      name: 'check.bin',
      mimeType: 'application/octet-stream',
      buffer: Buffer.from([1, 2, 3])
    });
    await expect(
      page.locator('input[aria-label="新建技能文件路径"]')
    ).toHaveValue('references/check.bin');
    await expect(page.getByText('application/octet-stream')).toBeVisible();
    await page.locator('[data-file-tab="assets"]').click();
    await fileActions.locator('input[type="file"]').setInputFiles({
      name: 'pixel.png',
      mimeType: 'image/png',
      buffer: Buffer.from(
        'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVQIHWP4z8DwHwAFgAI/ScLq7wAAAABJRU5ErkJggg==',
        'base64'
      )
    });
    const imagePreview = page.locator('.skill-create-image-preview img');
    await expect(imagePreview).toBeVisible();
    const imageBox = (await page
      .locator('.skill-create-image-preview')
      .boundingBox())!;
    const updatedPanelBox = (await filePanel.boundingBox())!;
    expect(imageBox.y).toBeCloseTo(updatedPanelBox.y + 8, 0);
    expect(imageBox.y + imageBox.height).toBeCloseTo(
      updatedPanelBox.y + updatedPanelBox.height - 8,
      0
    );
  });
}
