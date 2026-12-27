import { expect, test, type Locator } from '@playwright/test';

for (const coverage of ['page', 'target']) {
  test(`dialog keeps its position and size after dragging (${coverage})`, async ({
    page
  }) => {
    await page.route('**/dialog.html', (route) =>
      route.fulfill({
        contentType: 'text/html',
        body: `<main id="fixture"></main><aside style="height:450px;width:800px;margin:70px auto"></aside>
        <script type="module" src="/opsseek/e2e/fixtures/dialog.ts"></script>`
      })
    );
    await page.goto('dialog.html#' + coverage);
    const dialog = page.getByRole('dialog');
    const bounds = async () => (await dialog.boundingBox())!;
    const drag = async (handle: Locator, dx: number, dy: number) => {
      const box = (await handle.boundingBox())!;
      const x = box.x + box.width / 2;
      const y = box.y + box.height / 2;
      await page.mouse.move(x, y);
      await page.mouse.down();
      await page.mouse.move(x + dx, y + dy, { steps: 5 });
      await page.mouse.up();
      // Include deferred layout passes that used to reset the dialog.
      await page.evaluate(
        () =>
          new Promise<void>((resolve) =>
            requestAnimationFrame(() => requestAnimationFrame(() => resolve()))
          )
      );
    };
    const content = dialog.locator('.modal-dialog-content');
    await content.evaluate(
      (el) => (el.innerHTML = '<div style="height:260px"></div>')
    );
    const initial = await bounds();
    await drag(dialog.locator('h2'), 50, 30);
    const moved = { ...initial, x: initial.x + 50, y: initial.y + 30 };
    expect(await bounds()).toEqual(moved);
    await drag(dialog.locator('.dialog-resize-handle-left'), 0, 65);
    expect(await bounds()).toEqual({ ...moved, height: moved.height + 65 });
    await drag(dialog.locator('.dialog-resize-handle-right'), 0, -90);
    const resized = { ...moved, height: moved.height - 25 };
    expect(await bounds()).toEqual(resized);
    await content.evaluate((el) => {
      (el.firstElementChild as HTMLElement).style.height = '1400px';
      el.scrollTop = 170;
    });
    await drag(dialog.locator('.modal-dialog-header'), -30, 0);
    expect(await bounds()).toEqual({ ...resized, x: resized.x - 30 });
    expect(await content.evaluate((el) => el.scrollTop)).toBe(170);
    await drag(dialog.locator('.dialog-resize-handle-left'), -30, 10);
    expect(await bounds()).toEqual({
      ...resized,
      x: resized.x - 60,
      width: resized.width + 30,
      height: resized.height + 10
    });
  });
}
