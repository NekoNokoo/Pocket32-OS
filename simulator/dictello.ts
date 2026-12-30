import { locale, tr } from '../studio/src/language';
import { inkTokens as ink } from '../design-system/generated/eink';
import type { Page, Profile, Widget, MetricKey, MediaInfo, Telemetry, MonoAsset } from '../protocol/types';
import type { Frame, FrameOptions, Item, Rect } from './render';
import { paintBitmap } from './monoBitmap';
import { mediaControls } from './mediaControls';
import { metricValue, formatMetricValue } from './metric';
import { coverOf, historyOf } from './samples';
import { symbol } from './symbols';

type Canvas = CanvasRenderingContext2D;
type Align = 'left' | 'center' | 'right';
const clamp = (x: number, min: number, max: number) => Math.min(max, Math.max(min, x));
const middle = (r: Rect) => r.y + r.h / 2;
const center = (r: Rect) => r.x + r.w / 2;

function round(ctx: Canvas, x: number, y: number, w: number, h: number, radius: number, stroke = 0) {
  if (w <= stroke || h <= stroke) return;
  ctx.beginPath();
  ctx.roundRect(x + stroke / 2, y + stroke / 2, w - stroke, h - stroke, Math.max(0, radius - stroke / 2));
  if (stroke) {
    ctx.lineWidth = stroke;
    ctx.stroke();
  } else ctx.fill();
}

import atlas from '../design-system/generated/dashboard-font.json';
const glyphs: Record<string,number[]> = atlas.glyphs;
const pixels = atob(atlas.pixels);

// Same packed Manrope glyphs, ink bounds and sampling grid as Dashboard::text.
function text(ctx: Canvas, value: string, cx: number, cy: number, width: number, height: number, size: number,
              align: Align = 'center', numeric = false,minSize = 13) {
  const w = Math.floor(width), h = Math.floor(height);
  if (!value || w < 4 || h < 5) return;
  const chars = Array.from(value, c => glyphs[c] ?? glyphs['?']);
  const tracking = size >= 80 ? 2 : 0;
  let length = 0, top = 0, bottom = 0;
  for (const [, , y, , gh, advance] of chars) {
    length += advance - tracking;
    top = Math.min(top,y);
    bottom = Math.max(bottom,y+gh);
  }
  if (!length || top === bottom) return;
  let px = Math.floor(Math.min(size, h * 80 / (bottom-top)));
  if (length * px > w * 80) {
    const fit = Math.floor(w * 80 / length);
    if (numeric || fit >= minSize) px = fit;
    else {
      px = Math.min(px,minSize);
      length = glyphs['…'][5];
      for (let i=0;i<chars.length;i++) {
        if ((length + chars[i][5])*px > w*80) {
          chars.splice(i,chars.length-i,glyphs['…']);
          break;
        }
        length += chars[i][5];
      }
    }
  }
  if (px<4) return;
  const x = Math.round(cx-width/2), y = Math.round(cy-height/2);
  const gap = w-Math.floor(length*px/80);
  const start = x+(align==='left'?0:align==='right'?gap:Math.floor(gap/2));
  const baseline = y+Math.floor((h-Math.floor((bottom-top)*px/80))/2)-Math.trunc(top*px/80);
  let pen=0;
  for (const [offset,left,up,gw,gh,advance] of chars) {
    const a=start+Math.trunc((pen+left)*px/80), b=baseline+Math.trunc(up*px/80);
    const dw=Math.round(gw*px/80), dh=Math.round(gh*px/80);
    for(let j=0;j<dh;j++){
      if (b+j<y||b+j>=y+h) continue;
      const row=offset+Math.floor((j+.5)*gh/dh)*Math.ceil(gw/8);
      let run=-1;
      for(let i=0;i<=dw;i++){
        const col=Math.floor((i+.5)*gw/dw);
        const on=i<dw && a+i>=x && a+i<x+w && (pixels.charCodeAt(row+(col>>3)) & (128>>(col%8)));
        if(on && run<0) run=i;
        if(!on && run>=0){ctx.fillRect(a+run,b+j,i-run,1);run=-1;}
      }
    }
    pen+=advance-tracking;
  }
}
function chrome(width: number, height: number, page: Page, position: string, options: FrameOptions) {
  const result: Item[] = [];
  const { online, wifi = online, battery, charging } = options;
  const compact = page.island === 'compact', h = compact ? ink.compactHeight : ink.islandHeight;
  const mask = page.indicators ?? 30;
  if (page.island && page.island !== 'hidden' && mask && page.widgets.every(w => w.y >= h)) {
    result.push({
      id: 'island', x: 0, y: 0, w: width, h,
      signature: JSON.stringify([mask, wifi, online, battery, charging, compact]),
      paint(ctx) {
        const icons: [string, number][] = [];
        if (mask & 1) icons.push([wifi ? 'wifi' : 'offline', 30]);
        if (mask & 2) icons.push([online ? 'pc' : 'disconnected', 32]);
        if (mask & 8) icons.push(['battery', 32]);
        if (mask & 4) icons.push(['percent', 48]);
        if ((mask & 16) && charging) icons.push(['charge', 16]);
        if (!icons.length) return;
        ctx.save();
        ctx.translate(width / 2, 0);
        const w = icons.reduce((acc, [, size]) => acc + size + 12, -12);
        const scale = compact ? 0.75 : 1;
        const span = Math.max(compact ? ink.compactWidth : ink.islandWidth, w * scale + 80);
        ctx.fillStyle = ink.ink;
        for (let i = 0; i < h; i++) {
          const t = (i + .5) / h;
          const inset = Math.round(17 * (1 + Math.sign(t - .5) * (1 - Math.sqrt(1 - Math.abs(2*t-1)))));
          ctx.fillRect(-Math.floor(span / 2) + inset, i, span - inset * 2, 1);
        }
        ctx.scale(scale, scale);
        ctx.fillStyle = ctx.strokeStyle = ink.paper;
        let x = -w / 2;
        for (const [name, size] of icons) {
          if (name === 'percent') text(ctx, battery === undefined ? '—' : battery + '%', x + size / 2, 19, size, 22, 23);
          else if (name === 'battery') {
            round(ctx, x, 10, 31, 18, 3, 2);
            round(ctx, x + 31, 15, 3, 8, 1);
            if (battery) round(ctx, x + 4, 14, Math.round(23 * battery / 100), 10, 1);
          } else symbol(ctx, name, x + size / 2, 19, size, true);
          x += size + 12;
        }
        ctx.restore();
      },
    });
  }
  const [current, count] = position.split('/').map(Number);
  if (page.dots && count > 0 && current >= 1 && current <= count && page.widgets.every(w => w.y + w.h <= height - 32)) {
    result.push({
      id: 'dots', x: 0, y: height - 32, w: width, h: 32, signature: position,
      paint(ctx) {
        ctx.save();
        ctx.fillStyle = ink.ink;
        const step = Math.min(ink.pageDot + 10, (width - 64) / count);
        let x = (width - ink.pagePill - step * (count - 1)) / 2;
        for (let i = 1; i <= count; i++) {
          const active = i === current, d = active ? ink.pagePill : Math.min(step / 2, ink.pageDot);
          round(ctx, x, height - 16 - (active ? 6 : d / 2), d, active ? 12 : d, 8);
          x += active ? ink.pagePill + step - Math.min(step / 2, ink.pageDot) : step;
        }
        ctx.restore();
      },
    });
  }
  return result;
}

function meter(ctx: Canvas, r: Rect, fraction: number, layout?: string) {
  const { x, y, w, h } = r;
  if (h < 1 || w < 1) return;
  const length = Math.round(w * fraction);
  if (layout === 'segments') {
    const n = Math.max(1, Math.floor(w / 18));
    for (let i = 0; i < n; i++) {
      round(ctx, x + i * w / n, y, w / n - 3, h, h / 2, i < Math.round(n * fraction) ? 0 : 1);
    }
    return;
  }
  if (layout === 'solid') round(ctx, x, y, w, h, h / 2, 2);
  if (length) round(ctx, x, y, length, h, h / 2);
  if (layout !== 'solid') {
    const dot = Math.min(7, Math.max(2, Math.floor(h / 3)));
    for (let dx = w - dot; dx >= length + (length ? dot : 0); dx -= Math.max(8, h - 3)) {
      round(ctx, x + dx, y + (h - dot) / 2, dot, dot, dot / 2);
    }
  }
}

function caption(ctx: Canvas, label: string, icon: string | undefined, r: Rect, px: number, inverted: boolean, align: Align) {
  const d = icon && r.w > 2 * r.h ? Math.min(40, r.h) : 0;
  const offset = d ? d + 6 : 0;
  if (d) symbol(ctx, icon!, r.x + d / 2, middle(r), d, inverted);
  text(ctx, label, center(r) + offset / 2, middle(r), r.w - offset, r.h, px, align);
}

const weekday = new Intl.DateTimeFormat(locale(), { weekday: 'long' });
const month = new Intl.DateTimeFormat(locale(), { day: 'numeric', month: 'long' });

function clock(ctx: Canvas, r: Rect, widget: Widget, time: string, date: Date) {
  const { x, y, w, h } = r;
  const { layout, align } = widget.style ?? {};
  const right = (layout === 'right' || layout === 'auto' || !layout) && w >= 210 && h >= 38;
  const below = layout === 'below' && h >= 60;
  const day = weekday.format(date);
  const title = day.charAt(0).toUpperCase() + day.slice(1);
  if (layout !== 'date') {
    const tw = right ? w * .58 : w, th = below ? h * .64 : h;
    text(ctx, time, x + tw / 2, y + th / 2, tw, th, widget.fontSize ?? 112, align, true);
  }
  if (below || (layout === 'date' && h < 50)) {
    text(ctx, title + ', ' + month.format(date), center(r), y + h * (below ? .84 : .5), w, below ? h * .3 : h, 30, align);
  } else if (right || layout === 'date') {
    const dw = right ? w * .38 : w;
    const dx = x + w - dw / 2;
    text(ctx, title, dx, y + h * .26, dw, h * .38, 32, align ?? (right ? 'right' : 'center'));
    text(ctx, month.format(date), dx, y + h * .74, dw, h * .38, 32, align ?? (right ? 'right' : 'center'));
  }
}

function action(ctx: Canvas, r: Rect, widget: Widget, asset: MonoAsset | undefined, inverted: boolean) {
  const { layout, align, title, symbol: icon } = widget.style ?? {};
  const label = title === false || layout === 'icon' ? '' : widget.label;
  const row = layout === 'horizontal' || (!layout && r.w > 1.6 * r.h);
  const d = layout === 'text' ? 0 : Math.floor(Math.min(r.w * (row && label ? .35 : 1), r.h * (row || !label ? 1 : .58)));
  const x = row && label && d ? r.x + d / 2 : center(r);
  const y = !row && label ? r.y + d / 2 : middle(r);
  if (d && asset) paintBitmap(ctx, asset, { x: x - d / 2, y: y - d / 2, w: d, h: d }, inverted);
  else if (d) symbol(ctx, icon ?? (widget.kind === 'page' ? 'next' : 'app'), x, y, d, inverted);
  const dx = row && d ? d + 6 : 0, dy = !row && d ? d + 4 : 0;
  text(ctx, label, center(r) + dx / 2, middle(r) + dy / 2, r.w - dx, r.h - dy, widget.fontSize ?? 28, align);
}

function media(ctx: Canvas, r: Rect, widget: Widget, info: MediaInfo | undefined, cover: MonoAsset | undefined,
               volume: number | undefined, inverted: boolean) {
  const buttons = mediaControls(widget);
  const height = buttons[0].y - r.y;
  const large = buttons.length === 6;
  const gap = 6;
  const bottom = buttons[0].y - gap;
  const duration = info?.duration ?? 0;
  const progress = buttons.length >= 3 && duration > 0 && info?.position !== undefined;
  let y = r.y;
  if (large && cover) {
    const d = Math.min(240, r.w, Math.floor(height * .46));
    paintBitmap(ctx, cover, { x: center(r) - d / 2, y, w: d, h: d }, inverted);
    y += d + gap;
  }
  if(!info && large) {
    const d=Math.min(100,Math.floor((bottom-y)/3));
    symbol(ctx,'music',center(r),y+(bottom-y)/2-24,d,inverted);
    y+=d+18;
  }
  const lines = [
    info?.title || info?.source || tr("Нет воспроизведения"),
    buttons.length >= 3 && info?.artist, large && info?.title && info?.source,
  ].filter((line): line is string => !!line);
  const block = bottom - y - (progress ? 20 : 0);
  const step = Math.min(44, block / lines.length);
  y += (block - step * lines.length) / 2;
  for (const [i, line] of lines.entries()) {
    text(ctx, line, center(r), y + step / 2, r.w, step - 3, i ? 20 : widget.fontSize ?? 30, widget.style?.align,false,i?15:20);
    y += step;
  }
  if (progress) {
    const durationText = (n: number) => Math.floor(n / 60) + ':' + String(n % 60).padStart(2, '0');
    meter(ctx, { x: r.x, y: bottom - 14, w: r.w - (large ? 124 : 0), h: 10 },
      clamp(info!.position! / duration, 0, 1), 'solid');
    if (large) text(ctx, durationText(info!.position!) + ' / ' + durationText(duration), r.x + r.w - 60, bottom - 10, 118, 18, 15);
  }
  for (const button of buttons) {
    const icon = button.symbol === 'play' && info?.playing ? 'pause' : button.symbol;
    const d = Math.min(36, button.w * .66, button.h * .56);
    if (icon === 'mute' && volume !== undefined) {
      symbol(ctx, icon, center(button), middle(button) - 8, d * .72, inverted);
      text(ctx, volume + '%', center(button), middle(button) + 12, button.w - 3, 14, 14);
    } else symbol(ctx, icon, center(button), middle(button), d, inverted);
  }
}

function valueOf(data: Telemetry | undefined, key: MetricKey | undefined, battery?: number) {
  if (key === 'reader.battery.percent') return battery;
  if (key === 'disk.system.used.percent') {
    const total = metricValue(data, 'disk.system.total.gib'), free = metricValue(data, 'disk.system.free.gib');
    if (total && free !== undefined) return clamp(Math.round(100 * (1 - free / total)), 0, 100);
  }
  return metricValue(data, key);
}

function metric(ctx: Canvas, r: Rect, widget: Widget, reading: string, value: number | undefined,
                temp: number | undefined, history: (number | undefined)[], inverted: boolean) {
  const { kind, label, fontSize } = widget;
  const { layout, title, align, symbol: icon, min = 0, max = 100, units } = widget.style ?? {};
  const { x, y, w, h } = r;
  const fraction = (v: number) => clamp((v - min) / Math.max(1, max - min), 0, 1);
  const showTitle = title !== false && !!label;
  if (kind === 'gauge') {
    const band = Math.min(40, Math.floor(h / 5));
    const top = showTitle && h >= 90 ? band : 0, bottom = temp !== undefined && h >= 90 ? band : 0;
    if (top) caption(ctx, label, icon, { x, y, w, h: top }, 26, inverted, align ?? 'center');
    if (bottom) {
      const area = Math.min(140, w);
      caption(ctx, Math.round(temp!) + (units === false ? '' : '°C'), 'thermometer',
        { x: center(r) - area / 2, y: y + h - band, w: area, h: band }, 28, inverted, 'center');
    }
    const d = Math.min(w, h - top - bottom) - 6, cx = center(r), cy = middle(r) + (top - bottom) / 2;
    const thick = Math.max(3, Math.floor(d / 11));
    if (d > 12) {
      ctx.lineCap = 'round';
      ctx.lineWidth = 2;
      ctx.beginPath();
      ctx.arc(cx, cy, (d - thick) / 2, 0, 2 * Math.PI);
      ctx.stroke();
      if (value !== undefined && fraction(value)) {
        ctx.lineWidth = thick;
        ctx.beginPath();
        ctx.arc(cx, cy, (d - thick) / 2, -Math.PI / 2, Math.PI * (2 * fraction(value) - .5));
        ctx.stroke();
      }
    }
    text(ctx, reading, cx, cy, d * .74, d * .58, fontSize ?? d * .34, 'center', true);
  } else if (kind === 'progress' || kind === 'history') {
    const split = showTitle && w >= 130, graph = kind === 'history';
    const bar = h >= 34 && w >= 28;
    const band = bar ? Math.floor(h * (graph ? .48 : .56)) : h;
    if (split) caption(ctx, label, icon, { x, y, w: w * .48, h: band }, 30, inverted, 'left');
    text(ctx, reading, x + w * (split ? .74 : .5), y + band / 2, w * (split ? .5 : 1), band,
      fontSize ?? 30, align ?? (split ? 'right' : 'center'), true);
    if (!bar) return;
    if (graph) {
      ctx.beginPath();
      ctx.lineWidth = 2;
      let valid = false;
      history.forEach((v, i) => {
        if (v !== undefined) {
          const xx = x + i * w / Math.max(1, history.length - 1), yy = y + h - fraction(v) * (h - band - 2);
          if (valid) ctx.lineTo(xx, yy);
          else ctx.moveTo(xx, yy);
        }
        valid = v !== undefined;
      });
      ctx.stroke();
    } else if (value !== undefined) {
      const t = Math.min(20, Math.floor(h / 4));
      meter(ctx, { x, y: y + h * .8 - t / 2, w, h: t }, fraction(value), layout);
    }
  } else {
    const band = showTitle && h >= 40 ? Math.min(40, h * .38) : 0;
    if (band) caption(ctx, label, icon, { x, y, w, h: band }, 24, inverted, align ?? 'center');
    text(ctx, reading, center(r), middle(r) + band / 2, w, h - band - 2, fontSize ?? 48, align, true);
  }
}

export function dictelloFrame({ width, height }: {width:number; height:number}, page: Page, assets: Profile['assets'],
                              position: string, options: FrameOptions): Frame {
  const items = chrome(width, height, page, position, options);
  const data = options.telemetry;
  const info = options.online && data?.media ? { ...data.media, cover: undefined } : undefined;
  if (info?.position !== undefined) info.position -= info.position % 5;
  const date = options.date ?? new Date();
  for (const widget of page.widgets) {
    const {x,y,w,h,kind,source,style:s = {}} = widget;
    const asset = assets?.[kind === 'image' ? widget.target ?? '' : widget.icon ?? ''];
    const value = valueOf(data,source,options.battery);
    let reading = formatMetricValue(value,source) ?? '—';
    if (value !== undefined && s.units === false) reading = String(value);
    if (source === 'ram.percent' && (s.layout === 'absolute' || s.layout === 'both')) {
      const used = metricValue(data,'ram.used.gib'), total = metricValue(data,'ram.total.gib');
      if (used !== undefined && total !== undefined) reading = Math.round(used)+' / '+Math.round(total)
        + (s.units === false ? '' : tr(" ГБ")) + (s.layout === 'both' && value !== undefined ? ' · '+reading : '');
    }
    const temp = source === 'cpu.percent' ? metricValue(data,'cpu.temperature.celsius')
      : source === 'gpu.percent' ? metricValue(data,'gpu.radeon.temperature.celsius') : undefined;
    const history = kind === 'history' ? historyOf(data).map(sample=>valueOf(sample,source,options.battery)) : [];
    const volume = metricValue(data,'audio.volume.percent');
    const card = s.card ?? page.theme ?? (['text','clock','separator'].includes(kind) ? 'plain' : 'outline');
    const inverted = card === 'black';
    const pad = Math.min(Math.floor(w/10),Math.floor(h/10),s.density==='compact'?6:s.density==='airy'?20:ink.dashboardPad);
    const r = {x:x+pad,y:y+pad,w:w-pad*2,h:h-pad*2};
    const dynamic = kind === 'clock' ? [options.minute,date.toDateString()] : kind === 'status' ? options.online
      : kind === 'media' ? [info,volume] : [reading,temp,history,value];
    const accessible = source ? reading === '—' ? tr("Недоступно") : reading : kind === 'media' ? info?.title ?? tr("Нет воспроизведения")
      : kind === 'clock' ? options.minute : kind === 'status' ? (options.online ? tr("На связи") : tr("Нет связи")) : undefined;
    items.push({id:'widget:'+widget.id,x,y,w,h,reading:accessible,asset,signature:JSON.stringify([widget,card,dynamic,options.selected===widget.id]),
      paint(ctx){
        ctx.save();
        ctx.beginPath(); ctx.rect(x,y,w,h); ctx.clip();
        ctx.fillStyle=ctx.strokeStyle=ink.ink;
        const radius=card==='pill'?Math.min(w,h)/2:s.radius??ink.dashboardRadius;
        const stroke=s.stroke??ink.stroke;
        if(kind==='image' && asset) paintBitmap(ctx,asset,widget);
        else if(kind==='separator') ctx.fillRect(x,y+Math.floor(h/2),w,Math.max(1,stroke));
        else {
          if(inverted) round(ctx,x,y,w,h,radius);
          else if(card!=='plain' && stroke) round(ctx,x,y,w,h,radius,stroke);
          ctx.fillStyle=ctx.strokeStyle=inverted?ink.paper:ink.ink;
          if(kind==='clock') clock(ctx,r,widget,options.minute,date);
          else if(kind==='action'||kind==='page') action(ctx,r,widget,asset,inverted);
          else if(kind==='media') media(ctx,r,widget,info,info?coverOf(data):undefined,volume,inverted);
          else if(kind==='text'||kind==='status') text(ctx,kind==='text'?widget.label:options.online?tr("На связи"):tr("Нет связи"),
            center(r),middle(r),r.w,r.h,widget.fontSize??32,s.align);
          else metric(ctx,r,widget,reading,value,temp,history,inverted);
        }
        ctx.restore();
      }});
  }
  return { width,height,screen:page.id,layout:JSON.stringify([width,height,page.id,items.map(i=>[i.id,i.x,i.y,i.w,i.h])]),items };
}
