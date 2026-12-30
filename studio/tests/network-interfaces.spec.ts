import { expect, test } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const { launch } = useBridgeFixture();

test('shows IPv4, IPv6 and interfaces without an address in local Studio', async ({ page }) => {
  const bridge = await launch('network-interfaces.json');
  try {
    await page.goto(bridge.origin + '/studio');
    await pair(page, bridge.studioCode);
    await page.getByRole('button', { name: 'Сетевые интерфейсы' }).click();
    const dialog = page.getByRole('dialog', { name: 'Сетевые интерфейсы' });
    await expect(dialog.getByText('Mock Mode · демонстрационные интерфейсы')).toBeVisible();
    await expect(dialog.getByRole('cell', { name: '192.0.2.10/24' })).toBeVisible();
    await expect(dialog.getByRole('cell', { name: '2001:db8::10/64' })).toBeVisible();
    const wireless = dialog.getByRole('row').filter({ hasText: 'Демо Wi-Fi' });
    await expect(wireless.getByRole('cell', { name: 'Отключён' })).toBeVisible();
    await expect(wireless.getByRole('cell', { name: '—', exact: true })).toBeVisible();
    await dialog.getByLabel('Имя интерфейса').fill('ETHERNET');
    await dialog.getByRole('button', { name: 'Найти' }).click();
    await expect(wireless).toHaveCount(0);
    await expect(dialog.getByRole('cell', { name: '2001:db8::10/64' })).toBeVisible();
    await dialog.getByRole('button', { name: 'Обновить' }).click();
    await expect(dialog.getByRole('cell', { name: '192.0.2.10/24' })).toBeVisible();
    await dialog.getByRole('button', { name: 'Закрыть' }).focus();
    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
  } finally {
    await stop(bridge.proc);
  }
});
