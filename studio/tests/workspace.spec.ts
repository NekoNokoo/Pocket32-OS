import { expect, test } from '@playwright/test';
import { pair, stop, useBridgeFixture } from './bridgeFixture';

const { launch } = useBridgeFixture();
test('keeps widgets and screen in view and jumps to each editor section', async ({ page }) => {
  const { proc, origin, studioCode } = await launch('ux.json');
  try {
    await page.goto(origin + '/studio');
    await pair(page, studioCode);
    await page.getByRole('button', { name: 'Устройства', exact: true }).waitFor();
    await page.evaluate(() => document.fonts.ready);
    for (const [width, height] of [[1366, 768], [1600, 1000]]) {
      await page.setViewportSize({ width, height });
      await page.emulateMedia({ colorScheme: 'dark' });
      await expect(page.getByRole('heading', { name: 'Добавить виджет' })).toBeInViewport();
      await expect(page.getByRole('region', { name: 'Экран X4 Pro' })).toBeInViewport({ ratio: 0.99 });
      if (process.env.CAPTURE) await page.screenshot({ path: '../out/studio-ux/after' + width + '.png' });
      for (const [link, heading] of [['ПК', 'Инструменты ПК'], ['Профили', 'Профили'], ['Слои', 'Слои'], ['Виджеты', 'Добавить виджет']]) {
        await page.getByRole('link', { name: link, exact: true }).click();
        await expect(page.getByRole('heading', { name: heading, exact: true })).toBeInViewport();
      }
    }
  } finally { await stop(proc); }
});

for (const colorScheme of ['dark','light'] as const) {
  test('keeps section links, gallery and preview readable in ' + colorScheme, async ({page}) => {
    const host = await launch('theme.json');
    try {
      await page.emulateMedia({colorScheme});
      await page.setViewportSize({width:1920,height:1080});
      await page.goto(host.origin+'/studio');
      await pair(page,host.studioCode);
      const contrast = async (selector: string) => {
        await page.locator(selector).first().waitFor();
        const ratios = await page.locator(selector).evaluateAll(nodes => nodes.map(node => {
          const ctx = document.createElement('canvas').getContext('2d')!;
          const lum = () => {
            const rgb = Array.from(ctx.getImageData(0,0,1,1).data.slice(0,3), c => c/255)
              .map(c => c <= .04045 ? c/12.92 : ((c+.055)/1.055)**2.4);
            return .2126*rgb[0]+.7152*rgb[1]+.0722*rgb[2];
          };
          const chain = [];
          for (let el: Element | null=node; el; el=el.parentElement) chain.unshift(el);
          for (const el of chain) {
            ctx.fillStyle = getComputedStyle(el).backgroundColor;
            ctx.fillRect(0,0,1,1);
          }
          const bg = lum();
          ctx.fillStyle = getComputedStyle(node).color;
          ctx.fillRect(0,0,1,1);
          const fg = lum();
          return (Math.max(bg,fg)+.05)/(Math.min(bg,fg)+.05);
        }));
        expect(Math.min(...ratios),selector).toBeGreaterThanOrEqual(4.5);
      };
      await contrast('.section-links a');
      await expect.poll(() => page.locator('.page-strip canvas').evaluateAll(nodes =>
        nodes.every(node => (node as HTMLCanvasElement).getContext('2d')!.getImageData(1,1,1,1).data[3] === 255))).toBe(true);
      if (process.env.UX_SCREEN) await page.screenshot({path:'../out/ux/'+process.env.UX_SCREEN+'-'+colorScheme+'-navigation.png'});
      await page.locator('.gallery-trigger').click();
      await contrast('.dictello-gallery article > strong, .deck-options summary');
      if (process.env.UX_SCREEN) await page.screenshot({path:'../out/ux/'+process.env.UX_SCREEN+'-'+colorScheme+'-templates.png'});
      await page.keyboard.press('Escape');
      await page.getByRole('button',{name:'Предпросмотр',exact:true}).click();
      await contrast('.studio-preview .panel h2');
      const screen = page.locator('.studio-preview .screen');
      await expect(screen).toBeInViewport({ratio:.99});
      expect((await screen.boundingBox())!.height).toBeGreaterThan(700);
      if (process.env.UX_SCREEN) await page.screenshot({path:'../out/ux/'+process.env.UX_SCREEN+'-'+colorScheme+'-preview.png'});
    } finally { await stop(host.proc); }
  });
}
