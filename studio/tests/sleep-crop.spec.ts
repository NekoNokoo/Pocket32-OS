import { test, expect } from '@playwright/test';
import { sleepCrop } from '../src/sleepCrop';

test('cover screen, pan to either edge without blank pixels and zoom around center', () => {
  expect(sleepCrop(120,60,1,0,50)).toEqual([0,0,36,60]);
  expect(sleepCrop(120,60,1,100,50)).toEqual([84,0,36,60]);
  expect(sleepCrop(480,800,2,50,50)).toEqual([120,200,240,400]);
  expect(sleepCrop(480,900,1,50,100)).toEqual([0,100,480,800]);
});
