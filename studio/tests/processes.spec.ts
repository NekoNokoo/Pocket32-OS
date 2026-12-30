import { expect, test } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const { launch } = useBridgeFixture();

test('opens the studio process list and filters the mock snapshot', async ({ page }) => {
  const bridge = await launch('process-list.json');
  try {
    await page.goto(bridge.origin + '/studio');
    await pair(page, bridge.studioCode);
    await page.getByRole('button', { name: 'Процессы' }).click();
    const dialog = page.getByRole('dialog', { name: 'Процессы' });
    await expect(dialog.getByRole('cell', { name: 'pocket-bridge.exe' })).toBeVisible();
    await expect(dialog.getByRole('cell', { name: 'demo-player.exe' })).toBeVisible();
    await dialog.getByLabel('Имя процесса').fill('PLAYER');
    await dialog.getByRole('button', { name: 'Найти' }).click();
    await expect(dialog.getByRole('cell', { name: 'pocket-bridge.exe' })).toHaveCount(0);
    await expect(dialog.getByRole('cell', { name: 'demo-player.exe' })).toBeVisible();
    await dialog.getByLabel('Имя процесса').fill('no-such-process');
    await dialog.getByRole('button', { name: 'Найти' }).click();
    await expect(dialog.getByRole('status')).toHaveText('Процессы не найдены');
    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
  } finally {
    await stop(bridge.proc);
  }
});
