import { expect, test } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const { launch } = useBridgeFixture();

test('application inspector checks only the published action and keeps appearance controls editable', async ({ page }) => {
  const bridge = await launch('inspector.json');
  const app = { id: 'winapp.steam', kind: 'application', label: 'Steam' };
  const previews: unknown[] = [];
  try {
    await page.routeWebSocket('**/ws', ws => {
      const server = ws.connectToServer();
      server.onMessage(data => {
        const msg = JSON.parse(String(data));
        if (msg.type === 'hello') msg.payload.mode = 'windows';
        if (msg.type === 'action.catalog') msg.payload.actions.push(app);
        if (msg.type === 'profile.snapshot') {
          msg.payload.profile.version = 3;
          msg.payload.profile.pages[0].widgets = [{
            id: 'steam', kind: 'action', target: app.id, label: app.label,
            x: 20, y: 120, w: 140, h: 140, style: { symbol: 'steam' },
          }];
        }
        ws.send(JSON.stringify(msg));
      });
      ws.onMessage(data => {
        const msg = JSON.parse(String(data));
        if (msg.type !== 'action.preview') return server.send(data);
        previews.push(msg.payload);
        ws.send(JSON.stringify({ ...msg, type: 'action.failed', payload: { message: 'Запуск отклонён' } }));
      });
    });
    await page.goto(bridge.origin + '/studio');
    await pair(page, bridge.studioCode);
    await page.getByRole('region', { name: 'Экран X4 Pro' }).getByRole('button', { name: 'Steam' }).click();
    const props = page.getByRole('complementary', { name: 'Свойства' });
    await expect(props.getByRole('heading', { name: 'Кнопка запуска' })).toBeVisible();
    const check = props.getByRole('button', { name: 'Проверить запуск' });
    await check.click();
    await expect(props.getByRole('alert')).toHaveText('Запуск отклонён');
    expect(previews).toEqual([{ id: app.id, revision: 1 }]);
    await props.getByRole('switch', { name: 'Показывать подпись' }).uncheck();
    await expect(check).toBeDisabled();
    await props.getByRole('tab', { name: 'Вид' }).click();
    await expect(props.getByLabel('Ширина')).toHaveValue('140');
    await props.getByRole('tab', { name: 'Действие' }).click();
    await expect(props.getByRole('switch')).not.toBeChecked();
    await expect(props.getByLabel('Подпись виджета')).toHaveValue('Steam');
  } finally {
    await stop(bridge.proc);
  }
});
