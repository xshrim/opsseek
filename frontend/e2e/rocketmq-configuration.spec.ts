import { expect, test } from '@playwright/test';

test('RocketMQ connection fields form two rows on desktop and stack on narrow screens', async ({
  page
}) => {
  await page.route('**/rocketmq-configuration.html', (route) =>
    route.fulfill({
      contentType: 'text/html',
      body: '<main id="fixture"></main><script type="module" src="/opsseek/e2e/fixtures/rocketmq-configuration.ts"></script>'
    })
  );
  await page.goto('rocketmq-configuration.html');
  const nameServer = page.getByRole('textbox', { name: 'NameServer 地址' });
  await nameServer.fill('ns1:9876, ns2:9876');
  await expect(nameServer).toHaveValue('ns1:9876, ns2:9876');
  const fields = page.locator('.docker-form-grid > label');
  await expect(fields).toHaveCount(6);
  const layout = () =>
    fields.evaluateAll((nodes) =>
      nodes.map((node) => {
        const { x, y, width } = node.getBoundingClientRect();
        return { x, y, width };
      })
    );
  const [ns, broker, ...settings] = await layout();
  expect(ns.y).toBe(broker.y);
  expect(ns.width - settings[0].width * 3).toBeCloseTo(24, 0);
  expect(broker.width).toBeCloseTo(settings[0].width, 0);
  expect(settings[0].y).toBeGreaterThan(ns.y);
  expect(settings.every((field) => field.y === settings[0].y)).toBe(true);
  await page.setViewportSize({ width: 390, height: 844 });
  const narrow = await layout();
  expect(
    narrow.every(
      (field, index) =>
        field.x === narrow[0].x &&
        (index === 0 || field.y > narrow[index - 1].y)
    )
  ).toBe(true);
});
