import { readFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';

const imports = [
  ...readFileSync('src/main.ts', 'utf8').matchAll(/import '(\.\/[^']+\.css)'/g)
]
  .map((match) => `import '/opsseek/src/${match[1].slice(2)}';`)
  .join('\n');

for (const theme of ['light', 'dark']) {
  test(`resource updater and compact status alignment (${theme})`, async ({
    page
  }) => {
    await page.route('**/resource-details.html', (route) =>
      route.fulfill({
        contentType: 'text/html',
        body: `<html data-theme="${theme}"><body><main id="fixture"></main><script type="module">
        ${imports}
        import '/opsseek/e2e/fixtures/resource-details.ts';
      </script></body></html>`
      })
    );
    await page.goto('resource-details.html');
    const updates = page.locator('.resource-updated');
    await expect(updates).toHaveCount(16);
    for (const update of await updates.all()) {
      await expect(update.locator('strong')).toHaveText(
        '12月4日 10:30 · 最后更新者'
      );
      await expect(update.locator('strong')).toHaveAttribute(
        'data-tooltip',
        '12月4日 10:30 · 最后更新者'
      );
    }
    for (const kind of ['Docker', 'Kubernetes', 'Host', 'Prometheus']) {
      const detail = page.locator(`[data-kind="${kind}"]`);
      const status = detail.locator('.connection-test');
      const metrics = await status.evaluate((element) => {
        const column = element.parentElement!;
        const label = column.querySelector(
          ':scope > span:not(.connection-test)'
        )!;
        const values = [
          ...column.parentElement!.querySelectorAll(':scope > div > strong')
        ];
        const badge = element.querySelector('.connection-test-label')!;
        return {
          gap:
            element.getBoundingClientRect().top -
            label.getBoundingClientRect().bottom,
          offset: Math.min(
            ...values.map((value) =>
              Math.abs(
                element.getBoundingClientRect().top -
                  value.getBoundingClientRect().top
              )
            )
          ),
          font: getComputedStyle(badge).fontSize,
          color: getComputedStyle(badge).color
        };
      });
      expect(metrics.gap).toBeGreaterThanOrEqual(0);
      expect(metrics.gap).toBeLessThanOrEqual(6);
      expect(metrics.offset).toBeLessThanOrEqual(2);
      expect(metrics.font).toBe('11px');
      await expect(status).toHaveCSS('color', metrics.color);
    }
    await expect(page.locator('#list-status .connection-test')).toHaveCSS(
      'height',
      '42px'
    );
    await page.setViewportSize({ width: 600, height: 900 });
    expect(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth
      )
    ).toBe(true);
  });
}
