import { expect, test } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const { launch } = useBridgeFixture();

test('creates a chord without modifiers and assigns it to both kinds of buttons', async ({ page }) => {
  const bridge = await launch('studio-shortcuts.json');
  try {
    await page.goto(bridge.origin + '/studio');
    await pair(page, bridge.studioCode);
    await page.getByRole('button', { name: 'Сочетания клавиш' }).click();
    const panel = page.getByRole('dialog', { name: 'Сочетания клавиш' });
    await panel.getByRole('button', { name: 'Новое сочетание' }).click();
    await panel.getByLabel('Название сочетания').fill('Стрелки');
    const keys = panel.getByRole('combobox', { name: 'Добавить клавишу' });
    await keys.selectOption('ArrowLeft');
    await keys.selectOption('ArrowRight');
    await expect(panel.getByLabel('Разрешить запуск с X4 Pro по LAN')).not.toBeChecked();
    await panel.getByLabel('Разрешить запуск с X4 Pro по LAN').check();
    await panel.getByRole('button', { name: 'Сохранить' }).click();
    await expect(panel.getByText('Сочетание сохранено')).toBeVisible();
    await panel.getByRole('button', { name: 'Закрыть' }).click();

    const png = await page.evaluate(() => {
      const canvas = document.createElement('canvas');
      canvas.width = 4;
      canvas.height = 2;
      const context = canvas.getContext('2d')!;
      context.fillStyle = '#fff';
      context.fillRect(0, 0, 4, 2);
      context.fillStyle = '#000';
      context.fillRect(0, 0, 2, 2);
      return canvas.toDataURL('image/png').split(',')[1];
    });
    await page.getByLabel('Импорт изображения').setInputFiles({
      name: 'Иконка стрелок.png', mimeType: 'image/png', buffer: Buffer.from(png, 'base64'),
    });
    const screen = page.getByRole('region', { name: 'Экран X4 Pro' });
    await screen.getByRole('button', { name: 'Проверить отклик' }).click();
    await page.getByRole('combobox', { name: 'Иконка действия' }).selectOption({ label: 'Иконка стрелок' });
    await page.getByLabel('Подпись виджета').fill('');
    await expect(page.getByRole('button', { name: 'Удалить ресурс Иконка стрелок' })).toBeDisabled();
    await page.getByRole('combobox', { name: 'Действие', exact: true }).selectOption({ label: 'Стрелки' });
    await page.getByRole('combobox', { name: 'Назначение' }).selectOption({ label: 'Стрелки' });
    await page.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(page.getByText('Опубликована ревизия 2')).toBeVisible();
    await page.getByRole('button', { name: 'Предпросмотр', exact: true }).click();
    await expect.poll(() => screen.locator('canvas').evaluate(node => {
      const context = (node as HTMLCanvasElement).getContext('2d')!;
      return [context.getImageData(232, 535, 1, 1).data[0], context.getImageData(248, 535, 1, 1).data[0]];
    })).toEqual([255, 0]);
    await screen.getByRole('button', { name: 'Иконка стрелок' }).click();
    await page.getByRole('button', { name: 'Запустить', exact: true }).click();
    await expect(page.getByText('Сочетание принято в Mock Mode')).toBeVisible();

    await page.reload();
    await page.getByRole('button', { name: 'Сочетания клавиш' }).click();
    await panel.getByRole('combobox', { name: 'Сохранённые сочетания' }).selectOption({ label: 'Стрелки' });
    await expect(panel.getByRole('button', { name: 'Убрать ←' })).toBeVisible();
    await expect(panel.getByRole('button', { name: 'Убрать →' })).toBeVisible();
    await expect(panel.getByLabel('Разрешить запуск с X4 Pro по LAN')).toBeChecked();
  } finally {
    await stop(bridge.proc);
  }
});
