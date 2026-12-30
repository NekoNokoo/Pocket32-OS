import { tr } from './language';
import { viewport, type Orientation, type Page, type Profile, type ProfileRecord, type Widget, type WidgetKind } from '../../protocol/types';
import type { ResizeHandle } from '../../simulator/EInkScreen';
import { normalizeGroups } from './groupEdit';

export type Revision = ProfileRecord & { generation: number };
export type History = { base: Revision; entries: Profile[]; cursor: number };
export type Coordinates = Pick<Widget, 'x' | 'y'>;
export type WidgetBox = Pick<Widget, 'x' | 'y' | 'w' | 'h'>;
export type Alignment = 'start' | 'center' | 'end';

const historyLimit = 50;
export const defaultGridStep = 8;
export const gridSteps = [4, 8, 16, 24, 32];

export const widgetNames: Record<WidgetKind, string> = {
  history: tr("История"), media: tr("Сейчас играет"), text: tr("Текст"), metric: tr("Показатель"), progress: tr("Шкала"), action: tr("Действие"), page: tr("Переход"), image: tr("Изображение"),
  gauge: tr("Круговой показатель"), clock: tr("Часы"), status: tr("Индикатор связи"), separator: tr("Разделитель"),
};

export function changedDraft(history?: History): Revision | undefined {
  if (!history || history.entries[history.cursor] === history.base.profile) return;
  return { ...history.base, profile: history.entries[history.cursor] };
}

export function sameRevision(a: Revision, b: Revision) {
  return a.generation === b.generation && a.revision === b.revision;
}

export function sameProfile(a: Profile, b: Profile) {
  const serialize = (profile: Profile) => JSON.stringify(profile, (key, value: unknown) => {
    // Bridge omits empty optional fields and may serialize properties in a different order.
    if ((key === 'source' || key === 'target') && value === '') return undefined;
    if (!value || typeof value !== 'object' || Array.isArray(value)) return value;
    const object = value as Record<string, unknown>;
    const keys = Object.keys(object).sort();
    if ((key === 'buttons' || key === 'assets') && keys.length === 0) return undefined;
    return Object.fromEntries(keys.map(name => [name, object[name]]));
  });
  return serialize(a) === serialize(b);
}

export function availableHistory(history: History | undefined, live: Revision) {
  return history && (changedDraft(history) || sameRevision(history.base, live)) ? history : undefined;
}

export function recordEdit(history: History | undefined, live: Revision, edit: (profile: Profile) => Profile) {
  const active = availableHistory(history, live);
  const before = active?.entries[active.cursor] ?? live.profile;
  const after = edit(before);
  if (after === before) return history;
  const entries = (active ? active.entries.slice(0, active.cursor + 1) : [before]).slice(-historyLimit);
  entries.push(after);
  return { base: active?.base ?? live, entries, cursor: entries.length - 1 };
}

export function editPage(profile: Profile, id: string, update: (page: Page) => Page): Profile {
  let changed = false;
  const pages = profile.pages.map(page => {
    if (page.id !== id) return page;
    const next = update(page);
    changed = next !== page;
    return next;
  });
  if (!changed) return profile;
  const page = pages.find(p => p.id === id);
  const modern = page && (page.island !== undefined || page.theme || page.indicators !== undefined ||
    page.dots !== undefined || page.preferredSource || page.widgets.some(w =>
      w.style || w.kind === 'history' || w.kind === 'media' ||
      w.source === 'audio.volume.percent' || w.source === 'reader.battery.percent' ||
      w.source === 'disk.system.used.percent' ||
      ((w.kind === 'gauge' || w.kind === 'progress') && !w.source?.endsWith('.percent'))));
  return { ...profile, version: modern ? 3 : profile.version, pages };
}

export function editWidget(page: Page, id: string, patch: Partial<Widget>): Page {
  const widget = page.widgets.find(item => item.id === id);
  if (!widget || Object.entries(patch).every(([key, value]) => widget[key as keyof Widget] === value)) return page;
  return { ...page, widgets: page.widgets.map(item => item === widget ? { ...widget, ...patch } : item) };
}

export function fitPosition(widget: Widget, profile: Profile, x: number, y: number, step?: number): Coordinates {
  const size = viewport(profile.orientation);
  if (step) {
    x = Math.round(x / step) * step;
    y = Math.round(y / step) * step;
  }
  return { x: clamp(x, 0, size.width - widget.w), y: clamp(y, 0, size.height - widget.h) };
}

export function resizeWidgetBox(widget: WidgetBox, size: { width: number; height: number }, handle: ResizeHandle,
  dx: number, dy: number, step?: number): WidgetBox {
  const snapEdge = (position: number, delta: number) => !delta ? position
    : step ? Math.round((position + delta) / step) * step : position + delta;
  let { x, y } = widget;
  let right = x + widget.w;
  let bottom = y + widget.h;
  if (handle.includes('w')) x = clamp(snapEdge(x, dx), 0, right - 48);
  if (handle.includes('e')) right = clamp(snapEdge(right, dx), x + 48, size.width);
  if (handle.includes('n')) y = clamp(snapEdge(y, dy), 0, bottom - 40);
  if (handle.includes('s')) bottom = clamp(snapEdge(bottom, dy), y + 40, size.height);
  return { x, y, w: right - x, h: bottom - y };
}

export function duplicateWidget(widget: Widget, profile: Profile, offset = 2 * defaultGridStep): Widget {
  let position = fitPosition(widget, profile, widget.x + offset, widget.y + offset);
  if (offset && position.x === widget.x && position.y === widget.y) {
    position = fitPosition(widget, profile, widget.x - offset, widget.y - offset);
  }
  const { group: _group, ...copy } = widget;
  return { ...copy, ...position, id: crypto.randomUUID() };
}

export function shiftWidgetLayer(page: Page, id: string, direction: -1 | 1): Page {
  const source = page.widgets.findIndex(widget => widget.id === id);
  const destination = source + direction;
  if (source < 0 || destination < 0 || destination >= page.widgets.length) return page;
  const widgets = [...page.widgets];
  [widgets[source], widgets[destination]] = [widgets[destination], widgets[source]];
  return { ...page, widgets };
}

export function alignWidget(widget: Widget, profile: Profile, axis: keyof Coordinates, alignment: Alignment) {
  const { width, height } = viewport(profile.orientation);
  const remaining = axis === 'x' ? width - widget.w : height - widget.h;
  const offsets = { start: 0, center: Math.round(remaining / 2), end: remaining };
  return { [axis]: offsets[alignment] };
}

export function orient(profile: Profile, orientation: Orientation): Profile {
  if (profile.orientation === orientation) return profile;
  const before = viewport(profile.orientation);
  const after = viewport(orientation);
  return {
    ...profile, orientation,
    pages: profile.pages.map(page => ({
      ...page,
      widgets: page.widgets.map(widget => {
        const w = Math.max(48, Math.round(widget.w * after.width / before.width));
        const h = Math.max(40, Math.round(widget.h * after.height / before.height));
        return {
          ...widget, w, h,
          x: Math.min(after.width - w, Math.round(widget.x * after.width / before.width)),
          y: Math.min(after.height - h, Math.round(widget.y * after.height / before.height)),
        };
      }),
    })),
  };
}

export function makeWidget(kind: WidgetKind, page: Page, profile: Profile, target?: string): Widget {
  const { width, height } = viewport(profile.orientation);
  const w = width - 64;
  const heights: Partial<Record<WidgetKind, number>> = { history: 128, media: 210, metric: 112, progress: 112, image: 192, gauge: 112, clock: 96, separator: 40 };
  const h = heights[kind] ?? 72;
  const widget: Widget = {
    id: crypto.randomUUID(), label: widgetNames[kind], kind,
    x: 32, y: Math.min(98 + page.widgets.length * 28, height - h - 62), w, h,
  };
  if (kind === 'metric' || kind === 'progress' || kind === 'gauge' || kind === 'history') widget.source = 'cpu.percent';
  if (kind === 'action' || kind === 'image') widget.target = target;
  if (kind === 'image' && target) widget.label = profile.assets?.[target]?.name ?? widget.label;
  if (kind === 'page') widget.target = profile.pages.find(item => item.id !== page.id)?.id ?? page.id;
  return widget;
}

export function withoutPage(profile: Profile, id: string): Profile {
  return {
    ...profile,
    pages: profile.pages.filter(page => page.id !== id).map(page => normalizeGroups({
      ...page, widgets: page.widgets.filter(widget => widget.kind !== 'page' || widget.target !== id),
    })),
    buttons: Object.fromEntries(Object.entries(profile.buttons ?? {}).filter(([, binding]) => (
      binding.kind !== 'page' || binding.target !== id
    ))),
  };
}

export function clamp(value: number, min: number, max: number) {
  return Math.max(min, Math.min(value, max));
}

export function imageIsUsed(profile: Profile, id: string): boolean {
  return profile.pages.some(page => page.widgets.some(widget => (widget.kind === 'image' && widget.target === id) || widget.icon === id));
}

export function alignmentGuides(widgets: Widget[], moving: Widget, size: { width: number; height: number }) {
  const x = new Set(axisPositions(0, size.width));
  const y = new Set(axisPositions(0, size.height));
  for (const widget of widgets) {
    if (widget.id === moving.id) continue;
    for (const pos of axisPositions(widget.x, widget.w)) x.add(pos);
    for (const pos of axisPositions(widget.y, widget.h)) y.add(pos);
  }
  return {
    x: axisPositions(moving.x, moving.w).filter(position => x.has(position)),
    y: axisPositions(moving.y, moving.h).filter(position => y.has(position)),
  };
}

const axisPositions = (origin: number, extent: number) => [origin, origin + extent / 2, origin + extent];
