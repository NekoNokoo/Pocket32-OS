import { test, expect } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import { writeFileSync, readFileSync, mkdirSync } from 'node:fs';
import { resolve } from 'node:path';

import { dictelloProfile, monitoringProfile, monitoringPage } from '../src/monitoringPresets';
import { viewport } from '../../protocol/types';

test('Dictello firmware and canvas use the same physical layout on every page', async ({page},info)=>{
  const probe=process.env.POCKET32_FRAME_PROBE;
  test.skip(!probe);
  const content = execFileSync(process.execPath,['--input-type=module','-e',`
    import {build} from 'vite';
    import {resolve} from 'node:path';
    const result=await build({configFile:false,logLevel:'error',build:{write:false,
      lib:{entry:resolve('simulator/render.ts'),formats:['iife'],name:'renderer'}}});
    process.stdout.write(result[0].output[0].code);
  `],{encoding:'utf8',cwd:'..'});
  await page.addScriptTag({content});
  const root=info.outputPath('frames');
  mkdirSync(root,{recursive:true});
  for(const orientation of ['portrait','landscape'] as const){
    const size=viewport(orientation);
    const all=dictelloProfile('all',orientation,1000);
    const old=monitoringProfile(all);
    for(const id of ['summary','gaming','thermal'] as const)old.pages.push(monitoringPage(id,orientation));
    for(const profile of [all,old]){
      const json=resolve(root,'input.json'),pbm=resolve(root,'screen.pbm');
      writeFileSync(json,JSON.stringify(profile));
      for(const [index,p] of profile.pages.entries()){
        execFileSync(probe!,['--snapshot',json,pbm,String(index)],{env:{...process.env,POCKET32_FIXTURE:'sample'}});
        const expected=readFileSync(pbm).subarray(-48000).toString('base64');
        const diff=await page.evaluate(({size,p,index,total,expected})=>{
          const {makeFrame,paintFrame}=(window as unknown as {renderer:typeof import('../../simulator/render')}).renderer;
          const values=[32,56,76,48,32,18,14,512,128,45,9,38,7,1,152,1,88,4600,54,49,68,72,2320,124,1450,45,44,85,42,75];
          const keys='cpu.percent ram.percent gpu.percent gpu.vram.percent ram.total.gib ram.used.gib ram.available.gib disk.system.total.gib disk.system.free.gib disk.system.read.mibps disk.system.write.mibps network.recv.mibps network.send.mibps network.link system.uptime.min system.power.state system.battery.percent cpu.frequency.mhz cpu.temperature.celsius cpu.package.watts gpu.radeon.temperature.celsius gpu.radeon.hotspot.celsius gpu.radeon.frequency.mhz gpu.radeon.package.watts gpu.radeon.fan.rpm disk.temperature.celsius disk.system.temperature.celsius reader.battery.percent audio.volume.percent disk.system.used.percent'.split(' ');
          const metrics=Object.fromEntries(keys.map((k,i)=>[k,{status:'ok' as const,value:values[i]}]));
          const frame=makeFrame(size,p,{},(index+1)+' / '+total,{online:true,battery:85,version:3,status:'',minute:'09:55',date:new Date(2026,11,29),telemetry:{mode:'windows',metrics}});
          const canvas=Object.assign(document.createElement('canvas'),size);
          const ctx=canvas.getContext('2d')!;
          paintFrame(ctx,frame,{x:0,y:0,w:size.width,h:size.height});
          const bits=atob(expected),pixels=ctx.getImageData(0,0,size.width,size.height).data;
          let changed=0;
          for(let i=0;i<480*800;i++)if(!!(bits.charCodeAt(i>>3)&(128>>(i%8)))!==(pixels[i*4]===0))changed++;
          return changed/384000;
        },{size,p,index,total:profile.pages.length,expected});
        console.log(orientation,p.title,(diff*100).toFixed(2)+'%');
        expect.soft(diff,p.title).toBeLessThan(.025);
      }
    }
  }
});
