import { expect, test } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const { launch } = useBridgeFixture();

test('uses editor shortcuts without intercepting text fields or dialogs', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('editor-keys.json');
  try {
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    const screen = page.getByRole('region', { name: 'Экран X4 Pro' });
    const widgets = screen.getByRole('button', { name: 'Процессор', exact: true });
    await widgets.click();
    await page.keyboard.press('Control+d');
    await expect(widgets).toHaveCount(2);
    await page.keyboard.press('Meta+z');
    await expect(widgets).toHaveCount(1);
    await page.keyboard.press('Meta+Shift+z');
    await expect(widgets).toHaveCount(2);

    const label = page.getByLabel('Подпись виджета');
    const widgetCount = await screen.getByRole('button').count();
    await label.focus();
    await label.evaluate((input: HTMLInputElement) => input.setSelectionRange(0, 0));
    await page.keyboard.press('Delete');
    await expect(label).toHaveValue('роцессор');
    await page.keyboard.press('Control+d');
    await expect(screen.getByRole('button')).toHaveCount(widgetCount);
    await label.fill('Процессор');
    await expect(widgets).toHaveCount(2);

    await page.getByRole('button', { name: 'Устройства', exact: true }).click();
    await expect(page.getByRole('dialog')).toBeVisible();
    await page.keyboard.press('Delete');
    await page.keyboard.press('Control+z');
    await page.keyboard.press('Escape');
    await expect(widgets).toHaveCount(2);

    await widgets.nth(1).focus();
    await page.keyboard.press('Delete');
    await expect(widgets).toHaveCount(1);
    await page.keyboard.press('Control+z');
    await expect(widgets).toHaveCount(2);
    await page.keyboard.press('Control+y');
    await expect(widgets).toHaveCount(1);
  } finally {
    await stop(proc);
  }
});

test('copies a widget to another page with its settings and undoes the paste', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('widget-clipboard.json');
  try {
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    await page.getByRole('button', { name: 'Добавить страницу' }).click();
    await page.getByLabel('Название страницы').fill('Источник');
    await page.getByRole('button', { name: 'Показатель', exact: true }).click();
    await page.getByLabel('Подпись виджета').fill('Свободное место');
    await page.getByLabel('Источник данных').selectOption('disk.system.free.gib');
    for (const [label, value] of [['Размер шрифта, px', '28'], ['Ширина', '180'], ['X', '40']]) {
      const field = page.getByLabel(label, { exact: true });
      await field.fill(value);
      await field.press('Enter');
    }

    const screen = page.getByRole('region', { name: 'Экран X4 Pro' });
    const tile = screen.getByRole('button', { name: 'Свободное место', exact: true });
    await tile.click();
    await page.keyboard.press('Control+c');
    await page.getByRole('button', { name: 'Добавить страницу' }).click();
    await page.keyboard.press('Meta+v');
    await expect(tile).toHaveCount(1, { timeout: 5000 });
    await expect(page.getByLabel('Источник данных')).toHaveValue('disk.system.free.gib');
    await expect(page.getByLabel('Размер шрифта, px')).toHaveValue('28');
    await expect(page.getByLabel('Ширина')).toHaveValue('180');
    await expect(page.getByLabel('X', { exact: true })).toHaveValue('40');

    await page.keyboard.press('Control+z');
    await expect(tile).toHaveCount(0);
    await page.keyboard.press('Control+y');
    await expect(tile).toHaveCount(1);
    await tile.click();
    await page.getByLabel('Подпись виджета').fill('Копия');
    const y = page.getByLabel('Y', { exact: true });
    await y.fill('600');
    await y.press('Enter');
    await page.getByRole('button', { name: 'Копировать виджет' }).click();
    await expect(page.getByText('Виджет скопирован')).toBeVisible();
    await page.getByLabel('Ориентация').selectOption('landscape');
    await page.getByRole('button', { name: 'Источник', exact: true }).click();
    await expect(tile).toHaveCount(1);
    await page.getByRole('button', { name: 'Вставить виджет' }).click();
    await expect(screen.getByRole('button', { name: 'Копия', exact: true })).toHaveCount(1);
    await expect(y).toHaveValue('368');
    await page.getByRole('button', { name: 'Отправить на ридер' }).click();
    await expect(page.getByText('Опубликована ревизия 2')).toBeVisible();
  } finally {
    await stop(proc);
  }
});

test('disables pasting a page link when its destination was deleted', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('widget-clipboard-target.json');
  try {
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    const addPage = page.getByRole('button', { name: 'Добавить страницу' });
    await addPage.click();
    await page.getByLabel('Название страницы').fill('Назначение');
    await addPage.click();
    await page.getByLabel('Название страницы').fill('Источник');
    await page.getByRole('button', { name: 'Переход', exact: true }).click();
    await page.getByLabel('Целевая страница').selectOption({ label: 'Назначение' });
    await page.getByRole('button', { name: 'Копировать виджет' }).click();

    await page.getByRole('button', { name: 'Назначение', exact: true }).click();
    const paste = page.getByRole('button', { name: 'Вставить виджет' });
    await expect(paste).toBeEnabled();
    await page.getByRole('button', { name: 'Удалить страницу' }).click();
    await expect(paste).toBeDisabled();
    await page.getByRole('button', { name: 'Отменить', exact: true }).click();
    await expect(paste).toBeEnabled();
    await paste.click();
    await expect(page.getByLabel('Целевая страница').locator('option:checked')).toHaveText('Назначение');
  } finally {
    await stop(proc);
  }
});

test('snaps a drag to the grid and undoes the entire gesture in one step', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('drag.json');
  try {
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    await page.getByRole('button', { name: 'Добавить страницу' }).click();
    await page.getByRole('button', { name: 'Текст', exact: true }).click();

    const screen = page.getByRole('region', { name: 'Экран X4 Pro' });
    const tile = screen.getByRole('button', { name: 'Текст', exact: true });
    const x = page.getByLabel('X', { exact: true });
    const y = page.getByLabel('Y', { exact: true });
    const snap = page.getByRole('button', { name: 'Сетка 8 px' });
    await snap.click();
    await expect(snap).toHaveAttribute('aria-pressed', 'true');

    await tile.click();
    await expect(y).toHaveValue('98');
    const screenBounds = (await screen.boundingBox())!;
    const tileBounds = (await tile.boundingBox())!;
    const startX = tileBounds.x + tileBounds.width / 2;
    const startY = tileBounds.y + tileBounds.height / 2;
    await page.mouse.move(startX, startY);
    await page.mouse.down();
    await page.mouse.move(startX + 19 * screenBounds.width / 480, startY + 27 * screenBounds.height / 800, { steps: 7 });
    await page.mouse.up();

    await expect(x).toHaveValue('48');
    await expect(y).toHaveValue('128');
    await page.getByRole('button', { name: 'Отменить', exact: true }).click();
    await expect(x).toHaveValue('32');
    await expect(y).toHaveValue('98');
    await page.getByRole('button', { name: 'Повторить', exact: true }).click();
    await expect(x).toHaveValue('48');
    await expect(y).toHaveValue('128');

    await page.getByRole('button', { name: 'Отменить', exact: true }).click();
    await x.fill('31');
    await x.press('Enter');
    await expect(x).toHaveValue('31');
    await expect(page.getByRole('button', { name: 'Повторить', exact: true })).toBeDisabled();
  } finally {
    await stop(proc);
  }
});

test('duplicates a widget, aligns it and publishes layer order to an independently paired simulator', async ({ browser }) => {
  const { proc, origin, studioCode, deviceCode } = await launch('layers.json');
  try {
    const studio = await browser.newPage();
    const simulator = await browser.newPage();
    try {
      await studio.goto(origin + '/studio');
      await simulator.goto(origin + '/simulator');
      await pair(studio, studioCode);
      await pair(simulator, deviceCode);
      await studio.getByRole('button', { name: 'Добавить страницу' }).click();
      await studio.getByLabel('Название страницы').fill('Слои');
      await studio.getByRole('button', { name: 'Действие', exact: true }).click();
      await studio.getByLabel('Подпись виджета').fill('Исходная команда');
      await studio.getByLabel('Ширина').fill('240');
      await studio.getByRole('button', { name: 'Дублировать виджет' }).click();

      const layers = studio.getByRole('group', { name: 'Слои страницы' });
      await expect(layers.getByRole('button')).toHaveText(['Исходная команда', 'Исходная команда']);
      await expect(studio.getByLabel('Ширина')).toHaveValue('240');
      await studio.getByLabel('Подпись виджета').fill('Копия команды');
      await expect(layers.getByRole('button')).toHaveText(['Копия команды', 'Исходная команда']);

      await studio.getByRole('button', { name: 'Справа, к правому краю' }).click();
      await studio.getByRole('button', { name: 'Центр по вертикали' }).click();
      await expect(studio.getByLabel('X', { exact: true })).toHaveValue('240');
      await expect(studio.getByLabel('Y', { exact: true })).toHaveValue('364');
      await studio.getByRole('button', { name: 'На слой назад' }).click();
      await expect(layers.getByRole('button')).toHaveText(['Исходная команда', 'Копия команды']);
      await expect(studio.getByRole('button', { name: 'На слой назад' })).toBeDisabled();
      await studio.getByRole('button', { name: 'Отменить', exact: true }).click();
      await expect(layers.getByRole('button')).toHaveText(['Копия команды', 'Исходная команда']);
      await studio.getByRole('button', { name: 'Повторить', exact: true }).click();

      await studio.getByLabel('Нажатие').selectOption('home.short');
      await studio.getByLabel('Назначение').selectOption({ label: 'Слои' });
      await studio.getByRole('button', { name: 'Отправить на ридер' }).click();
      await expect(studio.getByText('Опубликована ревизия 2')).toBeVisible();
      await expect(studio.getByRole('button', { name: 'Отменить', exact: true })).toBeDisabled();
      await expect(studio.getByRole('button', { name: 'Повторить', exact: true })).toBeDisabled();

      const screen = simulator.getByRole('region', { name: 'Экран X4 Pro' });
      await expect(screen.getByRole('button', { name: 'Проверить отклик' })).toBeEnabled();
      await simulator.getByRole('button', { name: 'Home', exact: true }).press('Space');
      await expect(screen.getByRole('button')).toHaveCount(2);
      await expect(screen.getByRole('button').nth(0)).toHaveAccessibleName('Копия команды');
      await expect(screen.getByRole('button').nth(1)).toHaveAccessibleName('Исходная команда');
      const bounds = (await screen.boundingBox())!;
      const copied = screen.getByRole('button', { name: 'Копия команды' });
      await expect.poll(async () => (await copied.boundingBox())!.x - bounds.x).toBeCloseTo(bounds.width / 2, 0);
      await copied.click();
      await expect(simulator.getByText('Bridge ответил')).toBeVisible();
    } finally {
      await Promise.all([studio.close(), simulator.close()]);
    }
  } finally {
    await stop(proc);
  }
});

for (const interruption of ['after saving', 'before saving', 'during a concurrent publication'] as const) {
  test(`recovers a profile after the connection drops ${interruption}`, async ({ page }) => {
    const { proc, origin, studioCode } = await launch(`interrupted-publish-${interruption}.json`);
    const saved = interruption === 'after saving';
    const conflict = interruption === 'during a concurrent publication';
    let interrupt = true;
    let pendingClose: (() => Promise<void>) | undefined;
    try {
      await page.routeWebSocket('**/ws', route => {
        const server = route.connectToServer();
        route.onMessage(message => {
          if (interrupt && !saved && JSON.parse(String(message)).type === 'profile.update') {
            interrupt = false;
            if (conflict) pendingClose = () => route.close();
            else void route.close();
            return;
          }
          server.send(message);
        });
        server.onMessage(message => {
          if (interrupt && saved && JSON.parse(String(message)).type === 'profile.saved') {
            interrupt = false;
            void route.close();
            return;
          }
          route.send(message);
        });
      });
      await page.goto(origin + '/studio');
      await pair(page, studioCode);
      await page.getByLabel('Название профиля').fill('Рабочий мониторинг');
      await page.getByRole('button', { name: 'Текст', exact: true }).click();
      await page.getByLabel('Подпись виджета').fill('Контрольный блок');
      const positionY = page.getByLabel('Y', { exact: true });
      await positionY.fill('670');
      await positionY.press('Enter');
      await page.getByRole('region', { name: 'Экран X4 Pro' })
        .getByRole('button', { name: 'Процессор', exact: true }).click({ timeout: 5000 });
      const fontSize = page.getByLabel('Размер шрифта, px');
      await fontSize.fill('28');
      await fontSize.press('Enter');
      const publish = page.getByRole('button', { name: 'Отправить на ридер', exact: true });
      await publish.click();
      if (conflict) {
        await expect.poll(() => !!pendingClose).toBe(true);
        const [other] = await Promise.all([
          page.waitForEvent('popup'),
          page.evaluate(() => { window.open('/studio'); }),
        ]);
        try {
          await other.getByLabel('Название профиля').fill('Изменения из второй Studio');
          await other.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
          await expect(other.getByText('Опубликована ревизия 2', { exact: true })).toBeVisible();
        } finally {
          await other.close();
        }
        await pendingClose!();
        await expect(page.getByText('В Bridge есть новая ревизия')).toBeVisible();
        await expect(page.getByRole('alert')).toHaveText(/Связь прервалась/);
        await expect(publish).toBeDisabled();
        await expect(fontSize).toHaveValue('28');
        return;
      }
      if (!saved) {
        await expect(page.getByRole('alert')).toHaveText(/Связь прервалась/);
        await expect(publish).toBeEnabled();
        await expect(fontSize).toHaveValue('28');
        await publish.click();
      }
      await expect(page.getByText('Опубликована ревизия 2', { exact: true })).toBeVisible({ timeout: 5000 });
      await expect(page.getByRole('button', { name: 'Загрузить ревизию Bridge' })).toHaveCount(0);
      await expect(publish).toBeDisabled();
      await expect(fontSize).toHaveValue('28');
    } finally {
      await stop(proc);
    }
  });
}

test('discards redo when a different Bridge supplies the same revision number', async ({ page }) => {
  const initial = await launch('redo-initial.json');
  let replacement: Awaited<ReturnType<typeof launch>> | undefined;
  try {
    await page.goto(initial.origin + '/studio');
    await pair(page, initial.studioCode);

    const title = page.getByLabel('Название профиля');
    const undo = page.getByRole('button', { name: 'Отменить', exact: true });
    const redo = page.getByRole('button', { name: 'Повторить', exact: true });
    const publish = page.getByRole('button', { name: 'Отправить на ридер' });
    await title.fill('Черновик первой сессии');
    await undo.click();
    await expect(title).toHaveValue('Рабочий профиль');
    await expect(publish).toBeDisabled();
    await expect(redo).toBeEnabled();

    await stop(initial.proc);
    replacement = await launch('redo-replacement.json', new URL(initial.origin).port);
    await pair(page, replacement.studioCode);
    await expect(title).toHaveValue('Рабочий профиль');
    await expect(page.getByText('Ревизия 1', { exact: true })).toBeVisible();
    await expect(redo).toBeDisabled();
    await expect(publish).toBeDisabled();
  } finally {
    await stop(initial.proc);
    if (replacement) await stop(replacement.proc);
  }
});

test('uses the configured grid step and shows a coincident guide only during a drag', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('grid-guides.json');
  try {
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    await page.getByRole('button', { name: 'Добавить страницу' }).click();
    const addText = page.getByRole('button', { name: 'Текст', exact: true });
    await addText.click();
    await page.getByLabel('Подпись виджета').fill('Опорный');
    await page.getByLabel('X', { exact: true }).fill('64');
    await page.getByLabel('Y', { exact: true }).fill('200');
    await addText.click();
    await page.getByLabel('Шаг сетки').selectOption('16', { timeout: 2500 });
    await page.getByRole('button', { name: 'Сетка 16 px' }).click();

    const screen = page.getByRole('region', { name: 'Экран X4 Pro' });
    const bounds = (await screen.boundingBox())!;
    const widget = (await screen.getByRole('button', { name: 'Текст', exact: true }).boundingBox())!;
    const x = widget.x + widget.width / 2;
    const y = widget.y + widget.height / 2;
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x + 25 * bounds.width / 480, y, { steps: 8 });

    const guide = screen.locator('[data-guide-axis="x"][data-guide-position="64"]');
    await expect(guide).toBeVisible();
    await page.mouse.up();
    await expect(guide).toHaveCount(0);
    await expect(page.getByLabel('X', { exact: true })).toHaveValue('64');
  } finally {
    await stop(proc);
  }
});
