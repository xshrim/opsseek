import { readFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';

const imports = [
  ...readFileSync('src/main.ts', 'utf8').matchAll(/import '(\.\/[^']+\.css)'/g)
]
  .map((match) => `import '/opsseek/src/${match[1].slice(2)}';`)
  .join('\n');

for (const theme of ['light', 'dark']) {
  test(`code remains editable and highlighted after language selection in ${theme} theme`, async ({
    page
  }) => {
    await page.route('**/markdown-editor.html', (route) =>
      route.fulfill({
        contentType: 'text/html',
        body: `<html data-theme="${theme}"><body><main id="fixture"></main><script type="module">${imports}import '/opsseek/e2e/fixtures/markdown-editor.ts';</script></body></html>`
      })
    );
    await page.goto('markdown-editor.html');
    await page.getByRole('button', { name: '切换至所见即所得' }).click();
    const codes = page.locator(
      '.vditor-wysiwyg [data-type="code-block"] pre code'
    );
    await expect(codes).toHaveCount(2);
    const code = codes.first();
    const originalSize = await code.boundingBox();
    await code.click();
    await page.getByLabel('当前代码块语言').selectOption('go');
    await expect(code).toHaveClass(/language-go/);
    expect(await code.boundingBox()).toEqual(originalSize);
    await code.click();
    await page.keyboard.press('End');
    await page.evaluate(() => {
      const probe = { frames: 0, unhighlightedFrames: 0, active: true };
      (
        window as unknown as { codeHighlightProbe: typeof probe }
      ).codeHighlightProbe = probe;
      const sample = () => {
        if (!probe.active) return;
        const code = document.querySelector('.vditor-wysiwyg code.language-go');
        const highlights = CSS.highlights.get('opsk-code-string');
        const highlighted =
          highlights &&
          Array.from(highlights).some(
            (range) =>
              code?.contains(range.startContainer) &&
              range.toString() === '"fmt"'
          );
        probe.frames++;
        if (!highlighted) probe.unhighlightedFrames++;
        requestAnimationFrame(sample);
      };
      requestAnimationFrame(sample);
    });
    await page.keyboard.press('Enter');
    await page.keyboard.type('fmt.Println("hello")', { delay: 25 });
    const probe = await page.evaluate(() => {
      const probe = (
        window as unknown as {
          codeHighlightProbe: {
            frames: number;
            unhighlightedFrames: number;
            active: boolean;
          };
        }
      ).codeHighlightProbe;
      probe.active = false;
      return probe;
    });
    expect(probe.frames).toBeGreaterThan(10);
    expect(probe.unhighlightedFrames).toBe(0);
    const picker = page.getByLabel('当前代码块语言');
    await expect(picker).toBeVisible();
    const pickerBox = (await picker.boundingBox())!;
    const codeBox = (await code.boundingBox())!;
    expect(pickerBox.y).toBeGreaterThanOrEqual(codeBox.y - 6);
    expect(pickerBox.x).toBeGreaterThan(codeBox.x + codeBox.width / 2);
    await expect(code).toContainText('import "fmt"');
    await expect(code).toContainText('fmt.Println("hello")');
    await expect(code.locator('span')).toHaveCount(0);
    await expect
      .poll(() =>
        page.evaluate(() => {
          const highlight = CSS.highlights.get('opsk-code-string');
          return highlight
            ? Array.from(highlight, (range) => range.toString()).join('|')
            : '';
        })
      )
      .toContain('"hello"');
    await expect
      .poll(() =>
        page.evaluate(() => {
          const highlight = CSS.highlights.get('opsk-code-string');
          return highlight
            ? Array.from(highlight, (range) => range.toString()).join('|')
            : '';
        })
      )
      .toContain('"keep"');
    for (const currentTheme of ['light', 'dark']) {
      await page.evaluate((nextTheme) => {
        document.documentElement.dataset.theme = nextTheme;
      }, currentTheme);
      expect(
        await code.evaluate(
          (element) =>
            getComputedStyle(element, '::highlight(opsk-code-string)').color
        )
      ).toBe(
        currentTheme === 'dark' ? 'rgb(126, 231, 135)' : 'rgb(10, 107, 47)'
      );
    }
    await page.getByRole('button', { name: '切换至 Markdown 源码' }).click();
    expect(await page.evaluate(() => CSS.highlights.size)).toBe(0);
    const source = await page
      .locator('.markdown-editor-source textarea')
      .inputValue();
    expect(source).toContain('```go\nimport "fmt"\nfmt.Println("hello")');
    expect(source).toContain('```python\nprint("keep")');
    expect(source).not.toMatch(/<\/?(?:br|span|div)\b/i);
    await page.getByRole('button', { name: '切换至所见即所得' }).click();
    await expect(codes.first()).toContainText('fmt.Println("hello")');
    await expect
      .poll(() =>
        page.evaluate(() => CSS.highlights.get('opsk-code-string')?.size ?? 0)
      )
      .toBeGreaterThan(0);
  });
}
