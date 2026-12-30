import { expect, test } from '@playwright/test';
import { stop, useBridgeFixture } from './bridgeFixture';

const { launch } = useBridgeFixture();

test('Studio clears a spent launch ticket, offers the shortcut and permits manual recovery', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('launcher.json');
  try {
    await page.goto(origin + '/studio#launch=' + 'a'.repeat(64));
    await expect(page).toHaveURL(origin + '/studio');
    await expect(page.getByRole('alert')).toContainText('ярлык Pocket32');
    await page.getByLabel('Код сопряжения').fill(studioCode);
    await page.getByRole('button', { name: 'Подключить' }).click();
    await expect(page.getByText('Bridge подключён')).toBeVisible();
  } finally {
    await stop(proc);
  }
});
