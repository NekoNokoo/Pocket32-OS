import { readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { expect, test } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

test.skip(process.platform !== 'win32', 'Uses the native Win32 icon extractor');
const { launch } = useBridgeFixture();

test('imports an approved application icon as a portable mono asset', async ({ page }) => {
  const windows = process.env.SystemRoot;
  if (!windows) throw new Error('SystemRoot is required on Windows');
  const { proc, origin, studioCode } = await launch('app-icon.json', '0', JSON.stringify({ actions: [{
    id: 'app.explorer', label: 'Проводник Windows', kind: 'application', path: join(windows, 'explorer.exe'),
  }] }));
  try {
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    await expect(page.getByLabel('Приложение для иконки')).toHaveValue('app.explorer');
    await page.getByRole('button', { name: 'Импорт иконки' }).click();
    await expect(page.locator('.asset-caption').getByText('Проводник Windows')).toBeVisible();

    const [download] = await Promise.all([
      page.waitForEvent('download'),
      page.getByRole('button', { name: 'Экспорт JSON' }).click(),
    ]);
    const json = await readFile(await download.path(), 'utf8');
    const [asset] = Object.values(JSON.parse(json).assets) as Array<{ name: string; width: number; height: number; bits: string }>;
    expect([asset.name, asset.width, asset.height]).toEqual(['Проводник Windows', 32, 32]);
    expect(Buffer.from(asset.bits, 'base64')).toHaveLength(128);
    expect(json).not.toContain('explorer.exe');

    await page.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(page.getByText('Опубликована ревизия 2')).toBeVisible();
  } finally {
    await stop(proc);
  }
});
