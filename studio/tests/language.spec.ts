import { test, expect } from '@playwright/test';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { installLanguage, tr } from '../src/language';
test('external English catalog translates presets without touching user data', async () => {
  expect(tr('Панели')).toBe('Панели');
  installLanguage(JSON.parse(readFileSync('../languages/en/Pocket32.en.json', 'utf8')));
  expect(tr('Панели')).toBe('Dashboards');
  const {dictelloProfile,dictelloKeys} = await import('../src/monitoringPresets');
  for (const id of dictelloKeys) for (const orientation of ['portrait','landscape'] as const) {
    const profile = dictelloProfile(id, orientation, 1000);
    if (process.env.POCKET_EXPORT) {
      mkdirSync(process.env.POCKET_EXPORT, { recursive: true });
      writeFileSync(process.env.POCKET_EXPORT + '/' + id + '-' + orientation + '.json', JSON.stringify(profile));
    }
    expect(JSON.stringify(profile)).not.toMatch(/[а-яё]/i);
  }
  installLanguage({version: 0});
  expect(tr('Панели')).toBe('Панели');
});
