import { test, expect } from '@playwright/test';
import { useBridgeFixture, stop, pair } from './bridgeFixture';
const {launch}=useBridgeFixture();
test('review desktop flow',async({page})=>{
  test.skip(!process.env.UX_SCREEN);
  const {proc,origin,studioCode}=await launch('review.json');
  const shot=async(name:string)=>{
    await page.evaluate(()=>document.fonts.ready);
    await page.screenshot({path:'../out/ux/'+process.env.UX_SCREEN+'-'+name+'.png'});
  };
  try {
    await page.setViewportSize({width:1366,height:768});
    await page.routeWebSocket('**/ws', ws => {
      const server=ws.connectToServer();
      server.onMessage(data=>{
        const msg=JSON.parse(String(data));
        if(msg.type==='hello') msg.payload.mode='windows';
        ws.send(JSON.stringify(msg));
      });
    });
    await page.goto(origin+'/studio');
    await page.getByLabel('Код сопряжения').waitFor();
    await shot('pair');
    await pair(page,studioCode);
    const gallery=page.getByRole('button',{name:'Галерея Dictello'});
    await gallery.waitFor();
    await shot('editor');
    await page.getByRole('button',{name:'Как начать'}).click();
    await shot('guide');
    await page.keyboard.press('Escape');
    await gallery.click();
    const dialog=page.getByRole('dialog');
    await expect(dialog.locator('canvas')).toHaveCount(16);
    await shot('gallery');
    await dialog.locator('article').filter({hasText:'Полный комплект'}).getByText('Создать профиль').click();
    await expect(page.getByLabel('Название профиля')).toHaveValue(/Полный комплект/);
    await expect.poll(() => page.locator('.page-strip canvas').first().evaluate((c: HTMLCanvasElement) =>
      c.getContext('2d')!.getImageData(0,0,480,32).data.some(value => value > 0))).toBe(true);
    await page.getByRole('region',{name:'Экран X4 Pro'}).getByRole('button',{name:'Steam',exact:true}).click();
    await shot('profile');
    await page.getByRole('button',{name:'Устройства',exact:true}).click();
    await page.getByText('LAN-вход выключен').first().waitFor({timeout:1500}).catch(()=>{});
    await page.getByText('Настроить часы ридера').click();
    await expect(page.getByLabel('Время для ввода на ридере')).toHaveText(/^\d{12}$/);
    await shot('devices');
    await page.keyboard.press('Escape');
    await page.setViewportSize({width:1024,height:690});
    await shot('small');
    for (const selector of ['.work-header','.publish-bar']) {
      const height=await page.locator(selector).evaluate(node=>node.getBoundingClientRect().height);
      expect(height).toBeLessThan(72);
    }
  } finally {await stop(proc)}
});
