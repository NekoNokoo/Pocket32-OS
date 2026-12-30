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
    await page.getByRole('button', {name:'Настройки',exact:true}).click();
    await page.getByRole('dialog').getByRole('button',{name:'Заставка'}).click();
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
    await expect(page.getByRole('button',{name:'Отправить заставку'})).toBeDisabled();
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
    await page.keyboard.press('Escape');
    await page.getByRole('button',{name:'Настройки',exact:true}).click();
    await page.getByRole('button',{name:/Скорость.*300/}).click({timeout:4000});
    await page.getByRole('button',{name:'Сохранить на ридере'}).click();
    await expect(page.getByText('Режим сохранён на ридере')).toBeVisible();
    await page.getByRole('button',{name:'Очистить сейчас'}).click();
    await expect(page.getByText('Ридер принял запрос очистки')).toBeVisible();
    await page.getByRole('button',{name:'Сон и питание'}).click();
    await page.getByLabel('Автосон через').selectOption('custom', {timeout: 3000});
    await page.getByLabel('Количество минут').fill('1441');
    await expect(page.getByRole('button', {name:'Сохранить настройки сна'})).toBeDisabled();
    await page.getByLabel('Количество минут').fill('17');
    await page.getByLabel('Не засыпать при зарядке').uncheck();
    await page.getByRole('button', {name:'Сохранить настройки сна'}).click();
    await expect(page.getByText('Настройки сна сохранены на microSD')).toBeVisible();
    await page.getByRole('dialog').getByRole('button',{name:'Заставка'}).click();
    await selectPicture(page, true);
    await page.getByRole('button',{name:'Свет и детали',exact:true}).click();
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
    await page.getByRole('button',{name:'Отправить заставку'}).click();
    await expect(page.getByText('Заставка сохранена на ридере')).toBeVisible();
    expect(sent).toBe(pixels);
    await page.getByRole('button',{name:'Вернуть стандартную заставку'}).click();
    await expect(page.getByText('Восстановлена стандартная заставка')).toBeVisible();
  } finally {
    if (peer) await stop(peer);
    await stop(b.proc);
  }
});

test('edits the crop with the pointer and adjusts a tone curve without changing the source', async ({page}) => {
  const b = await launch('photo-tools.json');
  try {
    await page.goto(b.origin + '/studio');
    await pair(page,b.studioCode);
    await page.getByRole('button',{name:'Настройки',exact:true}).click();
    await page.getByRole('dialog').getByRole('button',{name:'Заставка'}).click();
    await selectPicture(page,true);
    const canvas = page.getByLabel('Предпросмотр заставки');
    const ink = () => canvas.evaluate((el:HTMLCanvasElement) =>
      [0,476].map(x => el.getContext('2d')!.getImageData(x,0,4,4).data.filter((v,i)=>i%4===0 && !v).length));
    await expect.poll(ink).toEqual([12,4]);
    await canvas.hover();
    await page.mouse.wheel(0,-120);
    await expect(page.getByRole('slider',{name:'Масштаб'})).not.toHaveValue('1',{timeout:2000});
    const box=(await canvas.boundingBox())!;
    await page.mouse.move(box.x+box.width/2,box.y+40);
    await page.mouse.down();
    await page.mouse.move(box.x+box.width*.8,box.y+40);
    await page.mouse.up();
    expect(Number(await page.getByLabel('По горизонтали').inputValue())).toBeLessThan(50);
    const button = (name:string) => page.getByRole('button',{name,exact:true});
    await button('По центру').click();
    await button('Отразить по горизонтали').click();
    await expect.poll(ink).toEqual([4,12]);
    await button('Повернуть вправо').click();
    await expect.poll(ink).toEqual([4,4]);
    await button('Сбросить всё').click();
    await expect.poll(ink).toEqual([12,4]);
    await button('Кривая').click();
    const plot=page.getByLabel('Кривая яркости',{exact:true});
    const r=(await plot.boundingBox())!;
    await plot.click({position:{x:r.width*.25,y:r.height*.35}});
    await expect.poll(async()=> (await ink())[0]).toBeLessThan(9);
    if (process.env.UX_SCREEN) await page.screenshot({path:'../out/photo/curve.png'});
    await button('Сбросить кривую').click();
    await expect.poll(ink).toEqual([12,4]);
    await page.setViewportSize({width:1366,height:768});
    await button('Свет и детали').click();
    if (process.env.UX_SCREEN) await page.screenshot({path:'../out/photo/light.png'});
    await page.getByRole('slider',{name:'Тени',exact:true}).press('End');
    await expect.poll(async()=> (await ink())[0]).toBeLessThan(12);
    await button('Сбросить всё').click();
    await expect.poll(ink).toEqual([12,4]);
  } finally { await stop(b.proc); }
});
