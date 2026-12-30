import preview from '../../protocol/testdata/app-preview.json' with { type: 'json' };
import { expect, test } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';
import type { Profile } from '../../protocol/types';

const { launch } = useBridgeFixture();

test('adds a Windows application, publishes only its ID and revokes permission', async ({ page }) => {
  const bridge = await launch('apps.json');
  const app = { id: 'winapp.0123456789abcdef0123456789abcdef', label: 'Steam', allowed: false };
  let saved: Profile | undefined;
  try {
    await page.routeWebSocket('**/ws', ws => {
      const server = ws.connectToServer();
      server.onMessage(data => {
        const message = JSON.parse(String(data));
        if (message.type === 'hello') message.payload.mode = 'windows';
        ws.send(JSON.stringify(message));
      });
      ws.onMessage(data => {
        const message = JSON.parse(String(data));
        const send = (type: string, payload: unknown) => ws.send(JSON.stringify({ ...message, type, payload }));
        if (message.type === 'application.launchers') {
          send('application.launchers.result', { items: [app] });
        } else if (['application.allow', 'application.revoke'].includes(message.type)) {
          expect(message.payload).toEqual({ id: app.id });
          app.allowed = message.type === 'application.allow';
          send(app.allowed ? 'application.allowed' : 'application.revoked', message.payload);
        } else {
          if (message.type === 'profile.update') saved = message.payload.profile;
          server.send(data);
        }
      });
    });
    await page.goto(bridge.origin + '/studio');
    await pair(page, bridge.studioCode);
    const add = page.getByRole('button', { name: 'Добавить приложение' });
    await add.click();
    await page.getByLabel('Поиск приложения').fill('Steam');
    await page.getByRole('radio', { name: 'Steam' }).check();
    expect(app.allowed).toBeFalsy();
    await page.getByRole('button', { name: 'Разрешить и добавить Steam' }).click();
    await page.getByRole('button', { name: 'Отправить на ридер' }).click();
    await expect(page.getByText('Опубликована ревизия 2')).toBeVisible();
    expect(saved?.pages[0].widgets.at(-1)).toMatchObject({ kind: 'action', target: app.id, label: app.label });
    await add.click();
    await page.getByRole('radio', { name: 'Steam' }).check();
    await page.getByRole('button', { name: 'Управление приложением' }).click();
    await page.getByRole('button', { name: 'Отозвать доступ' }).click();
    await expect(page.getByText(/Разрешение отозвано/)).toBeVisible();
    expect(app.allowed).toBeFalsy();
  } finally {
    await stop(bridge.proc);
  }
});


test('manual selection stays local, requires consent, edits and removes the saved entry', async ({ page }) => {
  const bridge = await launch('manual.json');
  const requests: { type: string; payload: any }[] = [];
  let cancel = true;
  try {
    await page.routeWebSocket('**/ws', ws => {
      const server = ws.connectToServer();
      server.onMessage(data => {
        const message = JSON.parse(String(data));
        if (message.type === 'hello') message.payload.mode = 'windows';
        ws.send(JSON.stringify(message));
      });
      ws.onMessage(data => {
        const message = JSON.parse(String(data));
        requests.push(message);
        const send = (type: string, payload: unknown) => ws.send(JSON.stringify({ ...message, type, payload }));
        switch (message.type) {
          case 'application.launchers':
            return send('application.launchers.result', { items: [
              { id: preview.id, label: 'Моя игра', allowed: true, saved: true },
            ] });
          case 'application.pick':
            send('application.preview', cancel ? { cancelled: true } : preview);
            cancel = false;
            return;
          case 'application.save': return send('application.allowed', { id: preview.id });
          case 'application.edit':
            return send('application.preview', { ...preview, saved: true, changed: true, signed: true, args: ['--name', '', '--quiet'] });
          case 'application.remove': return send('application.removed', { id: preview.id });
          default: server.send(data);
        }
      });
    });
    await page.goto(bridge.origin + '/studio');
    await pair(page, bridge.studioCode);
    const add = page.getByRole('button', { name: 'Добавить приложение' });
    await add.click();
    const dialog = page.getByRole('dialog');
    const button = (name: string) => dialog.getByRole('button', { name, exact: true });
    const choose = button('Выбрать EXE или LNK');
    await expect(choose).toBeVisible();
    await choose.click();
    await expect(dialog.getByText('Выбор отменён')).toBeVisible();
    await choose.click();
    await expect(dialog.getByText(preview.path, { exact: true })).toBeVisible();
    await expect(dialog.getByText(preview.shortcut, { exact: true })).toBeVisible();
    await expect(dialog.locator('canvas')).toBeVisible();
    const png = await dialog.locator('canvas').evaluate((canvas: HTMLCanvasElement) => canvas.toDataURL('image/png').split(',')[1]);
    await dialog.getByLabel('Изображение значка').setInputFiles({
      name: 'Значок.png', mimeType: 'image/png', buffer: Buffer.from(png, 'base64'),
    });
    await button('Значок программы').click();
    await dialog.getByLabel('Название приложения').fill('Моя игра');
    await dialog.getByLabel('Аргументы запуска').fill('--профиль\nдве части');
    expect(requests.some(r => r.type === 'application.save')).toBe(false);
    await button('Разрешить и добавить').click();
    await page.getByRole('button', { name: 'Отправить на ридер' }).click();
    await expect(page.getByText('Опубликована ревизия 2')).toBeVisible();
    expect(requests.find(r => r.type === 'application.save')?.payload).toEqual({
      token: preview.token, label: 'Моя игра', workingDir: preview.workingDir, args: ['--профиль', 'две части'], icon: preview.icon,
    });
    const profile: Profile = requests.find(r => r.type === 'profile.update')?.payload.profile;
    const widget = profile.pages[0].widgets.at(-1)!;
    expect(widget).toMatchObject({ label: 'Моя игра', target: preview.id, kind: 'action' });
    expect(profile.assets?.[widget.icon!]).toEqual(preview.icon);
    expect(JSON.stringify(profile)).not.toMatch(/\.exe|\.lnk|--профиль|две части|Мои игры|abcdef0123456789abcdef0123456789/);
    await add.click();
    await dialog.getByRole('radio', { name: 'Моя игра' }).check();
    await button('Управление приложением').click();
    await button('Изменить').click();
    await expect(dialog.getByText(/изменился/)).toBeVisible();
    const updates = dialog.getByLabel('Принимать обновления с тем же ключом издателя');
    await expect(updates).toBeChecked();
    await updates.uncheck();
    cancel = true;
    await button('Выбрать другой файл').click();
    await expect(dialog.getByText('Выбор отменён')).toBeVisible();
    expect(requests.filter(r => r.type === 'application.pick').at(-1)?.payload).toEqual({ id: preview.id });
    await button('Без значка').click();
    await button('Разрешить и сохранить').click();
    await expect(dialog).toBeHidden();
    expect(requests.filter(r => r.type === 'application.save').at(-1)?.payload).not.toHaveProperty('icon');
    expect(requests.filter(r => r.type === 'application.save').at(-1)?.payload.strict).toBe(true);
    expect(requests.filter(r => r.type === 'application.save').at(-1)?.payload.args).toEqual(['--name', '', '--quiet']);
    await add.click();
    await dialog.getByRole('radio', { name: 'Моя игра' }).check();
    await button('Управление приложением').click();
    await button('Удалить из каталога').click();
    expect(requests.some(r => r.type === 'application.remove')).toBe(false);
    await button('Подтвердить удаление').click();
    await expect(dialog.getByText(/удалено из каталога/)).toBeVisible();
    expect(requests.find(r => r.type === 'application.remove')?.payload).toEqual({ id: preview.id });
  } finally {
    await stop(bridge.proc);
  }
});

test('assigns a preset tile from draft preview and replaces it from properties', async ({page}) => {
  const bridge=await launch('assign.json');
  let saved:Profile|undefined;
  const calls:string[]=[];
  try {
    await page.routeWebSocket('**/ws',ws=>{
      const server=ws.connectToServer();
      server.onMessage(data=>{
        const msg=JSON.parse(String(data));
        if(msg.type==='hello') msg.payload.mode='windows';
        ws.send(JSON.stringify(msg));
      });
      ws.onMessage(data=>{
        const msg=JSON.parse(String(data));
        const send=(type:string,payload:unknown)=>ws.send(JSON.stringify({...msg,type,payload}));
        calls.push(msg.type);
        if(msg.type==='application.launchers') return send('application.launchers.result',{items:[
          {id:'winapp.steam',label:'Steam',allowed:true},{id:'winapp.ae',label:'After Effects',allowed:false}]});
        if(msg.type==='application.allow')return send('application.allowed',msg.payload);
        if(msg.type==='asset.actionIcon')return send('asset.actionIcon.result',{});
        if(msg.type==='profile.update')saved=msg.payload.profile;
        server.send(data);
      });
    });
    await page.goto(bridge.origin+'/studio');
    await pair(page,bridge.studioCode);
    await page.getByRole('button',{name:'Галерея Dictello',exact:true}).click();
    await page.locator('article').filter({hasText:'Stream Deck'}).getByText('Создать профиль').click();
    await page.getByRole('button',{name:'Предпросмотр',exact:true}).click();
    const screen=page.getByRole('region',{name:'Экран X4 Pro'});
    await screen.getByRole('button',{name:'Программа 4',exact:true}).click({timeout:3000});
    const dialog=page.getByRole('dialog',{name:/Программа 4/});
    await expect(dialog.getByRole('searchbox')).toBeFocused({timeout:2000});
    await dialog.getByRole('radio',{name:'Steam'}).check({timeout:2500});
    await expect(dialog.getByRole('radio',{name:'Steam'})).toBeChecked();
    expect(calls).not.toContain('application.allow');
    await dialog.getByRole('button',{name:'Назначить Steam',exact:true}).click();
    const props=page.getByRole('complementary',{name:'Свойства'});
    await props.getByText('Сменить приложение',{exact:true}).click();
    const picker=page.getByRole('dialog',{name:/Steam/});
    await expect(picker.getByRole('radio',{name:'Steam'})).toBeChecked();
    await picker.getByRole('radio',{name:'After Effects'}).check();
    expect(calls).not.toContain('application.allow');
    await picker.getByRole('button',{name:'Разрешить и назначить After Effects'}).click();
    await expect(screen.getByRole('button',{name:'After Effects'})).toHaveCount(1);
    await page.getByRole('button',{name:'Отправить на ридер',exact:true}).click();
    await expect.poll(()=>saved?.pages[0].widgets[3]?.target).toBe('winapp.ae');
    await expect(page.getByText('Опубликована ревизия 2')).toBeVisible();
    await screen.getByRole('button',{name:'Назначить приложение для «Discord»'}).click();
    await expect(page.getByRole('dialog',{name:/Discord/})).toBeVisible();
    await page.keyboard.press('Escape');
    await page.getByRole('button',{name:'Предпросмотр',exact:true}).click();
    await screen.getByRole('button',{name:'Музыка',exact:true}).click();
    await expect(page.getByRole('dialog',{name:/Музыка/})).toBeVisible();
    expect(calls).not.toContain('action.preview');
    expect(calls).not.toContain('action.execute');
  } finally {await stop(bridge.proc);}
});
