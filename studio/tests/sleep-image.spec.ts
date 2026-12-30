import { execFileSync, spawn } from 'node:child_process';
import { mkdirSync } from 'node:fs';
import type { Page } from '@playwright/test';
import { test, expect } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const { launch } = useBridgeFixture();
test('crop a sleep picture offline without sending it or modifying the profile', async ({page}) => {
  const b = await launch('sleep.json');
  try {
    await page.goto(b.origin + '/studio');
    await pair(page, b.studioCode);
    await page.getByRole('button', {name:'Устройства'}).click();
    const file = page.getByLabel('Фото для экрана сна');
    await expect(file).toBeAttached({timeout:3000});
    await selectPicture(page);
    const preview = page.getByLabel('Предпросмотр заставки');
    await expect(preview).toBeVisible();
    const sample = () => preview.evaluate((el:HTMLCanvasElement) => {
      const c = el.getContext('2d')!;
      return [el.width,el.height,c.getImageData(10,10,1,1).data[0],c.getImageData(470,10,1,1).data[0]];
    });
    await expect.poll(sample).toEqual([480,800,0,255]);
    await page.getByLabel('По горизонтали').press('End');
    await expect.poll(sample).toEqual([480,800,255,255]);
    await expect(page.getByRole('button',{name:'Отправить на ридер'})).toBeDisabled();
    await file.setInputFiles({name:'broken.png', mimeType:'image/png', buffer:Buffer.from('bad')});
    await expect(page.getByRole('alert')).toContainText('PNG');
  } finally { await stop(b.proc); }
});

async function selectPicture(page: Page, gray = false) {
    const file = page.getByLabel('Фото для экрана сна');
    const png = await page.evaluate(gray => {
      const canvas = document.createElement('canvas');
      canvas.width = 120; canvas.height = 60;
      const ctx = canvas.getContext('2d')!;
      ctx.fillStyle = gray ? '#404040' : '#000';
      ctx.fillRect(0,0,60,60);
      if (gray) {
        ctx.fillStyle = '#bfbfbf';
        ctx.fillRect(60,0,60,60);
      }
      return canvas.toDataURL().split(',')[1];
    }, gray);
    await file.setInputFiles({name:'sleep.png', mimeType:'image/png', buffer:Buffer.from(png,'base64')});
}

test('sends portrait pixels over WSS, receives SD confirmation and resets', async ({page}, info) => {
  mkdirSync(info.outputDir, {recursive:true});
  const exe = info.outputPath(process.platform === 'win32' ? 'peer.exe' : 'peer');
  const cert = info.outputPath('server.pem'), key = info.outputPath('key.pem');
  execFileSync('go', ['build', '-o', exe, 'studio/tests/fixtures/testdata/lan_peer.go'], {cwd:'..'});
  execFileSync(exe, ['cert', cert, key]);
  const b = await launch('picture.json','0',undefined,
    ['--device-listen','127.0.0.1:0','--device-tls-cert',cert,'--device-tls-key',key]);
  let peer: ReturnType<typeof spawn> | undefined;
  let sent = '';
  page.on('websocket', socket => socket.on('framesent', ({payload}) => {
    const frame = JSON.parse(String(payload));
    if (frame.type === 'sleep.set') sent = frame.payload.bits;
  }));
  try {
    await page.goto(b.origin + '/studio');
    await pair(page,b.studioCode);
    await page.getByRole('button',{name:'Устройства'}).click();
    await page.getByRole('button',{name:'Новый код'}).click();
    peer = spawn(exe,['picture',cert,b.deviceUrl],{stdio:['pipe','ignore','inherit']});
    peer.stdin!.end((await page.getByLabel('Код LAN').textContent())+'\n');
    await expect(page.getByText('Устройство на связи')).toBeVisible();
    await page.getByLabel('Режим E-Ink').selectOption('2', {timeout: 4000});
    await page.getByRole('button',{name:'Сохранить режим'}).click();
    await expect(page.getByText('Режим сохранён на ридере')).toBeVisible();
    await page.getByRole('button',{name:'Очистить экран'}).click();
    await expect(page.getByText('Ридер принял запрос очистки')).toBeVisible();
    await page.getByLabel('Автосон через').selectOption('custom', {timeout: 3000});
    await page.getByLabel('Количество минут').fill('1441');
    await expect(page.getByRole('button', {name:'Сохранить настройки сна'})).toBeDisabled();
    await page.getByLabel('Количество минут').fill('17');
    await page.getByLabel('Не засыпать при зарядке').uncheck();
    await page.getByRole('button', {name:'Сохранить настройки сна'}).click();
    await expect(page.getByText('Настройки сна сохранены на microSD')).toBeVisible();
    await selectPicture(page, true);
    const contrast = page.getByRole('slider', {name:/Контраст/});
    await expect(contrast).toHaveValue('100');
    const preview = page.getByLabel('Предпросмотр заставки');
    const blackCounts = () => preview.evaluate((el:HTMLCanvasElement) =>
      [0,476].map(x => el.getContext('2d')!.getImageData(x,0,4,4).data
        .filter((value,i) => i % 4 === 0 && value === 0).length));
    await expect.poll(blackCounts).toEqual([12,4]);
    await contrast.press('Home');
    await expect.poll(blackCounts).toEqual([8,8]);
    await selectPicture(page, true);
    await expect(contrast).toHaveValue('100');
    await expect.poll(blackCounts).toEqual([12,4]);
    await contrast.press('End');
    await expect.poll(blackCounts).toEqual([16,0]);
    const pixels = await preview.evaluate((el:HTMLCanvasElement) => {
      const data = el.getContext('2d')!.getImageData(0,0,480,800).data;
      const bytes = new Uint8Array(48000);
      for (let i = 0; i < data.length; i += 4) {
        if (data[i] === 0) bytes[i >> 5] |= 128 >> ((i >> 2) % 8);
      }
      return btoa(String.fromCharCode(...bytes));
    });
    await page.getByRole('button',{name:'Отправить на ридер'}).click();
    await expect(page.getByText('Заставка сохранена на ридере')).toBeVisible();
    expect(sent).toBe(pixels);
    await page.getByRole('button',{name:'Вернуть стандартную заставку'}).click();
    await expect(page.getByText('Восстановлена стандартная заставка')).toBeVisible();
  } finally {
    if (peer) await stop(peer);
    await stop(b.proc);
  }
});
