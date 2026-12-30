import { expect, test } from '@playwright/test';
import { addAppTile } from '../src/applicationTile';
import type { Profile } from '../../protocol/types';

test('adds an existing action with icon, and falls back to a named tile without one', () => {
  const profile: Profile = {version:1, id:'desk', title:'Desk', orientation:'portrait', refreshMs:1000, pages:[{id:'p',title:'Desk',widgets:[]}]};
  const item = {id:'app.123',label:'Steam'};
  const asset = {name:'Steam',width:1,height:1,bits:'gA=='};
  const {profile:result,widget} = addAppTile(profile, 'p', item, asset);
  expect(widget).toMatchObject({kind:'action',target:item.id,label:item.label});
  expect(result.assets?.[widget.icon!]).toEqual(asset);
  const next = addAppTile(result,'p',item);
  expect(next.widget.icon).toBeUndefined();
  expect(next.widget.label).toBe('Steam');
  expect(next.widget.x !== widget.x || next.widget.y !== widget.y).toBeTruthy();
  expect(profile.pages[0].widgets).toHaveLength(0);
});

test('reassigns the selected tile in place and never appends if the target disappeared', () => {
  const tile = {id:'four',kind:'action' as const,label:'Steam',target:'winapp.steam',icon:'steam',
    x:22,y:88,w:124,h:136,style:{card:'black' as const,radius:14}};
  const profile: Profile = {version:3,id:'desk',title:'Desk',orientation:'portrait',refreshMs:1000,
    pages:[{id:'p',title:'Desk',widgets:[tile]}],assets:{steam:{name:'Steam',width:1,height:1,bits:'gA=='}}};
  const item = {id:'winapp.ae',label:'After Effects'};
  const result = addAppTile(profile,'p',item,undefined,'four');
  expect(result.profile.pages[0].widgets).toHaveLength(1);
  expect(result.widget).toMatchObject({id:'four',x:22,y:88,w:124,h:136,target:item.id,label:item.label,style:tile.style});
  expect(result.widget.icon).toBeUndefined();
  expect(tile.icon).toBe('steam');
  expect(()=>addAppTile(profile,'p',item,undefined,'removed')).toThrow();
});
