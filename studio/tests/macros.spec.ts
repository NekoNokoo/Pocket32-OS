import { setTimeout as delay } from 'node:timers/promises';
import { expect, test } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const { launch } = useBridgeFixture();

test('edits, runs, cancels and assigns a locally saved macro', async ({ page }, testInfo) => {
  const bridge = await launch('studio-macros.json');
  try {
    await page.goto(bridge.origin + '/studio');
    await pair(page, bridge.studioCode);
    await page.getByRole('button', { name: 'Макросы', exact: true }).click();
    const panel = page.getByRole('dialog', { name: 'Макросы' });
    await panel.getByRole('button', { name: 'Новый макрос' }).click();
    await panel.getByLabel('Название макроса').fill('Мой запуск');
    await panel.getByRole('button', { name: 'Добавить действие' }).click();
    await panel.getByRole('button', { name: 'Добавить задержку' }).click();
    await panel.getByLabel('Задержка шага 2, мс').fill('5000');
    await panel.getByLabel('При ошибке').selectOption('continue');
    await panel.getByRole('button', { name: 'Сохранить', exact: true }).click();
    await expect(panel.getByText('Макрос сохранён')).toBeVisible();
    await panel.getByRole('button', { name: 'Тестовый запуск' }).click();
    await expect(panel.getByRole('progressbar', { name: 'Шаги макроса' })).toHaveAttribute('value', '1');
    // Keep the next launch outside Bridge's 200 ms interval, even on a fast test host.
    await delay(200);
    await panel.getByRole('button', { name: 'Остановить макрос' }).click();
    await expect(panel.getByText('Макрос отменён', { exact: true })).toBeVisible();

    await panel.getByRole('button', { name: 'Переместить шаг 2 вверх' }).click();
    await panel.getByLabel('Задержка шага 1, мс').fill('50');
    await panel.getByRole('button', { name: 'Сохранить', exact: true }).click();
    await expect(panel.getByText('Макрос сохранён')).toBeVisible();
    await panel.getByRole('button', { name: 'Тестовый запуск' }).click();
    await expect(panel.getByText('Макрос выполнен', { exact: true })).toBeVisible();
    await page.screenshot({ path: testInfo.outputPath('macro-editor.png') });

    await panel.getByRole('button', { name: 'Закрыть' }).click();
    await page.getByRole('region', { name: 'Экран X4 Pro' }).getByRole('button', { name: 'Проверить отклик' }).click();
    await page.getByRole('combobox', { name: 'Действие', exact: true }).selectOption({ label: 'Мой запуск' });
    await page.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(page.getByText('Опубликована ревизия 2')).toBeVisible();
    await page.getByRole('button', { name: 'Предпросмотр', exact: true }).click();
    await page.getByRole('region', { name: 'Экран X4 Pro' }).getByRole('button', { name: 'Проверить отклик' }).click();
    await page.getByRole('group', { name: 'Подтверждение запуска' }).getByRole('button', { name: 'Запустить' }).click();
    await expect(page.getByText('Макрос выполнен', { exact: true })).toBeVisible();
    await page.reload();
    await page.getByRole('button', { name: 'Макросы', exact: true }).click();
    await panel.getByLabel('Сохранённые макросы').selectOption({ label: 'Мой запуск' });
    await expect(panel.getByLabel('Задержка шага 1, мс')).toHaveValue('50');
    await expect(panel.getByLabel('При ошибке')).toHaveValue('continue');
  } finally {
    await stop(bridge.proc);
  }
});
