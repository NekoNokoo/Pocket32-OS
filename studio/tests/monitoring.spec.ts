import { mkdirSync, writeFileSync } from 'node:fs';
import { dirname } from 'node:path';
import { expect, test, type Page } from '@playwright/test';
import { viewport, type LogicalCPUSource, type Profile, type Telemetry } from '../../protocol/types';
import { monitoringPage, monitoringPresets, monitoringProfile, type MonitoringPreset } from '../src/monitoringPresets';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const { launch } = useBridgeFixture();

test('distinguishes unavailable and zero progress on the screen and reads compact progress', async ({ page }, testInfo) => {
  const source = 'system.battery.percent';
  const profile: Profile = {
    version: 1, id: 'progress-check', title: 'Проверка заряда', orientation: 'portrait', refreshMs: 250,
    pages: [{
      id: 'power', title: 'Заряд', widgets: [
        { id: 'compact', kind: 'progress', label: 'Малый', source, x: 32, y: 120, w: 90, h: 40 },
        { id: 'tall', kind: 'progress', label: 'Большой', source, x: 180, y: 120, w: 144, h: 88 },
      ],
    }],
  };
  const storePath = testInfo.outputPath('progress.json');
  mkdirSync(dirname(storePath), { recursive: true });
  writeFileSync(storePath, JSON.stringify({ revision: 1, profile }));
  const { proc, origin, deviceCode } = await launch(storePath);
  try {
    let value: number | undefined;
    await page.routeWebSocket('**/ws', ws => {
      ws.connectToServer().onMessage(data => {
        const message = JSON.parse(String(data));
        if (message.type === 'telemetry.snapshot') {
          message.payload.metrics[source] = value === undefined ? { status: 'unavailable' } : { status: 'ok', value };
        }
        ws.send(JSON.stringify(message));
      });
    });
    await page.addInitScript(() => {
      const readings = new Map<string, string>();
      Reflect.set(window, 'progressReadings', readings);
      const fillText = CanvasRenderingContext2D.prototype.fillText;
      CanvasRenderingContext2D.prototype.fillText = function (text, x, y, maxWidth) {
        if (y >= 120 && y < 208 && /^(—|[0-9]+%)$/.test(text)) readings.set(x < 150 ? 'compact' : 'tall', text);
        Reflect.apply(fillText, this, maxWidth === undefined ? [text, x, y] : [text, x, y, maxWidth]);
      };
    });
    await page.goto(origin + '/simulator');
    await pair(page, deviceCode);
    const display = page.getByRole('region', { name: 'Экран X4 Pro' });
    const canvas = display.locator('canvas');
    const shade = (y: number) => canvas.evaluate((element: HTMLCanvasElement, row) =>
      element.getContext('2d')!.getImageData(260, row, 1, 1).data[0], y);
    const reading = (widget: string) => page.evaluate(key =>
      (Reflect.get(window, 'progressReadings') as Map<string, string>).get(key), widget);
    await expect(display.getByText('Большой: Недоступно', { exact: true })).toBeVisible();
    await expect.poll(() => reading('compact')).toBe('—');
    await expect.poll(() => reading('tall')).toBe('—');
    expect(await shade(185)).toBe(255);

    value = 0;
    await expect(display.getByText('Большой: 0%', { exact: true })).toBeVisible();
    await expect.poll(() => reading('compact')).toBe('0%');
    await expect.poll(() => shade(185)).toBe(0);
    expect(await shade(191)).toBe(255);

    value = 73;
    await expect.poll(() => reading('compact')).toBe('73%');
    await expect.poll(() => shade(191)).toBe(0);
  } finally {
    await stop(proc);
  }
});

test('paginates processor readings by group within the portable profile limit', () => {
  const keys = Array.from({ length: 300 }, (_, index): LogicalCPUSource =>
    `cpu.logical.${Math.floor(index / 64)}.${index % 64}.percent`);
  const telemetry: Telemetry = {
    mode: 'windows',
    metrics: Object.fromEntries([...keys].reverse().map(key => [key, { status: 'ok', value: 42 }])),
  };
  for (const orientation of ['portrait', 'landscape'] as const) {
    const profile = monitoringProfile({ version: 1, id: 'test', title: 'Тест', orientation, refreshMs: 1000, pages: [] }, telemetry);
    expect(profile.pages).toHaveLength(12);
    expect(profile.pages.slice(-2).map(page => page.title)).toEqual(['Radeon', 'Диски и сеть']);
    const { height } = viewport(orientation);
    const cpuPages = profile.pages.slice(1, -2);
    expect(cpuPages[1].title).toBe('Логические CPU 17–48');
    expect(new Set(profile.pages.map(page => page.id)).size).toBe(12);
    expect(cpuPages.flatMap(page => page.widgets.map(widget => widget.source)
      .filter(source => source?.startsWith('cpu.logical.')))).toEqual(keys.slice(0, 272));
    for (const page of cpuPages) {
      expect(page.widgets.length).toBeLessThanOrEqual(32);
      expect(page.widgets.every(widget => widget.y >= 76 && widget.y + widget.h <= height - 60)).toBe(true);
    }
  }
});

test('publishes the monitoring profile and pages through it on a separate simulator', async ({ browser }) => {
  const { proc, origin, studioCode, deviceCode } = await launch('monitoring.json');
  try {
    const addProcessorGroups = (page: Page) => page.routeWebSocket('**/ws', ws => {
      ws.connectToServer().onMessage(data => {
        const message = JSON.parse(String(data));
        if (message.type === 'telemetry.snapshot') {
          for (let index = 64; index < 362; index++) {
            const key = `cpu.logical.${Math.floor(index / 64)}.${index % 64}.percent`;
            message.payload.metrics[key] = { status: 'ok', value: 42 };
          }
          message.payload.metrics['gpu.radeon.hotspot.celsius'] = { status: 'unavailable' };
        }
        ws.send(JSON.stringify(message));
      });
    });
    const studio = await browser.newPage();
    await addProcessorGroups(studio);
    await studio.goto(origin + '/studio');
    await pair(studio, studioCode);
    await studio.getByRole('region', { name: 'Экран X4 Pro' })
      .getByRole('button', { name: 'Процессор', exact: true }).click();
    await expect(studio.getByLabel('Источник данных').locator('option[value="cpu.logical.1.15.percent"]')).toHaveCount(1);
    await studio.getByRole('button', { name: 'Профиль «Мониторинг ПК»', exact: true }).click({ timeout: 3500 });
    await expect(studio.getByLabel('Название профиля')).toHaveValue('Мониторинг ПК');

    const simulator = await browser.newPage();
    await addProcessorGroups(simulator);
    await simulator.goto(origin + '/simulator');
    await pair(simulator, deviceCode);
    await expect(simulator.getByText('Рабочий профиль', { exact: true })).toBeVisible();
    await studio.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(simulator.getByText('Мониторинг ПК', { exact: true })).toBeVisible();

    const display = simulator.getByRole('region', { name: 'Экран X4 Pro' });
    const next = simulator.getByRole('button', { name: 'Правая кнопка', exact: true });
    await expect(display.getByText('Обзор ПК', { exact: true })).toBeVisible();
    await expect(display.getByText('Сеть ПК: Подключено', { exact: true })).toBeVisible();
    await expect(display.getByText('Питание ПК: Заряжается', { exact: true })).toBeVisible();
    await expect(display.getByText('Заряд ПК: 73%', { exact: true })).toBeVisible();
    // v3 draws packed Manrope runs rather than calling Canvas.fillText.
    // Verify accessible content and the actual ink in each reading area.
    async function checkReadings(preset: MonitoringPreset, labels: string[]) {
      for (const label of labels) await expect(display.getByText(new RegExp(': ' + label + '$')).first()).toBeVisible();
      await expect.poll(() => display.locator('canvas').evaluate((node, presetWidgets) => {
        const canvas = node as HTMLCanvasElement;
        const widgets = canvas.width === 480 ? presetWidgets.portrait : presetWidgets.landscape;
        const ctx = canvas.getContext('2d')!;
        return widgets.filter(w => w.kind === 'metric').every(({x,y,w,h}) => {
          const ink = ctx.getImageData(x+6,y+Math.floor(h/2),w-12,Math.floor(h/2)-5);
          return ink.data.some((shade,i) => i%4===0 && shade===0);
        });
      }, {portrait: monitoringPage(preset,'portrait').widgets, landscape: monitoringPage(preset,'landscape').widgets})).toBe(true);
    }
    await checkReadings('overview', ['Подключено', '2 д 03:07', '640.0 ГиБ', 'Заряжается', '73%']);
    await next.press('Space');
    await expect(display.getByText('CPU и память', { exact: true })).toBeVisible();
    await expect(display.getByText('0,1: 57%', { exact: true })).toBeVisible();
    await expect(display.getByText('Частота CPU: 4300 МГц', { exact: true })).toBeVisible();
    await expect(display.getByText('Мощность CPU: 77.3 Вт', { exact: true })).toBeVisible();
    await expect(display.getByText('Всего RAM: 32.0 ГиБ', { exact: true })).toBeVisible();
    await checkReadings('cpu', ['77.3 Вт', '32.0 ГиБ']);
    await next.press('Space');
    await expect(display.getByText('Логические CPU 17–48', { exact: true })).toBeVisible();
    await expect(display.getByText('1,15: 42%', { exact: true })).toBeVisible();
    for (let start = 49; start <= 272; start += 32) {
      await next.press('Space');
      await expect(display.getByText(`Логические CPU ${start}–${start + 31}`, { exact: true })).toBeVisible();
    }
    await expect(display.getByText('5,13: 42%', { exact: true })).toBeVisible();
    await next.press('Space');
    await expect(display.getByText('Radeon', { exact: true })).toBeVisible();
    await expect(display.getByText('Hot Spot: Недоступно', { exact: true })).toBeVisible();
    await expect(display.getByText('Вентилятор: 0 об/мин', { exact: true })).toBeVisible();
    await next.press('Space');
    await expect(display.getByText('Диски и сеть', { exact: true })).toBeVisible();
    await expect(display.getByText('Чтение диска: 72.5 МиБ/с', { exact: true })).toBeVisible();
    await expect(display.getByText('Системный диск: 39.3 °C', { exact: true })).toBeVisible();
    await expect(display.getByText('Всего, диск: 1024.0 ГиБ', { exact: true })).toBeVisible();
    await expect(display.getByText('Макс. температура: 51.2 °C', { exact: true })).toBeVisible();
    await checkReadings('storage', ['72.5 МиБ/с', '39.3 °C', '1024.0 ГиБ', '51.2 °C']);

    const canvas = display.locator('canvas');
    await expect.poll(() => canvas.evaluate(node => {
      const { width, height } = node as HTMLCanvasElement;
      const pixels = (node as HTMLCanvasElement).getContext('2d')!.getImageData(0, 0, width, height).data;
      const shades = new Set<number>();
      for (let i = 0; i < pixels.length; i += 4) shades.add(pixels[i]);
      return [...shades].sort((a, b) => a - b);
    })).toEqual([0, 255]);
    await simulator.getByRole('button', { name: 'Home', exact: true }).press('Space');
    await expect(display.getByText('Обзор ПК', { exact: true })).toBeVisible();
  } finally {
    await stop(proc);
  }
});

test('keeps all preset widgets and 16 processor readings clear of neighbors and system bands', () => {
  for (const orientation of ['portrait', 'landscape'] as const) {
    const { width, height } = viewport(orientation);
    for (const preset of Object.keys(monitoringPresets) as MonitoringPreset[]) {
      const { widgets } = monitoringPage(preset, orientation);
      if (preset === 'cpu') {
        expect(widgets.filter(widget => widget.source?.startsWith('cpu.logical.'))).toHaveLength(16);
        if (orientation === 'landscape') {
          const summary = widgets.filter(widget => widget.source && !widget.source.startsWith('cpu.logical.'));
          expect(summary).toHaveLength(6);
          expect(new Set(summary.map(widget => widget.y)).size).toBe(2);
          expect(summary.every(widget => widget.w >= 200)).toBe(true);
        }
      }
      for (const [index, widget] of widgets.entries()) {
        expect(widget.y, widget.id).toBeGreaterThanOrEqual(76);
        expect(widget.y + widget.h, widget.id).toBeLessThanOrEqual(height - 60);
        expect(widget.x, widget.id).toBeGreaterThanOrEqual(0);
        expect(widget.x + widget.w, widget.id).toBeLessThanOrEqual(width);
        for (const other of widgets.slice(index + 1)) {
          expect(widget.x + widget.w <= other.x || other.x + other.w <= widget.x ||
            widget.y + widget.h <= other.y || other.y + other.h <= widget.y,
          orientation + ' ' + widget.id + ' / ' + other.id).toBe(true);
        }
      }
    }
  }
});

test('adds a single preset to a landscape profile with undo and unique page IDs', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('monitoring-page.json');
  try {
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    await page.getByLabel('Ориентация').selectOption('landscape');
    await page.getByLabel('Пресет страницы').selectOption('radeon');
    const add = page.getByRole('button', { name: 'Добавить пресет', exact: true });
    const radeon = page.getByRole('button', { name: 'Radeon', exact: true });
    await add.click();
    await expect(radeon).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByLabel('Название профиля')).toHaveValue('Рабочий профиль');
    await add.click();
    await expect(radeon).toHaveCount(2);
    await page.getByRole('button', { name: 'Отменить', exact: true }).click();
    await expect(radeon).toHaveCount(1);
    await page.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(page.getByText('Опубликована ревизия 2')).toBeVisible();
  } finally {
    await stop(proc);
  }
});

test('round dashboards publish in both orientations with local clocks and real temperature sources', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('rings.json');
  try {
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    for (const orientation of ['portrait', 'landscape'] as const) {
      await page.getByLabel('Ориентация').selectOption(orientation);
      for (const preset of ['summary', 'gaming', 'thermal'] as const) {
        const { widgets } = monitoringPage(preset, orientation);
        expect(widgets.filter(w => w.kind === 'gauge').map(w => w.source).sort()).toEqual(
          ['cpu.percent', 'gpu.percent', 'gpu.vram.percent', 'ram.percent']);
        expect(widgets.filter(w => w.kind === 'clock')).toHaveLength(1);
        expect(widgets.filter(w => w.kind === 'metric').map(w => w.source)).toEqual(expect.arrayContaining(
          ['cpu.temperature.celsius', 'gpu.radeon.temperature.celsius']));
        expect(widgets.some(w => w.source === 'system.battery.percent')).toBe(false);
        await page.getByLabel('Пресет страницы').selectOption(preset);
        await page.getByRole('button', { name: 'Добавить пресет', exact: true }).click();
        await expect(page.getByLabel('Название страницы')).toHaveValue(monitoringPresets[preset]);
        if (process.env.CAPTURE) {
          await page.evaluate(() => document.fonts.ready);
          await page.getByRole('region', { name: 'Экран X4 Pro' }).locator('canvas')
            .screenshot({ path: '../out/gauges/' + preset + '-' + orientation + '.png' });
        }
      }
      await page.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
      await expect(page.getByText('Опубликована ревизия ' + (orientation === 'portrait' ? 2 : 3))).toBeVisible();
    }
  } finally { await stop(proc); }
});

test('adds all three round pages in one undoable edit', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('all-rings.json');
  try {
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    const presets = page.getByLabel('Пресет страницы');
    await expect(presets.locator('option[value="rounds"]')).toHaveCount(1, { timeout: 1000 });
    await presets.selectOption('rounds');
    await page.getByRole('button', { name: 'Добавить 3 страницы' }).click();
    const pages = page.locator('.editor-sidebar .list button').filter({ hasText: /^(Сводка|Игровой|Температуры)$/ });
    await expect(pages).toHaveCount(3);
    await page.getByRole('button', { name: 'Отменить', exact: true }).click();
    await expect(pages).toHaveCount(0);
  } finally { await stop(proc); }
});
