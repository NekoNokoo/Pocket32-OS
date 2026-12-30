import { expect, test } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const { launch } = useBridgeFixture();

test('lists installed applications and filters by name in local Studio', async ({ page }) => {
  const bridge = await launch('installed-applications.json');
  try {
    await page.goto(bridge.origin + '/studio');
    await pair(page, bridge.studioCode);
    await page.getByRole('button', { name: 'Установленные приложения' }).click();
    const dialog = page.getByRole('dialog', { name: 'Установленные приложения' });
    await expect(dialog.getByText('Mock Mode · демонстрационные приложения')).toBeVisible();
    await expect(dialog.getByRole('cell', { name: 'Demo Player' })).toBeVisible();
    await expect(dialog.getByRole('cell', { name: 'MSIX / AppX' })).toBeVisible();
    const search = dialog.getByLabel('Название приложения');
    await search.fill('PLAYER');
    await dialog.getByRole('button', { name: 'Найти' }).click();
    await expect(dialog.getByRole('cell', { name: 'Demo Notes' })).toHaveCount(0);
    await expect(dialog.getByRole('cell', { name: 'Demo Player' })).toBeVisible();
    await dialog.getByRole('button', { name: 'Обновить' }).click();
    await expect(dialog.getByRole('cell', { name: 'Demo Player' })).toBeVisible();
    await search.fill('no-such-application');
    await search.press('Enter');
    await expect(dialog.getByRole('status')).toHaveText('Приложения не найдены');
    await dialog.getByRole('button', { name: 'Закрыть' }).focus();
    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
  } finally {
    await stop(bridge.proc);
  }
});
