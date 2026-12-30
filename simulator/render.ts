import { tr } from '../studio/src/language';
import { dictelloFrame } from './dictello';
import { metricValue, formatMetricValue } from './metric';
export { metricValue, formatMetricValue } from './metric';
import { inkTokens as tokens } from '../design-system/generated/eink';
import { paintBitmap } from './monoBitmap';
import { MIN_WIDGET_FONT_SIZE, type MonoAsset, type Page, type Profile, type Telemetry, type Widget } from '../protocol/types';

export type Rect = { x: number; y: number; w: number; h: number };
export type Frame = {
  width: number;
  height: number;
  screen: string;
  layout: string;
  items: Item[];
};
type Context = CanvasRenderingContext2D;
export type Item = Rect & { id: string; signature: string; asset?: MonoAsset; reading?: string; paint(ctx: Context): void };

function inkWidth(ink: TextMetrics) {
  return Math.max(ink.width, ink.actualBoundingBoxLeft + ink.actualBoundingBoxRight);
}

function inkHeight(ink: TextMetrics) {
  return ink.actualBoundingBoxAscent + ink.actualBoundingBoxDescent;
}

function setLabelFont(ctx: Context, size: number, weight: number, font: string) {
  ctx.font = weight + ' ' + size + 'px "' + font + '", sans-serif';
}

const graphemes = new Intl.Segmenter(undefined, { granularity: 'grapheme' });

function label(ctx: Context, value: string, x: number, y: number, maxWidth: number, size: number,
  weight: number, font: string = tokens.font, minSize = size, maxHeight = Infinity) {
  if (!value || maxWidth <= 0 || size <= 0 || maxHeight <= 0) return;
  const measure = (pixels: number) => {
    setLabelFont(ctx, pixels, weight, font);
    return ctx.measureText(value);
  };
  ctx.textBaseline = 'middle';
  let ink = measure(size);
  const minimum = Math.min(minSize, size);
  const scale = Math.min(1, maxWidth / inkWidth(ink), maxHeight / inkHeight(ink));
  if (scale < 1) {
    size = Math.max(minimum, Math.floor(size * scale));
    ink = measure(size);
    // Font hinting can leave the ink slightly larger than the proportional estimate.
    while ((size > minimum && inkWidth(ink) > maxWidth) || (size > 1 && inkHeight(ink) > maxHeight)) {
      size = Math.max(1, size - 1);
      ink = measure(size);
    }
  }
  let text = value;
  if (inkWidth(ink) > maxWidth) {
    const glyphs = Array.from(graphemes.segment(value), part => part.segment);
    do {
      glyphs.pop();
      text = glyphs.join('') + '…';
      ink = ctx.measureText(text);
    } while (glyphs.length && inkWidth(ink) > maxWidth);
    if (inkWidth(ink) > maxWidth) return;
  }
  if (inkHeight(ink) > maxHeight) return;
  const left = ctx.textAlign === 'center' ? x - maxWidth / 2 : ctx.textAlign === 'right' ? x - maxWidth : x;
  const top = y - maxHeight / 2;
  const drawX = Math.min(Math.max(x, left + ink.actualBoundingBoxLeft), left + maxWidth - ink.actualBoundingBoxRight);
  const drawY = Math.min(Math.max(y, top + ink.actualBoundingBoxAscent), y + maxHeight / 2 - ink.actualBoundingBoxDescent);
  ctx.fillText(text, drawX, drawY);
}

function widgetLabel(ctx: Context, widget: Widget, value: string, x: number, y: number, width: number, height: number,
  defaultSize: number, weight: number, font: string = tokens.font) {
  const size = Math.min(widget.fontSize ?? defaultSize, height);
  label(ctx, value, x, y, width, size, weight, font, MIN_WIDGET_FONT_SIZE, height);
}

function wrapRows(ctx: Context, glyphs: string[], width: number, limit: number) {
  const rows: string[] = [];
  let start = 0;
  let lastRowStart = 0;
  while (start < glyphs.length && rows.length < limit) {
    let end = start;
    let space = start;
    let line = '';
    while (end < glyphs.length) {
      const glyph = glyphs[end];
      if (glyph === ' ') space = end;
      if (inkWidth(ctx.measureText(line + glyph)) > width) break;
      line += glyph;
      end++;
    }
    if (end === start) break;
    const lineEnd = end < glyphs.length && space > start ? space : end;
    lastRowStart = start;
    rows.push(glyphs.slice(start, lineEnd).join('').trimEnd());
    start = lineEnd;
    while (glyphs[start] === ' ') start++;
  }
  return { rows, cropped: start < glyphs.length, lastRowStart };
}

function paintWrappedWidgetText(ctx: Context, widget: Widget, { x, y, w, h }: Rect, defaultSize: number, weight: number) {
  const { label: text } = widget;
  if (!text || w <= 0 || h <= 0) return false;
  const requested = widget.fontSize ?? defaultSize;
  setLabelFont(ctx, MIN_WIDGET_FONT_SIZE, weight, tokens.font);
  const needsWrap = inkWidth(ctx.measureText(text)) > w;
  const maximum = Math.min(requested, Math.floor(h / 2));
  if (maximum >= MIN_WIDGET_FONT_SIZE && (needsWrap || widget.fontSize !== undefined)) {
    const glyphs = Array.from(graphemes.segment(text.trim()), part => part.segment);
    ctx.textBaseline = 'middle';
    for (let size = maximum; size >= MIN_WIDGET_FONT_SIZE; size--) {
      setLabelFont(ctx, size, weight, tokens.font);
      const ink = ctx.measureText(text);
      if (!needsWrap && inkWidth(ink) <= w) break;
      const rowHeight = Math.ceil(Math.max(size * 1.4, inkHeight(ink)));
      const limit = Math.floor(h / rowHeight);
      if (limit < 2) continue;
      const { rows, cropped, lastRowStart } = wrapRows(ctx, glyphs, w, limit);
      if (rows.length === 0 || (cropped && (!needsWrap || size > MIN_WIDGET_FONT_SIZE))) continue;
      if (cropped) rows[rows.length - 1] = glyphs.slice(lastRowStart).join('');
      const first = y + (h - rows.length * rowHeight) / 2;
      rows.forEach((row, i) => label(ctx, row, x, first + (i + .5) * rowHeight, w, size, weight, tokens.font, size, rowHeight));
      return true;
    }
  }
  return false;
}

function fittedWidgetText(ctx: Context, widget: Widget, rect: Rect, defaultSize: number, weight: number) {
  if (!paintWrappedWidgetText(ctx, widget, rect, defaultSize, weight)) {
    widgetLabel(ctx, widget, widget.label, rect.x, rect.y + rect.h / 2, rect.w, rect.h, defaultSize, weight);
  }
}

function tile(ctx: Context, rect: Rect, filled: boolean, radius: number = tokens.tileRadius) {
  const inset = tokens.stroke / 2;
  ctx.beginPath();
  ctx.roundRect(rect.x + inset, rect.y + inset, rect.w - inset * 2, rect.h - inset * 2, radius);
  if (filled) ctx.fill();
  else ctx.stroke();
}

export type FrameOptions = {
  version?: Profile['version'];
  date?: Date;
  charging?: boolean;
  wifi?: boolean;
  telemetry?: Telemetry;
  status: string;
  minute: string;
  online: boolean;
  actionsEnabled?: boolean;
  selected?: string;
  battery?: number;
  asleep?: boolean;
};

function widgetItem(widget: Widget, options: FrameOptions, active: boolean, asset: MonoAsset | undefined): Item {
  const { id, kind, label: name, x, y, w, h } = widget;
  const value = metricValue(options.telemetry, widget.source);
  const formatted = formatMetricValue(value, widget.source);
  const connected = options.online ? tr("На связи") : tr("Нет связи");
  const reading = kind === 'clock' ? options.minute : kind === 'status' ? connected
    : kind === 'metric' || kind === 'progress' || kind === 'gauge' ? formatted ?? tr("Недоступно") : undefined;
  const solid = kind === 'action' && (options.actionsEnabled ?? options.online);
  return {
    id: 'widget:' + id, x, y, w, h, asset, reading,
    signature: JSON.stringify([widget, reading, active, solid]),
    paint(ctx) {
      if (w < 4 || h < 4) return;
      ctx.save();
      ctx.beginPath();
      ctx.rect(x, y, w, h);
      ctx.clip();
      ctx.fillStyle = tokens.ink;
      ctx.strokeStyle = tokens.ink;
      const gap = Math.min(tokens.gap, Math.floor(w / 5));
      const contentWidth = w - gap * 2;
      if (kind === 'action' || kind === 'page') {
        tile(ctx, widget, solid, Math.min(tokens.tileRadius * 2, h / 2));
        ctx.fillStyle = solid ? tokens.paper : tokens.ink;
        const arrow = !asset && w >= 98 ? 27 : 0;
        let iconOffset = 0;
        if (asset) {
          const available = name ? Math.floor(contentWidth / 3) : contentWidth;
          const side = Math.max(1, Math.min(32, h - 12, available));
          const left = x + gap + (name ? 0 : Math.floor((contentWidth - side) / 2));
          paintBitmap(ctx, asset, { x: left, y: y + Math.floor((h - side) / 2), w: side, h: side }, solid);
          iconOffset = side + Math.min(gap, 6);
        }
        fittedWidgetText(ctx, widget, { x: x + gap + iconOffset, y: y + 4, w: contentWidth - iconOffset - arrow, h: h - 8 },
          tokens.labelSize, 750);
        if (arrow) label(ctx, kind === 'action' ? '↗' : '→', x + w - gap - arrow, y + h / 2, arrow, 20, 700);
      } else if (kind === 'image') {
        if (asset) paintBitmap(ctx, asset, widget);
      } else if (kind === 'text') {
        fittedWidgetText(ctx, widget, { x, y: y + 5, w, h: h - 10 }, tokens.titleSize, 800);
      } else if (kind === 'separator') {
        ctx.fillRect(x + gap, y + Math.floor(h / 2), contentWidth, tokens.stroke);
      } else if (kind === 'clock' || kind === 'status') {
        tile(ctx, widget, false);
        const clock = kind === 'clock';
        const offset = clock ? 0 : 16;
        if (!clock) {
          ctx.beginPath();
          ctx.arc(x + gap + 4, y + h / 2, 4, 0, Math.PI * 2);
          if (options.online) ctx.fill();
          else ctx.stroke();
        }
        const labelX = x + gap + offset;
        const labelWidth = contentWidth - offset;
        const showLabel = h >= 56;
        const caption = { x: labelX, y: y + 2, w: labelWidth, h: Math.floor(h / 2) - 4 };
        const wrapped = showLabel && paintWrappedWidgetText(ctx, widget, caption, tokens.labelSize, 700);
        if (showLabel && !wrapped) {
          widgetLabel(ctx, widget, name, labelX, y + h * (clock ? .25 : .28), labelWidth, h * .4, tokens.labelSize, 700);
        }
        const valueY = y + h * (wrapped ? .75 : showLabel ? .66 : .5);
        const valueHeight = wrapped ? h / 2 - 4 : h * .48;
        if (clock) {
          widgetLabel(ctx, widget, options.minute, labelX, valueY, labelWidth, valueHeight,
            Math.min(tokens.metricSize, labelWidth / 3.1), 650, tokens.mono);
        } else {
          widgetLabel(ctx, widget, connected, labelX, valueY, labelWidth, valueHeight, tokens.labelSize, 700);
        }
      } else if (kind === 'gauge') {
        paintGauge(ctx, widget, value, formatted, gap);
      } else if (kind === 'metric') {
        tile(ctx, widget, false);
        const labelHeight = Math.floor(h / 2);
        const readingHeight = h - labelHeight;
        const wrapped = paintWrappedWidgetText(ctx, widget, { x: x + gap, y: y + 2, w: contentWidth, h: labelHeight - 4 },
          tokens.labelSize, 700);
        if (!wrapped) {
          const labelBand = Math.min(26, h / 3);
          widgetLabel(ctx, widget, name, x + gap, y + labelBand, contentWidth, labelBand * 2 - 4, tokens.labelSize, 700);
        }
        widgetLabel(ctx, widget, formatted ?? '—', x + gap, y + (wrapped ? labelHeight + readingHeight / 2 : h * .66),
          contentWidth, wrapped ? readingHeight - 4 : h * .43, tokens.metricSize, 600, tokens.mono);
      } else {
        tile(ctx, widget, false);
        const caption = { x: x + gap, y: y + 2, w: contentWidth, h: Math.floor(h / 2) - 4 };
        if (!paintWrappedWidgetText(ctx, widget, caption, tokens.labelSize, 700)) {
          const labelBand = Math.min(26, h / 4);
          widgetLabel(ctx, widget, name, x + gap, y + labelBand, contentWidth, labelBand * 2 - 4, tokens.labelSize, 700);
        }
        if (value === undefined || h < 56 || contentWidth < 32) {
          widgetLabel(ctx, widget, formatted ?? '—', x + gap, y + h * .75, contentWidth, h / 2 - 4, tokens.labelSize, 650, tokens.mono);
        } else {
          const track = { x: x + gap, y: y + h - 23, w: contentWidth, h: 12 };
          tile(ctx, track, false, 6);
          const length = Math.round((track.w - 4) * value / 100);
          if (length > 0) {
            ctx.beginPath();
            ctx.roundRect(track.x + 2, track.y + 2, length, track.h - 4, Math.min(4, length / 2));
            ctx.fill();
          }
        }
      }
      if (active) {
        ctx.strokeStyle = tokens.ink;
        ctx.setLineDash([5, 4]);
        ctx.strokeRect(x + 4, y + 4, w - 8, h - 8);
      }
      ctx.restore();
    },
  };
}

function paintGauge(ctx: Context, rect: Widget, value: number | undefined, percent: string | undefined, gap: number) {
  const { x, y, w, h } = rect;
  tile(ctx, rect, false);
  const radius = Math.min(h * .31, w * .17, 40);
  const labelX = x + gap + radius * 2 + gap / 2;
  const labelWidth = x + w - gap - labelX;
  const compact = labelWidth < 40;
  const cx = compact ? x + w / 2 : x + gap + radius;
  const cy = y + h / 2;
  ctx.beginPath();
  ctx.arc(cx, cy, radius, 0, Math.PI * 2);
  ctx.stroke();
  if (value !== undefined && value > 0) {
    ctx.save();
    ctx.lineWidth += 3;
    ctx.lineCap = 'round';
    ctx.beginPath();
    ctx.arc(cx, cy, radius, -Math.PI / 2, -Math.PI / 2 + Math.PI * 2 * value / 100);
    ctx.stroke();
    ctx.restore();
  }
  if (compact) {
    const captionHeight = Math.floor(h / 2 - radius) - 6;
    if (captionHeight >= 2 * MIN_WIDGET_FONT_SIZE) {
      fittedWidgetText(ctx, rect, { x: x + gap, y: y + 2, w: w - gap * 2, h: captionHeight }, tokens.labelSize, 700);
    }
    const reading = percent ?? '—';
    ctx.textAlign = 'center';
    widgetLabel(ctx, rect, reading, cx, cy, radius * 1.55, radius * .82, Math.min(18, radius * .58), 650, tokens.mono);
  } else {
    const caption = { x: labelX, y: y + 2, w: labelWidth, h: Math.floor(h * .49) - 4 };
    if (!paintWrappedWidgetText(ctx, rect, caption, tokens.labelSize, 700)) {
      widgetLabel(ctx, rect, rect.label, labelX, y + h * .29, labelWidth, h * .35, tokens.labelSize, 700);
    }
    widgetLabel(ctx, rect, percent ?? '—', labelX, y + h * .68, labelWidth, h * .38, tokens.metricSize, 650, tokens.mono);
  }
}

function systemBand(width: number, title: string, right: string, y: number, top: boolean): Item {
  const height = top ? 76 : 60;
  return {
    id: top ? 'header' : 'footer', x: 0, y, w: width, h: height,
    signature: JSON.stringify([title, right]),
    paint(ctx) {
      const margin = tokens.margin;
      const line = top ? y + height - tokens.stroke : y + 1;
      ctx.save();
      ctx.beginPath();
      ctx.rect(0, y, width, height);
      ctx.clip();
      ctx.fillStyle = tokens.ink;
      ctx.fillRect(margin, line, width - margin * 2, tokens.stroke);
      label(ctx, title, margin, y + height / 2, width - margin * 2 - 125, top ? 22 : 16, 750);
      ctx.textAlign = 'right';
      label(ctx, right, width - margin, y + height / 2, 125, 15, 600, tokens.mono);
      ctx.restore();
    },
  };
}

export function makeFrame(
  size: { width: number; height: number }, page: Page, assets: Profile['assets'],
  position: string, options: FrameOptions,
): Frame {
  const { width, height } = size;
  const { status, battery, selected } = options;
  if (options.asleep) {
    const sleep: Item = {
      id: 'sleep', x: 0, y: 0, w: width, h: height, signature: 'sleep',
      paint(ctx) {
        ctx.textAlign = 'center';
        label(ctx, tr("Режим сна"), width / 2, height / 2, width - tokens.margin * 2, tokens.titleSize, 800);
        ctx.textAlign = 'left';
      },
    };
    return { width, height, screen: 'sleep', layout: JSON.stringify([width, height, 'sleep']), items: [sleep] };
  }
  if (options.version === 3 || page.island || page.theme || page.dots !== undefined ||
      page.widgets.some(w => w.style || w.kind === 'media' || w.kind === 'history')) {
    return dictelloFrame(size, page, assets, position, options);
  }
  const header = systemBand(width, page.title, position, 0, true);
  const selectedGroup = page.widgets.find(widget => widget.id === selected)?.group;
  const footer = systemBand(width, status, battery === undefined ? '' : 'BAT ' + battery + '%', height - 60, false);
  return {
    width, height, screen: page.id,
    layout: JSON.stringify([width, height, page]),
    items: [header, footer, ...page.widgets.map(widget => {
      const id = widget.kind === 'image' ? widget.target : widget.icon;
      const asset = assets && id && Object.hasOwn(assets, id) ? assets[id] : undefined;
      const active = widget.id === selected || (selectedGroup !== undefined && widget.group === selectedGroup);
      return widgetItem(widget, options, active, asset);
    })],
  };
}

export function dirtyRegion(previous: Frame | undefined, next: Frame): { rect: Rect; full: boolean } | undefined {
  if (!previous || previous.screen !== next.screen || previous.width !== next.width || previous.height !== next.height) {
    return { rect: { x: 0, y: 0, w: next.width, h: next.height }, full: true };
  }
  // Order matters for overlapping widgets. Refresh the full frame if layers changed.
  if (previous.items.map(item => item.id).join(' ') !== next.items.map(item => item.id).join(' ')) {
    return { rect: { x: 0, y: 0, w: next.width, h: next.height }, full: true };
  }
  const changed: Rect[] = [];
  next.items.forEach((item, i) => {
    const oldItem = previous.items[i];
    if (oldItem.signature !== item.signature || oldItem.asset !== item.asset) changed.push(oldItem, item);
  });
  if (!changed.length) return;
  const x = Math.max(0, Math.min(...changed.map(rect => rect.x)));
  const y = Math.max(0, Math.min(...changed.map(rect => rect.y)));
  const w = Math.min(next.width, Math.max(...changed.map(rect => rect.x + rect.w))) - x;
  const h = Math.min(next.height, Math.max(...changed.map(rect => rect.y + rect.h))) - y;
  return w > 0 && h > 0 ? { rect: { x, y, w, h }, full: false } : undefined;
}

export function paintFrame(ctx: Context, frame: Frame, rect: Rect) {
  ctx.save();
  ctx.beginPath();
  ctx.rect(rect.x, rect.y, rect.w, rect.h);
  ctx.clip();
  ctx.fillStyle = tokens.paper;
  ctx.fillRect(rect.x, rect.y, rect.w, rect.h);
  ctx.lineWidth = tokens.stroke;
  const right = rect.x + rect.w;
  const bottom = rect.y + rect.h;
  for (const item of frame.items) {
    if (item.x < right && item.x + item.w > rect.x && item.y < bottom && item.y + item.h > rect.y) {
      item.paint(ctx);
    }
  }
  ctx.restore();
  const image = ctx.getImageData(rect.x, rect.y, rect.w, rect.h);
  for (let i = 0; i < image.data.length; i += 4) {
    const shade = image.data[i] < 128 ? 0 : 255;
    image.data[i] = image.data[i + 1] = image.data[i + 2] = shade;
  }
  ctx.putImageData(image, rect.x, rect.y);
}
