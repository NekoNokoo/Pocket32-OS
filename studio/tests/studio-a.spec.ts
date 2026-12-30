import { expect, test } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const { launch } = useBridgeFixture();

test('navigates page thumbnails and zooms without editing the profile', async ({page}) => {
  const { proc, origin, studioCode } = await launch('studio-workspace.json');
  try {
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    const pages = page.locator('.page-strip button');
    await expect(pages.first().locator('canvas')).toBeVisible({timeout:2000});
    const frame = page.locator('.studio-stage .device-frame');
    const before = (await frame.boundingBox())!.width;
    await page.getByLabel('Масштаб холста').selectOption('75');
    await expect.poll(async () => (await frame.boundingBox())!.width).toBeLessThan(before);
    await expect(page.locator('.publish')).toBeDisabled();
    await page.getByRole('button',{name:'Добавить страницу',exact:true}).click();
    await pages.first().click();
    await expect(pages.first()).toHaveAttribute('aria-pressed','true');
    await page.getByLabel('Масштаб холста').selectOption('100');
    await page.getByRole('region',{name:'Экран X4 Pro'}).getByRole('button',{name:'Процессор',exact:true}).click();
    await expect(page.getByLabel('Подпись виджета')).toBeVisible();
  } finally { await stop(proc); }
});
