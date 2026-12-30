import { readFile } from 'node:fs/promises';
import { expect, test } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const { launch } = useBridgeFixture();

test('moves a group as one gesture without stretching it at the screen boundary', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('group-test.json');
  try {
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    await page.getByRole('button', { name: 'Добавить страницу' }).click();
    const add = page.getByRole('button', { name: 'Текст', exact: true });
    const x = page.getByLabel('X', { exact: true });
    const y = page.getByLabel('Y', { exact: true });
    await add.click();
    await page.getByLabel('Подпись виджета').fill('Первый слой');
    await page.getByLabel('Ширина').fill('96');
    await y.fill('96');
    await add.click();
    await page.getByLabel('Подпись виджета').fill('Второй слой');
    await page.getByLabel('Ширина').fill('96');
    await x.fill('160');
    await y.fill('160');

    const first = page.getByRole('checkbox', { name: 'Выбрать слой Первый слой' });
    const second = page.getByRole('checkbox', { name: 'Выбрать слой Второй слой' });
    await first.check({ timeout: 2400 });
    await second.check();
    await page.getByRole('button', { name: 'Сгруппировать' }).click();

    const screen = page.getByRole('region', { name: 'Экран X4 Pro' });
    const tile = screen.getByRole('button', { name: 'Первый слой' });
    await tile.scrollIntoViewIfNeeded();
    const viewport = (await screen.boundingBox())!;
    const widget = (await tile.boundingBox())!;
    const startX = widget.x + widget.width / 2;
    const startY = widget.y + widget.height / 2;
    await page.mouse.move(startX, startY);
    await page.mouse.down();
    await page.mouse.move(startX + 400 * viewport.width / 480, startY + 32 * viewport.height / 800, { steps: 10 });
    await page.mouse.up();

    await expect(x).toHaveValue('256');
    await expect(y).toHaveValue('128');
    const rows = page.getByRole('group', { name: 'Слои страницы' });
    await rows.getByRole('button', { name: 'Второй слой' }).click();
    await expect(x).toHaveValue('384');
    await expect(y).toHaveValue('192');

    await page.getByRole('button', { name: 'Отменить', exact: true }).click();
    await expect(x).toHaveValue('160');
    await expect(y).toHaveValue('160');
    await page.getByRole('button', { name: 'Повторить', exact: true }).click();
    await expect(x).toHaveValue('384');

    const [download] = await Promise.all([
      page.waitForEvent('download'),
      page.getByRole('button', { name: 'Экспорт JSON' }).click(),
    ]);
    const exported = JSON.parse(await readFile(await download.path(), 'utf8'));
    const saved = exported.pages.at(-1).widgets;
    expect(saved.map((widget: { x: number; y: number }) => [widget.x, widget.y])).toEqual([[256, 128], [384, 192]]);
    expect(saved[0].group).toBeTruthy();
    expect(saved[1].group).toBe(saved[0].group);

    await page.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(page.getByText('Опубликована ревизия 2')).toBeVisible();
    await page.getByLabel('Импорт JSON').setInputFiles(await download.path());
    await expect(page.getByText('Импортирован черновик')).toBeVisible();
    await page.getByRole('button', { name: 'Страница 3', exact: true }).click();
    await rows.getByRole('button', { name: 'Первый слой' }).click();
    await page.getByRole('button', { name: 'Разгруппировать' }).click();
    await expect(page.getByRole('button', { name: 'Разгруппировать' })).toHaveCount(0);
  } finally {
    await stop(proc);
  }
});
