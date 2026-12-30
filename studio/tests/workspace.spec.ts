import { expect, test } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const { launch } = useBridgeFixture();
test('keeps widgets and screen in view and jumps to each editor section', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('ux.json');
  try {
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    await page.getByRole('button', { name: 'Устройства', exact: true }).waitFor();
    await page.evaluate(() => document.fonts.ready);
    for (const [width, height] of [[1366, 768], [1600, 1000]]) {
      await page.setViewportSize({ width, height });
      await page.emulateMedia({ colorScheme: 'dark' });
      await expect(page.getByRole('heading', { name: 'Добавить виджет' })).toBeInViewport();
      await expect(page.getByRole('region', { name: 'Экран X4 Pro' })).toBeInViewport({ ratio: 0.99 });
      if (process.env.CAPTURE) await page.screenshot({ path: '../out/studio-ux/after' + width + '.png' });
      for (const [link, heading] of [['ПК', 'Инструменты ПК'], ['Профили', 'Профили'], ['Слои', 'Слои'], ['Виджеты', 'Добавить виджет']]) {
        await page.getByRole('link', { name: link, exact: true }).click();
        await expect(page.getByRole('heading', { name: heading, exact: true })).toBeInViewport();
      }
    }
  } finally { await stop(proc); }
});
