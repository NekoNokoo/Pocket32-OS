import { test, expect } from '@playwright/test';
import { useBridgeFixture, stop } from './bridgeFixture';

const {launch} = useBridgeFixture();
test('English Bridge loads Studio and gallery from an external pack', async ({page}) => {
  test.skip(!process.env.POCKET_ENGLISH_TEST, 'requires a sidecar pack alongside the test executable');
  const host = await launch('en.json');
  try {
    await page.goto(host.origin + '/studio');
    await page.getByLabel('Pairing code').fill(host.studioCode);
    await page.getByRole('button', {name:'Connect', exact:true}).click();
    await expect(page.getByText('Work profile').first()).toBeVisible();
    await page.getByRole('button',{name:'Dictello gallery'}).click();
    await expect(page.getByRole('dialog')).toBeVisible();
    expect(await page.locator('body').innerText()).not.toMatch(/[а-яё]/i);
    const gallery = page.getByRole('dialog');
    await expect(gallery.locator('canvas')).toHaveCount(16);
    await gallery.locator('article').filter({hasText:'Full set'}).getByText('Create profile').click();
    await expect(page.getByLabel('Profile name')).toHaveValue(/Full set/);
    await page.getByRole('button',{name:'Send to reader', exact:true}).click();
    const sim = await page.context().newPage();
    await sim.goto(host.origin + '/simulator');
    await sim.getByLabel('Pairing code').fill(host.deviceCode);
    await sim.getByRole('button', {name:'Connect',exact:true}).click();
    await expect(sim.getByRole('region',{name:'X4 Pro screen'}).getByText('Home',{exact:true})).toBeVisible();
  } finally { await stop(host.proc); }
});

test('photo tools are localized by the optional English file',async ({page})=>{
  test.skip(!process.env.POCKET_ENGLISH_TEST, 'requires the English pack');
  const host=await launch('en-photo.json');
  try {
    await page.goto(host.origin+'/studio');
    await page.getByLabel('Pairing code').fill(host.studioCode);
    await page.getByRole('button',{name:'Connect',exact:true}).click();
    await page.getByRole('button',{name:'Settings',exact:true}).click();
    const dialog=page.getByRole('dialog');
    await dialog.getByRole('button',{name:'Sleep picture',exact:true}).click();
    const pixels=await page.evaluate(()=>document.createElement('canvas').toDataURL().split(',')[1]);
    await dialog.getByLabel('Sleep screen photo').setInputFiles({name:'gray.png',mimeType:'image/png',buffer:Buffer.from(pixels,'base64')});
    for (const name of ['Crop','Light & detail','Curve']) {
      await dialog.getByRole('button',{name,exact:true}).click();
      expect(await dialog.innerText()).not.toMatch(/[а-яё]/i);
    }
  } finally {await stop(host.proc);}
});
