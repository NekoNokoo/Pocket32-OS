import { test, expect } from '@playwright/test';
import { useBridgeFixture, stop, pair } from './bridgeFixture';
const {launch}=useBridgeFixture();

test('reader status, navigation and assignment are accessible from the workspace', async ({page})=>{
  const host=await launch('flow.json');
  try {
    await page.routeWebSocket('**/ws',ws=>{
      const server=ws.connectToServer();
      server.onMessage(data=>{
        const msg=JSON.parse(String(data));
        if(msg.type==='hello') msg.payload.mode='windows';
        ws.send(JSON.stringify(msg));
      });
    });
    await page.goto(host.origin+'/studio');
    await pair(page,host.studioCode);
    await expect(page.getByText('X4 Pro · LAN выключен')).toBeVisible({timeout:3000});
    await page.getByRole('button',{name:'Устройства'}).click();
    await page.getByText('Настроить часы ридера').click({timeout:2000});
    await expect.poll(async () => {
      const stamp = new Date().toISOString().replace(/[-T:]/g,'').slice(0,12);
      return (await page.getByLabel('Время для ввода на ридере').textContent()) === stamp;
    }).toBe(true);
    await page.keyboard.press('Escape');
    await page.getByRole('button',{name:'Как начать'}).click();
    await page.getByRole('dialog').getByRole('button',{name:'Выбрать шаблон'}).click();
    const search=page.getByRole('searchbox',{name:'Поиск шаблона'});
    await search.fill('полный');
    await expect(page.locator('article')).toHaveCount(1);
    await page.locator('article').filter({hasText:'Полный комплект'}).getByText('Создать профиль').click();
    const pages=page.getByLabel('Страница на холсте');
    await expect(pages).toHaveValue('0');
    await page.getByRole('button',{name:'На страницу вперёд'}).click();
    await expect(pages).toHaveValue('1');
    await pages.selectOption('4');
    await page.getByRole('button',{name:'Настроить плитку «Программа 4»'}).click();
    await expect(page.getByRole('dialog',{name:/Программа 4/})).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(page.getByRole('button',{name:'Отправить на ридер',exact:true})).toBeEnabled();
    expect(await page.evaluate(()=>window.dispatchEvent(new Event('beforeunload',{cancelable:true})))).toBe(false);
  } finally {await stop(host.proc)}
});
