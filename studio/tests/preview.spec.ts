import { expect, test } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const { launch } = useBridgeFixture();

test('previews a draft and explicitly confirms an action on the published revision', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('studio-preview.json');
  const launched: Array<{ id: string; revision: number }> = [];
  page.on('websocket', socket => {
    socket.on('framesent', frame => {
      if (typeof frame.payload !== 'string') return;
      const data = JSON.parse(frame.payload);
      if (data.type === 'action.preview') launched.push(data.payload);
    });
  });
  try {
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    const canvas = page.getByRole('region', { name: 'Экран X4 Pro' });
    await canvas.getByRole('button', { name: 'Открыть вторую страницу' }).click();
    await page.getByLabel('Подпись виджета').fill('Переход из черновика');
    await page.getByRole('button', { name: 'Предпросмотр', exact: true }).click({ timeout: 2400 });
    await expect(page.getByRole('button', { name: 'Вернуться к редактору' })).toBeFocused();
    await canvas.getByRole('button', { name: 'Переход из черновика' }).click();
    await expect(canvas.getByText('Управление', { exact: true })).toBeVisible();
    await expect(canvas.getByRole('button', { name: 'Проверить отклик' })).toBeDisabled();
    expect(launched).toEqual([]);

    await page.getByRole('button', { name: 'Вернуться к редактору' }).click();
    await expect(page.getByRole('button', { name: 'Предпросмотр', exact: true })).toBeFocused();
    await expect(page.getByLabel('Подпись виджета')).toHaveValue('Переход из черновика');
    await page.getByRole('button', { name: 'Отправить на ридер', exact: true }).click();
    await expect(page.getByText('Опубликована ревизия 2')).toBeVisible();

    await page.getByRole('button', { name: 'Предпросмотр', exact: true }).click();
    await page.getByRole('button', { name: 'Правая кнопка', exact: true }).press('Space');
    await expect(canvas.getByText('Управление', { exact: true })).toBeVisible();
    const command = canvas.getByRole('button', { name: 'Проверить отклик' });
    await command.click();
    const confirmation = page.getByRole('group', { name: 'Подтверждение запуска' });
    await expect(confirmation).toBeVisible();
    expect(launched).toEqual([]);
    await confirmation.getByRole('button', { name: 'Отмена' }).click();
    await expect(confirmation).toHaveCount(0);

    await command.click();
    await confirmation.getByRole('button', { name: 'Запустить' }).click();
    await expect(page.getByText('Bridge ответил', { exact: true })).toBeVisible();
    expect(launched).toEqual([{ id: 'demo.ping', revision: 2 }]);
  } finally {
    await stop(proc);
  }
});

test('keeps an accepted preview action running and shows its result across mode changes', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('studio-preview-result.json');
  let deliverResult: (() => void) | undefined;
  try {
    await page.routeWebSocket('**/ws', route => {
      const server = route.connectToServer();
      server.onMessage(message => {
        if (JSON.parse(String(message)).type === 'action.completed') {
          deliverResult = () => route.send(message);
        } else {
          route.send(message);
        }
      });
    });
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    await page.getByRole('button', { name: 'Предпросмотр', exact: true }).click();
    const command = page.getByRole('region', { name: 'Экран X4 Pro' })
      .getByRole('button', { name: 'Проверить отклик' });
    await command.click();
    await page.getByRole('button', { name: 'Запустить', exact: true }).click();
    await expect.poll(() => Boolean(deliverResult)).toBe(true);
    await expect(page.getByText('Выполняется…', { exact: true })).toBeVisible();
    await page.getByRole('button', { name: 'Вернуться к редактору' }).click();
    await page.getByRole('button', { name: 'Предпросмотр', exact: true }).click();
    await expect(page.getByText('Выполняется…', { exact: true })).toBeVisible({ timeout: 2000 });
    await expect(command).toBeDisabled();
    deliverResult?.();
    await expect(page.getByText('Bridge ответил', { exact: true })).toBeVisible();
  } finally {
    await stop(proc);
  }
});

test('shows script output and the exit code for a failed local preview', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('studio-script-output.json');
  try {
    await page.routeWebSocket('**/ws', route => {
      const server = route.connectToServer();
      server.onMessage(message => {
        const frame = JSON.parse(String(message));
        if (frame.type === 'action.completed') {
          frame.type = 'action.failed';
          frame.payload.message = 'Действие не выполнено';
          frame.payload.script = { stdout: '<b>Отчёт</b>\n', stderr: 'Диагностика\n', exitCode: 7, truncated: true };
          route.send(JSON.stringify(frame));
        } else {
          route.send(message);
        }
      });
    });
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    await page.getByRole('button', { name: 'Предпросмотр', exact: true }).click();
    await page.getByRole('region', { name: 'Экран X4 Pro' }).getByRole('button', { name: 'Проверить отклик' }).click();
    await page.getByRole('button', { name: 'Запустить', exact: true }).click();
    await expect(page.getByRole('alert')).toHaveText('Действие не выполнено');
    const report = page.getByLabel('Вывод сценария');
    await expect(report.getByText('Код завершения 7')).toBeVisible();
    await expect(report.getByText('<b>Отчёт</b>', { exact: true })).toBeVisible();
    await expect(report.getByText('Диагностика', { exact: true })).toBeVisible();
    await expect(report.getByText('Показана часть вывода')).toBeVisible();
  } finally {
    await stop(proc);
  }
});

test('cancels the same running script after returning to preview', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('studio-script-cancel.json');
  let launchId = '';
  let cancelledId = '';
  let finish: (() => void) | undefined;
  try {
    await page.routeWebSocket('**/ws', route => {
      const server = route.connectToServer();
      route.onMessage(message => {
        const frame = JSON.parse(String(message));
        if (frame.type === 'action.preview') launchId = frame.requestId;
        if (frame.type === 'script.cancel') {
          cancelledId = frame.payload.requestId;
          route.send(JSON.stringify({ ...frame, type: 'script.cancel.accepted' }));
        } else {
          server.send(message);
        }
      });
      server.onMessage(message => {
        const frame = JSON.parse(String(message));
        if (frame.type === 'action.catalog') {
          frame.payload.actions.find((action: { id: string }) => action.id === 'demo.ping').kind = 'script';
          route.send(JSON.stringify(frame));
        } else if (frame.type === 'action.completed') {
          frame.type = 'action.failed';
          frame.payload.message = 'Сценарий остановлен';
          frame.payload.script = { stdout: 'Начало сценария', stderr: '', truncated: false };
          finish = () => route.send(JSON.stringify(frame));
        } else {
          route.send(message);
        }
      });
    });
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    await page.getByRole('button', { name: 'Предпросмотр', exact: true }).click();
    await page.getByRole('region', { name: 'Экран X4 Pro' }).getByRole('button', { name: 'Проверить отклик' }).click();
    await page.getByRole('button', { name: 'Запустить', exact: true }).click();
    await expect.poll(() => Boolean(finish)).toBe(true);
    await page.getByRole('button', { name: 'Вернуться к редактору' }).click();
    await page.getByRole('button', { name: 'Предпросмотр', exact: true }).click();
    await page.getByRole('button', { name: 'Остановить сценарий', exact: true }).click();
    await expect(page.getByRole('button', { name: 'Останавливается…' })).toBeDisabled();
    await expect.poll(() => cancelledId).toBe(launchId);
    finish?.();
    await expect(page.getByRole('alert')).toHaveText('Сценарий остановлен');
    await expect(page.getByLabel('Вывод сценария').getByText('Начало сценария')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Остановить сценарий' })).toHaveCount(0);
  } finally {
    await stop(proc);
  }
});
