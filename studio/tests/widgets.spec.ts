import { expect, test } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

test.use({ timezoneId: 'UTC' });
const { launch } = useBridgeFixture();

test('publishes new widgets and updates the clock and bridge status in the simulator', async ({ browser }) => {
  const { proc, origin, studioCode, deviceCode } = await launch('new-widgets.json');
  try {
    const studio = await browser.newPage({ timezoneId: 'UTC' });
    await studio.goto(origin + '/studio');
    await pair(studio, studioCode);
    await studio.getByRole('button', { name: 'Добавить страницу' }).click();
    await studio.getByLabel('Название страницы').fill('Показатели');
    const add = (name: string) => studio.getByRole('button', { name, exact: true }).click({ timeout: 2500 });
    const y = studio.getByLabel('Y', { exact: true });

    await add('Часы');
    await y.fill('112');
    await add('Круговой показатель');
    await studio.getByLabel('Подпись виджета').fill('CPU 0,1');
    await studio.getByLabel('Источник данных').selectOption('cpu.logical.0.1.percent', { timeout: 3000 });
    await y.fill('224');
    await add('Индикатор связи');
    await studio.getByLabel('Подпись виджета').fill('Канал');
    await y.fill('368');
    await add('Разделитель');
    await studio.getByLabel('Высота').fill('40');
    await y.fill('490');
    await add('Показатель');
    await studio.getByLabel('Подпись виджета').fill('Всего RAM');
    await studio.getByLabel('Источник данных').selectOption('ram.total.gib', { timeout: 3000 });
    await y.fill('545');
    await add('Показатель');
    await studio.getByLabel('Подпись виджета').fill('Место на диске');
    await studio.getByLabel('Источник данных').selectOption('disk.system.free.gib', { timeout: 3000 });
    await y.fill('640');
    await add('Показатель');
    await studio.getByLabel('Подпись виджета').fill('Чтение диска');
    await studio.getByLabel('Источник данных').selectOption('disk.system.read.mibps', { timeout: 3000 });
    await studio.getByLabel('X', { exact: true }).fill('244');
    await y.fill('640');
    await add('Показатель');
    await studio.getByLabel('Подпись виджета').fill('Сеть ПК');
    await studio.getByLabel('Источник данных').selectOption('network.link', { timeout: 3000 });
    await studio.getByLabel('X', { exact: true }).fill('244');
    await y.fill('545');

    await add('Показатель');
    await studio.getByLabel('Подпись виджета').fill('Время работы');
    await studio.getByLabel('Источник данных').selectOption('system.uptime.min', { timeout: 3000 });
    await studio.getByLabel('X', { exact: true }).fill('244');
    await y.fill('368');

    await add('Показатель');
    await studio.getByLabel('Подпись виджета').fill('Частота');
    await studio.getByLabel('Источник данных').selectOption('cpu.frequency.mhz');
    await studio.getByLabel('X', { exact: true }).fill('244');
    await y.fill('112');

    await add('Показатель');
    await studio.getByLabel('Подпись виджета').fill('Hot Spot');
    await studio.getByLabel('Источник данных').selectOption('gpu.radeon.hotspot.celsius');
    await y.fill('155');

    await add('Показатель');
    await studio.getByLabel('Подпись виджета').fill('Накопитель');
    await studio.getByLabel('Источник данных').selectOption('disk.system.temperature.celsius');
    await studio.getByLabel('Высота').fill('40');
    await y.fill('708');

    await studio.getByLabel('Нажатие').selectOption('home.short');
    await studio.getByLabel('Назначение').selectOption({ label: 'Показатели' });
    await studio.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(studio.getByText('Опубликована ревизия 2')).toBeVisible();

    const simulator = await browser.newPage({ timezoneId: 'UTC' });
    await simulator.clock.install({ time: new Date('2026-11-29T12:34:48Z') });
    await simulator.goto(origin + '/simulator');
    await pair(simulator, deviceCode);
    await simulator.getByRole('button', { name: 'Home', exact: true }).press('Space');
    const display = simulator.getByRole('region', { name: 'Экран X4 Pro' });
    await expect(display.getByText('Часы: 12:34', { exact: true })).toBeVisible();
    await expect(display.getByText('CPU 0,1: 57%', { exact: true })).toBeVisible();
    await expect(display.getByText('Всего RAM: 32.0 ГиБ', { exact: true })).toBeVisible();
    await expect(display.getByText('Место на диске: 640.0 ГиБ', { exact: true })).toBeVisible();
    await expect(display.getByText('Чтение диска: 72.5 МиБ/с', { exact: true })).toBeVisible();
    await expect(display.getByText('Сеть ПК: Подключено', { exact: true })).toBeVisible();
    await expect(display.getByText('Время работы: 2 д 03:07', { exact: true })).toBeVisible();
    await expect(simulator.locator('.readings div').filter({ hasText: 'Приём по сети' }).locator('dd')).toHaveText('2.3 МиБ/с');
    await expect(simulator.locator('.readings div').filter({ hasText: 'Питание ПК' }).locator('dd')).toHaveText('Заряжается');
    await expect(simulator.locator('.readings div').filter({ hasText: 'Частота CPU' }).locator('dd')).toHaveText('4300 МГц');
    await expect(display.getByText('Частота: 4300 МГц', { exact: true })).toBeVisible();
    await expect(display.getByText('Hot Spot: 80.0 °C', { exact: true })).toBeVisible();
    await expect(simulator.locator('.readings div').filter({ hasText: 'Температура системного диска' }).locator('dd')).toHaveText('39.3 °C');
    await expect(display.getByText('Накопитель: 39.3 °C', { exact: true })).toBeVisible();
    await expect(simulator.locator('.readings div').filter({ hasText: 'Макс. температура накопителей' }).locator('dd')).toHaveText('51.2 °C');
    await expect(display.getByText('Канал: На связи', { exact: true })).toBeVisible();

    const canvas = display.locator('canvas');
    await expect.poll(() => canvas.evaluate(node => {
      const ctx = (node as HTMLCanvasElement).getContext('2d')!;
      return [ctx.getImageData(200, 510, 1, 1).data[0], ctx.getImageData(200, 520, 1, 1).data[0]];
    })).toEqual([0, 255]);
    await simulator.clock.runFor(12_100);
    await expect(display.getByText('Часы: 12:35', { exact: true })).toBeVisible();
    await simulator.getByRole('button', { name: 'Разорвать связь' }).click();
    await expect(display.getByText('Канал: Нет связи', { exact: true })).toBeVisible();
  } finally {
    await stop(proc);
  }
});
