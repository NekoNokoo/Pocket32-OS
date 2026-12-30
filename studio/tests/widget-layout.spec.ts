import { expect, test, type Page } from '@playwright/test';
import { dirtyRegion, makeFrame, paintFrame } from '../../simulator/render';
import type { Widget } from '../../protocol/types';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const { launch } = useBridgeFixture();

test('repaints the old and new bounds of a resized widget without painting distant widgets', () => {
  const heading: Widget = { id: 'heading', kind: 'text', label: 'Heading', x: 32, y: 98, w: 200, h: 72 };
  const intersecting: Widget = { ...heading, id: 'intersecting', x: 210, y: 125, w: 100 };
  const distant: Widget = { ...heading, id: 'distant', y: 300 };
  const frame = (widget: Widget) => makeFrame({ width: 480, height: 800 },
    { id: 'desk', title: 'Desk', widgets: [widget, intersecting, distant] }, undefined, '1 / 1',
    { status: 'Редактор', minute: '12:00', online: true });
  const next = frame({ ...heading, w: 96, h: 40 });
  const update = dirtyRegion(frame(heading), next);
  expect(update).toEqual({ rect: { x: 32, y: 98, w: 200, h: 72 }, full: false });

  const painted: string[] = [];
  const cleared: number[][] = [];
  const ctx = {
    save() {}, restore() {}, beginPath() {}, rect() {}, clip() {}, putImageData() {},
    fillRect(...rect: number[]) { cleared.push(rect); },
    getImageData: () => ({ data: new Uint8ClampedArray() }),
  } as unknown as CanvasRenderingContext2D;
  const items = next.items.map(item => ({ ...item, paint: () => painted.push(item.id) }));
  paintFrame(ctx, { ...next, items }, update!.rect);
  expect(cleared).toEqual([[32, 98, 200, 72]]);
  expect(painted).toEqual(['widget:heading', 'widget:intersecting']);
});

test('edits and publishes a fitted font size independently of widget geometry', async ({ browser }) => {
  const { proc, origin, studioCode, deviceCode } = await launch('font.json');
  try {
    const studio = await browser.newPage();
    await studio.goto(origin + '/studio');
    await pair(studio, studioCode);
    const stage = studio.getByRole('region', { name: 'Экран X4 Pro' });
    await stage.getByRole('button', { name: 'Рабочий стол', exact: true }).click();
    await studio.getByLabel('Подпись виджета').fill('Длинная подпись виджета');
    await studio.getByLabel('Ширина').fill('200');
    const font = studio.getByLabel('Размер шрифта, px', { exact: true });
    await font.fill('24', { timeout: 3500 });
    await font.press('Enter');
    await expect(studio.getByLabel('Ширина')).toHaveValue('200');
    await expect(studio.getByLabel('Высота')).toHaveValue('72');
    await studio.getByRole('button', { name: 'Отменить', exact: true }).click();
    await expect(font).toHaveValue('');
    await studio.getByRole('button', { name: 'Повторить', exact: true }).click();
    await expect(font).toHaveValue('24');
    await studio.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(studio.getByText('Опубликована ревизия 2')).toBeVisible();

    await studio.reload();
    await stage.getByRole('button', { name: 'Длинная подпись виджета', exact: true }).click();
    await expect(font).toHaveValue('24');

    const simulator = await browser.newPage();
    await simulator.addInitScript(() => {
      const painted = new Map<number, { text: string; size: number }>();
      Reflect.set(window, 'paintedFonts', painted);
      const fillText = CanvasRenderingContext2D.prototype.fillText;
      CanvasRenderingContext2D.prototype.fillText = function (text, x, y, maxWidth) {
        if (x >= 32 && x < 232 && y >= 98 && y < 170) {
          painted.set(y, { text, size: Number(this.font.match(/([0-9.]+)px/)?.[1]) });
        }
        Reflect.apply(fillText, this, maxWidth === undefined ? [text, x, y] : [text, x, y, maxWidth]);
      };
    });
    await simulator.goto(origin + '/simulator');
    await pair(simulator, deviceCode);
    const paintedRows = () => simulator.evaluate(() => {
      const fonts = Reflect.get(window, 'paintedFonts') as Map<number, { text: string; size: number }>;
      return [...fonts].sort(([first], [second]) => first - second).map(([, row]) => row);
    });
    await expect.poll(async () => (await paintedRows()).map(row => row.text).join('').replaceAll(' ', ''))
      .toBe('Длиннаяподписьвиджета');
    for (const { size } of await paintedRows()) expect(size).toBeLessThan(24);
    await font.fill('');
    await font.press('Enter');
    await expect(font).toHaveValue('');
    await studio.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(studio.getByText('Опубликована ревизия 3')).toBeVisible();
  } finally {
    await stop(proc);
  }
});

test('keeps the ink of an accented label inside a compact widget', async ({ browser }) => {
  const { proc, origin, studioCode, deviceCode } = await launch('accented-label.json');
  const label = 'j\u0301\u030d\u0305\u0332';
  const recordBounds = (page: Page) => page.addInitScript(text => {
    const fillText = CanvasRenderingContext2D.prototype.fillText;
    CanvasRenderingContext2D.prototype.fillText = function (value, x, y, maxWidth) {
      if (value === text) {
        const ink = this.measureText(value);
        Reflect.set(window, 'labelInk', [
          x - ink.actualBoundingBoxLeft, y - ink.actualBoundingBoxAscent,
          x + ink.actualBoundingBoxRight, y + ink.actualBoundingBoxDescent,
        ]);
      }
      Reflect.apply(fillText, this, maxWidth === undefined ? [value, x, y] : [value, x, y, maxWidth]);
    };
  }, label);
  const expectInkInside = async (page: Page) => {
    await expect.poll(() => page.evaluate(() => Reflect.get(window, 'labelInk'))).toHaveLength(4);
    const [left, top, right, bottom] = await page.evaluate(() => Reflect.get(window, 'labelInk') as number[]);
    expect(left).toBeGreaterThanOrEqual(31.99);
    expect(top).toBeGreaterThanOrEqual(97.99);
    expect(right).toBeLessThanOrEqual(80.01);
    expect(bottom).toBeLessThanOrEqual(138.01);
  };
  try {
    const studio = await browser.newPage();
    await recordBounds(studio);
    await studio.goto(origin + '/studio');
    await pair(studio, studioCode);
    await studio.getByRole('region', { name: 'Экран X4 Pro' })
      .getByRole('button', { name: 'Рабочий стол', exact: true }).click();
    await studio.getByLabel('Ширина').fill('48');
    await studio.getByLabel('Высота').fill('40');
    const font = studio.getByLabel('Размер шрифта, px', { exact: true });
    await font.fill('64');
    await font.press('Enter');
    await studio.getByLabel('Подпись виджета').fill(label);
    await expectInkInside(studio);
    await studio.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(studio.getByText('Опубликована ревизия 2')).toBeVisible();
    const simulator = await browser.newPage();
    await recordBounds(simulator);
    await simulator.goto(origin + '/simulator');
    await pair(simulator, deviceCode);
    await expectInkInside(simulator);
  } finally {
    await stop(proc);
  }
});

for (const [kind, widgetName, width, height, requested, rendered] of [
  ['text', 'Рабочий стол', '96', '120', '28', 28], ['action', 'Проверить отклик', '140', '120', '28', 28],
  ['page', 'Открыть вторую страницу', '140', '120', '28', 28], ['metric', 'Процессор', '140', '176', '28', 28],
  ['compact-text', 'Рабочий стол', '72', '64', '48', 19],
  ['progress', 'Загрузка процессора', '140', '176', '28', 28],
  ['gauge', 'Круговой показатель', '220', '180', '28', 28],
  ['compact-gauge', 'Круговой показатель', '104', '180', '19', 19],
  ['clock', 'Часы', '140', '180', '28', 28],
  ['status', 'Индикатор связи', '140', '180', '28', 28],
] as const) {
  const title = kind === 'compact-text' ? 'fits a large requested font across two rows in a short widget'
    : 'preserves the requested font size by wrapping ' + widgetName + (kind === 'compact-gauge' ? ' в узком блоке' : '');
  test(title, async ({ browser }) => {
    const { proc, origin, studioCode, deviceCode } = await launch('wrapped-font-' + kind + '.json');
    const paint = (page: Page) => page.addInitScript(() => {
      const sizes = new Map<string, number>();
      const bounds = new Map<string, [number, number]>();
      Reflect.set(window, 'wrappedFontSizes', sizes);
      Reflect.set(window, 'wrappedFontBounds', bounds);
      const fillText = CanvasRenderingContext2D.prototype.fillText;
      CanvasRenderingContext2D.prototype.fillText = function (text, x, y, maxWidth) {
        if (text === 'Тест' || text === 'связи') sizes.set(text, Number(this.font.match(/([0-9.]+)px/)?.[1]));
        if (y < 350 && ['Тест', 'связи', '57%', '12:34', 'На связи'].includes(text)) {
          const ink = this.measureText(text);
          bounds.set(text, [y - ink.actualBoundingBoxAscent, y + ink.actualBoundingBoxDescent]);
        }
        Reflect.apply(fillText, this, maxWidth === undefined ? [text, x, y] : [text, x, y, maxWidth]);
      };
    });
    const fontSizes = (page: Page) => page.evaluate(() => {
      const sizes = Reflect.get(window, 'wrappedFontSizes') as Map<string, number>;
      return [sizes.get('Тест'), sizes.get('связи')];
    });
    try {
      const studio = await browser.newPage();
      await paint(studio);
      await studio.goto(origin + '/studio');
      await pair(studio, studioCode);
      const gauge = kind === 'gauge' || kind === 'compact-gauge';
      const localReading = kind === 'clock' || kind === 'status';
      const newPage = gauge || localReading;
      if (newPage) {
        await studio.getByRole('button', { name: 'Добавить страницу' }).click();
        await studio.getByRole('button', { name: widgetName, exact: true }).click();
      } else {
        await studio.getByRole('region', { name: 'Экран X4 Pro' })
          .getByRole('button', { name: widgetName, exact: true }).click();
      }
      await studio.getByLabel('Ширина').fill(width);
      await studio.getByLabel('Высота').fill(height);
      if (kind === 'metric' || newPage) await studio.getByLabel('Y', { exact: true }).fill('170');
      if (kind === 'metric' || gauge) {
        await studio.getByLabel('Источник данных').selectOption('cpu.logical.0.1.percent');
      }
      const fontSize = studio.getByLabel('Размер шрифта, px', { exact: true });
      await fontSize.fill(requested);
      await studio.getByLabel('Подпись виджета').fill('Тест связи');
      await expect(fontSize).toHaveValue(requested);
      await expect.poll(() => fontSizes(studio), { timeout: 5000 }).toEqual([rendered, rendered]);
      await studio.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
      await expect(studio.getByText('Опубликована ревизия 2')).toBeVisible();
      const simulator = await browser.newPage({ timezoneId: 'UTC' });
      await paint(simulator);
      if (kind === 'clock') await simulator.clock.setFixedTime(new Date('2026-11-29T12:34:00Z'));
      await simulator.goto(origin + '/simulator');
      await pair(simulator, deviceCode);
      if (newPage) await simulator.getByRole('button', { name: 'Левая кнопка', exact: true }).press('Space');
      await expect.poll(() => fontSizes(simulator)).toEqual([rendered, rendered]);
      if (kind === 'metric' || newPage) {
        const reading = kind === 'clock' ? '12:34' : kind === 'status' ? 'На связи' : '57%';
        await expect(simulator.getByText('Тест связи: ' + reading, { exact: true })).toBeVisible();
        await expect.poll(() => simulator.evaluate(value => {
          const bounds = Reflect.get(window, 'wrappedFontBounds') as Map<string, [number, number]>;
          const first = bounds.get('Тест'), second = bounds.get('связи'), reading = bounds.get(value);
          return !!first && !!second && !!reading &&
            first[0] >= 170 && first[1] < second[0] && second[1] < reading[0] && reading[1] <= 346;
        }, reading)).toBe(true);
      }
    } finally {
      await stop(proc);
    }
  });
}

test('publishes the whole label when a narrow text widget has room for more rows', async ({ browser }) => {
  const { proc, origin, studioCode, deviceCode } = await launch('wrapped-label.json');
  const label = 'Проверка сверхдлинногослова и хвост';
  try {
    const studio = await browser.newPage();
    await studio.goto(origin + '/studio');
    await pair(studio, studioCode);
    await studio.getByRole('region', { name: 'Экран X4 Pro' })
      .getByRole('button', { name: 'Рабочий стол', exact: true }).click();
    await studio.getByLabel('Ширина').fill('64');
    await studio.getByLabel('Высота').fill('96');
    const font = studio.getByLabel('Размер шрифта, px', { exact: true });
    await font.fill('28');
    await font.press('Enter');
    await studio.getByLabel('Подпись виджета').fill(label);
    await studio.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(studio.getByText('Опубликована ревизия 2')).toBeVisible();

    const simulator = await browser.newPage();
    await simulator.addInitScript(() => {
      const rows = new Map<number, string>();
      Reflect.set(window, 'wrappedRows', rows);
      const fillText = CanvasRenderingContext2D.prototype.fillText;
      CanvasRenderingContext2D.prototype.fillText = function (text, x, y, maxWidth) {
        if (x >= 32 && x < 96 && y >= 98 && y < 194 && text !== 'Рабочий стол') rows.set(y, text);
        Reflect.apply(fillText, this, maxWidth === undefined ? [text, x, y] : [text, x, y, maxWidth]);
      };
    });
    await simulator.goto(origin + '/simulator');
    await pair(simulator, deviceCode);
    const getRows = () => simulator.evaluate(() => {
      const rows = Reflect.get(window, 'wrappedRows') as Map<number, string>;
      return [...rows].sort(([first], [second]) => first - second).map(([, text]) => text);
    });
    await expect.poll(async () => (await getRows()).join('').replaceAll(' ', '')).toBe(label.replaceAll(' ', ''));
    expect((await getRows()).length).toBeGreaterThan(1);

    await studio.getByLabel('Высота').fill('40');
    await studio.getByLabel('Высота').press('Enter');
    await studio.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(studio.getByText('Опубликована ревизия 3')).toBeVisible();
    await simulator.reload();
    await expect.poll(async () => (await getRows()).at(-1)).toMatch(/…$/);
    expect(await getRows()).toHaveLength(2);
  } finally {
    await stop(proc);
  }
});

test('commits typed dimensions as one edit and preserves the value when cancelled', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('typed-size.json');
  try {
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    await page.getByRole('region', { name: 'Экран X4 Pro' })
      .getByRole('button', { name: 'Процессор', exact: true }).click();
    const width = page.getByLabel('Ширина');
    const undo = page.getByRole('button', { name: 'Отменить', exact: true });

    await width.fill('');
    await width.pressSequentially('125');
    await expect(width).toHaveValue('125');
    await expect(undo).toBeDisabled();
    await width.press('Enter');
    await expect(undo).toBeEnabled();
    await undo.click();
    await expect(width).toHaveValue('200');
    await expect(undo).toBeDisabled();
    await page.getByRole('button', { name: 'Повторить', exact: true }).click();
    await expect(width).toHaveValue('125');

    await width.fill('430');
    await width.press('Escape');
    await width.press('Tab');
    await expect(width).toHaveValue('125');
    await width.fill('999');
    await width.press('Tab');
    await expect(width).toHaveValue('448');
    await undo.click();
    await expect(width).toHaveValue('125');
  } finally {
    await stop(proc);
  }
});

test('cancels a resize on Escape or when the editor window loses focus', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('resize-cancel.json');
  try {
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    const screen = page.getByRole('region', { name: 'Экран X4 Pro' });
    await screen.getByRole('button', { name: 'Процессор', exact: true }).click();
    const handle = screen.locator('[data-resize-handle="se"]');
    await expect(handle).toBeVisible();
    const width = page.getByLabel('Ширина');
    const height = page.getByLabel('Высота');
    const resize = async () => {
      const { x, y, width, height } = (await handle.boundingBox())!;
      await page.mouse.move(x + width / 2, y + height / 2);
      await page.mouse.down();
      await page.mouse.move(x + width / 2 + 20, y + height / 2 + 20, { steps: 4 });
    };
    const undo = page.getByRole('button', { name: 'Отменить', exact: true });
    const publish = page.getByRole('button', { name: 'Отправить на ридер', exact: true });
    for (const cancel of [
      () => page.evaluate(() => window.dispatchEvent(new Event('blur'))),
      () => page.keyboard.press('Escape'),
    ]) {
      await resize();
      await expect(width).not.toHaveValue('200');
      await cancel();
      await expect(width).toHaveValue('200');
      await expect(height).toHaveValue('144');
      await expect(width).toBeEnabled();
      await page.mouse.move(0, 0);
      await page.mouse.up();
      await expect(width).toHaveValue('200');
      await expect(undo).toBeDisabled();
      await expect(publish).toBeDisabled();
    }
    await resize();
    await page.mouse.up();
    await expect(width).not.toHaveValue('200');
    await undo.click();
    await expect(width).toHaveValue('200');
    await expect(height).toHaveValue('144');
  } finally {
    await stop(proc);
  }
});

test('keeps a resize aligned with the cursor when a scaled landscape canvas scrolls', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('resize-scroll.json');
  try {
    await page.setViewportSize({ width: 720, height: 600 });
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    await page.getByLabel('Ориентация').selectOption('landscape');
    const screen = page.getByRole('region', { name: 'Экран X4 Pro' });
    await screen.getByRole('button', { name: 'Процессор', exact: true }).click();
    const handle = screen.locator('[data-resize-handle="s"]');
    await handle.scrollIntoViewIfNeeded();
    const field = page.getByLabel('Высота');
    const initialHeight = Number(await field.inputValue());
    const before = (await screen.boundingBox())!;
    const grip = (await handle.boundingBox())!;
    expect(before.width).toBeLessThan(800);
    const x = Math.round(grip.x + grip.width / 2);
    const y = Math.round(grip.y + grip.height / 2);
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.evaluate(() => window.scrollBy(0, 36));
    await expect.poll(async () => (await screen.boundingBox())!.y).toBeLessThan(before.y);
    const after = (await screen.boundingBox())!;
    const deviceDelta = Math.round(480 * ((y + 6 - after.y) / after.height - (y - before.y) / before.height));
    await page.mouse.move(x, y + 6);
    await expect(field).toHaveValue(String(initialHeight + deviceDelta));
    await page.mouse.up();
    await page.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(page.getByText('Опубликована ревизия 2')).toBeVisible();
    await page.reload();
    await page.getByRole('group', { name: 'Слои страницы' })
      .getByRole('button', { name: 'Процессор', exact: true }).click();
    await expect(field).toHaveValue(String(initialHeight + deviceDelta));
  } finally {
    await stop(proc);
  }
});

test('resizes a selected widget on the canvas with snapping and one-step undo', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('resize.json');
  try {
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    const screen = page.getByRole('region', { name: 'Экран X4 Pro' });
    await screen.getByRole('button', { name: 'Процессор', exact: true }).click();
    await page.getByRole('button', { name: 'Сетка 8 px' }).click();
    const bounds = (await screen.boundingBox())!;
    const drag = async (direction: string, dx: number, dy: number) => {
      const handle = screen.locator('[data-resize-handle="' + direction + '"]');
      await expect(handle).toBeVisible({ timeout: 3500 });
      const box = (await handle.boundingBox())!;
      const x = box.x + box.width / 2;
      const y = box.y + box.height / 2;
      await page.mouse.move(x, y);
      await page.mouse.down();
      await page.mouse.move(x + dx * bounds.width / 480, y + dy * bounds.height / 800, { steps: 6 });
      await page.mouse.up();
    };
    const width = page.getByLabel('Ширина');
    const height = page.getByLabel('Высота');
    await drag('se', 37, 45);
    await expect(width).toHaveValue('240');
    await expect(height).toHaveValue('190');
    await page.getByRole('button', { name: 'Отменить', exact: true }).click();
    await expect(width).toHaveValue('200');
    await expect(height).toHaveValue('144');
    await page.getByRole('button', { name: 'Повторить', exact: true }).click();
    await expect(width).toHaveValue('240');
    const oldLeftEdge = () => screen.locator('canvas').evaluate(canvas =>
      (canvas as HTMLCanvasElement).getContext('2d')!.getImageData(32, 260, 1, 1).data[0]);
    await expect.poll(oldLeftEdge).toBe(0);
    await drag('nw', 300, 240);
    await expect(page.getByLabel('X', { exact: true })).toHaveValue('224');
    await expect(page.getByLabel('Y', { exact: true })).toHaveValue('344');
    await expect(width).toHaveValue('48');
    await expect(height).toHaveValue('40');
    await expect.poll(oldLeftEdge).toBe(255);
    await page.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(page.getByText('Опубликована ревизия 2')).toBeVisible();
  } finally {
    await stop(proc);
  }
});

test('moves and resizes a minimum-size widget at the edge of a narrow canvas', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('resize-small-widget.json');
  try {
    await page.setViewportSize({ width: 320, height: 800 });
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    await page.getByLabel('Ориентация').selectOption('landscape');
    const screen = page.getByRole('region', { name: 'Экран X4 Pro' });
    await screen.getByRole('button', { name: 'Процессор', exact: true }).click();
    for (const [label, value] of [['X', '0'], ['Y', '0'], ['Ширина', '48'], ['Высота', '40']]) {
      const field = page.getByLabel(label, { exact: true });
      await field.fill(value);
      await field.press('Enter');
    }

    const handles = screen.locator('[data-resize-handle]');
    await handles.first().scrollIntoViewIfNeeded();
    expect(await handles.evaluateAll(elements => elements.map(handle => {
      const { x, y, width, height } = handle.getBoundingClientRect();
      const target = document.elementFromPoint(x + width / 2, y + height / 2);
      return target?.getAttribute('data-resize-handle');
    }))).toEqual(['nw', 'n', 'ne', 'e', 'se', 's', 'sw', 'w']);

    const grip = screen.locator('[data-move-handle]');
    await expect(grip).toBeVisible();
    const moveBounds = (await grip.boundingBox())!;
    const moveX = moveBounds.x + moveBounds.width / 2;
    const moveY = moveBounds.y + moveBounds.height / 2;
    await page.mouse.move(moveX, moveY);
    await page.mouse.down();
    await page.mouse.move(moveX + 30, moveY + 24);
    await page.mouse.up();
    await expect.poll(async () => Number(await page.getByLabel('X', { exact: true }).inputValue()), { timeout: 3000 }).toBeGreaterThan(0);
    await expect.poll(async () => Number(await page.getByLabel('Y', { exact: true }).inputValue())).toBeGreaterThan(0);
    await expect(page.getByLabel('Ширина')).toHaveValue('48');
    await expect(page.getByLabel('Высота')).toHaveValue('40');
    await page.getByRole('button', { name: 'Отменить', exact: true }).click();

    const east = await screen.locator('[data-resize-handle="e"]').boundingBox();
    expect(east).not.toBeNull();
    const x = east!.x + east!.width / 2;
    const y = east!.y + east!.height / 2;
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x + 24, y);
    await page.mouse.up();
    await expect.poll(async () => Number(await page.getByLabel('Ширина').inputValue())).toBeGreaterThan(48);
    await expect(page.getByLabel('Высота')).toHaveValue('40');
    await expect(page.getByLabel('X', { exact: true })).toHaveValue('0');
    await expect(page.getByLabel('Y', { exact: true })).toHaveValue('0');
  } finally {
    await stop(proc);
  }
});
