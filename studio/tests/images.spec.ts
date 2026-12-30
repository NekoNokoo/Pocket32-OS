import { readFile } from 'node:fs/promises';
import { expect, test, type Page } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const fixture = useBridgeFixture();

async function twoTonePNG(page: Page) {
  const base64 = await page.evaluate(() => {
    const canvas = document.createElement('canvas');
    canvas.width = 96;
    canvas.height = 48;
    const ctx = canvas.getContext('2d')!;
    ctx.fillStyle = '#000';
    ctx.fillRect(0, 0, 48, 48);
    return canvas.toDataURL('image/png').split(',')[1];
  });
  return Buffer.from(base64, 'base64');
}

test('imports and publishes monochrome pixels and preserves them in exported JSON', async ({ browser }) => {
  const { proc, origin, studioCode, deviceCode } = await fixture.launch('images.json');
  try {
    const studio = await browser.newPage();
    await studio.goto(origin + '/studio');
    await pair(studio, studioCode);
    await studio.getByRole('button', { name: 'Добавить страницу' }).click();
    await studio.getByLabel('Название страницы').fill('Графика');
    await studio.getByLabel('Импорт изображения').setInputFiles({
      name: 'Контраст.png', mimeType: 'image/png', buffer: await twoTonePNG(studio),
    }, { timeout: 2500 });
    await expect(studio.getByText('Контраст', { exact: true })).toBeVisible();
    await studio.getByRole('button', { name: 'Изображение', exact: true }).click();
    await studio.getByLabel('Ширина').fill('192');
    await studio.getByLabel('Высота').fill('96');
    await studio.getByLabel('X', { exact: true }).fill('32');
    await studio.getByLabel('Y', { exact: true }).fill('100');
    await expect(studio.getByRole('button', { name: 'Удалить ресурс Контраст' })).toBeDisabled();
    await studio.getByLabel('Нажатие').selectOption('home.short');
    await studio.getByLabel('Назначение').selectOption({ label: 'Графика' });
    await studio.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(studio.getByText('Опубликована ревизия 2')).toBeVisible();

    const simulator = await browser.newPage();
    await simulator.goto(origin + '/simulator');
    await pair(simulator, deviceCode);
    const screen = simulator.getByRole('region', { name: 'Экран X4 Pro' });
    const canvas = screen.locator('canvas');
    const readColors = () => canvas.evaluate(node => {
      const ctx = (node as HTMLCanvasElement).getContext('2d')!;
      return [ctx.getImageData(60, 120, 1, 1).data[0], ctx.getImageData(192, 120, 1, 1).data[0]];
    });
    await expect(canvas).toHaveAttribute('data-refresh', /full|partial/);
    await simulator.getByRole('button', { name: 'Home', exact: true }).press('Space');
    await expect(screen.getByText('Графика', { exact: true })).toBeVisible();
    await expect.poll(readColors).toEqual([0, 255]);

    const [download] = await Promise.all([
      studio.waitForEvent('download'),
      studio.getByRole('button', { name: 'Экспорт JSON' }).click(),
    ]);
    const file = await download.path();
    const saved = JSON.parse(await readFile(file, 'utf8'));
    const asset = Object.values(saved.assets)[0] as { name: string; width: number; height: number; bits: string };
    expect({ name: asset.name, width: asset.width, height: asset.height }).toEqual({ name: 'Контраст', width: 96, height: 48 });
    expect([...Buffer.from(asset.bits, 'base64').subarray(0, 12)]).toEqual([
      255, 255, 255, 255, 255, 255, 0, 0, 0, 0, 0, 0,
    ]);
    await studio.getByLabel('Импорт JSON').setInputFiles(file);
    await expect(studio.getByText('Импортирован черновик')).toBeVisible();
    await studio.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(studio.getByText('Опубликована ревизия 3')).toBeVisible();
    await expect.poll(readColors).toEqual([0, 255]);
  } finally {
    await stop(proc);
  }
});

test('rejects oversized image declarations and accepts a supported JPEG', async ({ page }) => {
  const { proc, origin, studioCode } = await fixture.launch('invalid-image.json');
  try {
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    const oversized = await twoTonePNG(page);
    oversized.writeUInt32BE(16000, 16);
    await page.getByLabel('Импорт изображения').setInputFiles({
      name: 'Большой.png', mimeType: 'image/png', buffer: oversized,
    }, { timeout: 2500 });
    await expect(page.getByRole('alert').filter({ hasText: 'Изображение слишком большое' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Отправить на ридер', exact: true })).toBeDisabled();
    const jpeg = await page.evaluate(() => {
      const canvas = document.createElement('canvas');
      canvas.width = 17;
      canvas.height = 11;
      const ctx = canvas.getContext('2d')!;
      ctx.fillStyle = 'white';
      ctx.fillRect(0, 0, 17, 11);
      ctx.fillStyle = 'black';
      ctx.fillRect(0, 0, 8, 11);
      return canvas.toDataURL('image/jpeg').split(',')[1];
    });
    await page.getByLabel('Импорт изображения').setInputFiles({
      name: 'Нечётная ширина.jpg', mimeType: 'image/jpeg', buffer: Buffer.from(jpeg, 'base64'),
    });
    await expect(page.getByText('Нечётная ширина', { exact: true })).toBeVisible();
    await page.getByRole('button', { name: 'Изображение', exact: true }).click();
    await page.getByLabel('Импорт изображения').setInputFiles({
      name: 'Цвета.png', mimeType: 'image/png', buffer: await twoTonePNG(page),
    });
    await expect(page.getByText('Цвета', { exact: true })).toBeVisible();
    const asset = page.getByLabel('Изображение из профиля');
    const label = page.getByLabel('Подпись виджета');
    await asset.selectOption({ label: 'Цвета · 96 × 48' });
    await expect(label).toHaveValue('Цвета', { timeout: 2000 });
    await label.fill('Моя подпись');
    await asset.selectOption({ label: 'Нечётная ширина · 17 × 11' });
    await expect(label).toHaveValue('Моя подпись');
    await page.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(page.getByText('Опубликована ревизия 2')).toBeVisible();
  } finally {
    await stop(proc);
  }
});
