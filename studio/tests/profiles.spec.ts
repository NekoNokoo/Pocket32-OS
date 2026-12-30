import { expect, test } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const fixture = useBridgeFixture();

test('saves and reactivates multiple profiles and imports a portable copy', async ({ browser }) => {
  const { proc, origin, studioCode, deviceCode } = await fixture.launch('library.json');
  try {
    const studio = await browser.newPage();
    await studio.goto(origin + '/studio');
    await pair(studio, studioCode);

    const simulator = await browser.newPage();
    await simulator.goto(origin + '/simulator');
    await pair(simulator, deviceCode);
    const original = simulator.getByText('Рабочий профиль', { exact: true });
    await expect(original).toBeVisible();

    await studio.getByRole('button', { name: 'Копировать профиль' }).click();
    await studio.getByLabel('Название профиля').fill('Рабочий пульт');
    await studio.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(simulator.getByText('Рабочий пульт', { exact: true })).toBeVisible();

    const selection = studio.getByLabel('Сохранённый профиль');
    await selection.selectOption({ label: 'Рабочий профиль' });
    await studio.getByRole('button', { name: 'Активировать', exact: true }).click();
    await expect(original).toBeVisible();

    const [download] = await Promise.all([
      studio.waitForEvent('download'),
      studio.getByRole('button', { name: 'Экспорт JSON' }).click(),
    ]);
    await studio.getByLabel('Импорт JSON').setInputFiles(await download.path());
    await expect(studio.getByText('Импортирован черновик')).toBeVisible();
    await studio.getByLabel('Название профиля').fill('Импортированная копия');
    await studio.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(simulator.getByText('Импортированная копия', { exact: true })).toBeVisible();

    await selection.selectOption({ label: 'Рабочий пульт' });
    await studio.getByRole('button', { name: 'Удалить из библиотеки' }).click();
    await studio.getByRole('button', { name: 'Подтвердить удаление' }).click();
    await expect(selection.locator('option', { hasText: 'Рабочий пульт' })).toHaveCount(0);
    await expect(simulator.getByText('Импортированная копия', { exact: true })).toBeVisible();

    await studio.getByRole('button', { name: 'Новый профиль' }).click({ timeout: 1800 });
    await expect(studio.getByText('Страница пуста')).toBeVisible();
    await studio.getByRole('button', { name: 'Отменить', exact: true }).click();
    await expect(studio.getByLabel('Название профиля')).toHaveValue('Импортированная копия');
  } finally {
    await stop(proc);
  }
});
