import { viewport, type Page, type Profile, type Widget } from '../../protocol/types';
import type { Coordinates } from './profileEdit';

export function groupWidgets(page: Page, selectedIDs: ReadonlySet<string>): Page {
  const selected = page.widgets.filter(widget => selectedIDs.has(widget.id));
  if (selected.length < 2) return page;
  const groups = new Set(selected.flatMap(widget => widget.group ? [widget.group] : []));
  const [firstGroup] = groups;
  const group = firstGroup ?? crypto.randomUUID();
  let changed = false;
  const widgets = page.widgets.map(widget => {
    if (widget.group === group || (!selectedIDs.has(widget.id) && !groups.has(widget.group ?? ''))) return widget;
    changed = true;
    return { ...widget, group };
  });
  return changed ? { ...page, widgets } : page;
}

function withoutGroup({ group: _group, ...widget }: Widget): Widget {
  return widget;
}

export function ungroupWidget(page: Page, id: string): Page {
  const group = page.widgets.find(widget => widget.id === id)?.group;
  if (!group) return page;
  return { ...page, widgets: page.widgets.map(widget => widget.group === group ? withoutGroup(widget) : widget) };
}

export function normalizeGroups(page: Page): Page {
  const counts = new Map<string, number>();
  for (const { group } of page.widgets) {
    if (group) counts.set(group, (counts.get(group) ?? 0) + 1);
  }
  let changed = false;
  const widgets = page.widgets.map(widget => {
    if (!widget.group || counts.get(widget.group) !== 1) return widget;
    changed = true;
    return withoutGroup(widget);
  });
  return changed ? { ...page, widgets } : page;
}

export function removeWidget(page: Page, id: string): Page {
  const widgets = page.widgets.filter(widget => widget.id !== id);
  return widgets.length === page.widgets.length ? page : normalizeGroups({ ...page, widgets });
}

function movesWith(widget: Widget, anchor: Widget): boolean {
  return widget === anchor || (anchor.group !== undefined && widget.group === anchor.group);
}

export function fitGroupDelta(page: Page, widgetId: string, profile: Profile, x: number, y: number, step?: number): Coordinates | undefined {
  const anchor = page.widgets.find(widget => widget.id === widgetId);
  if (!anchor) return;

  const { width, height } = viewport(profile.orientation);
  const group = page.widgets.filter(widget => movesWith(widget, anchor));
  const left = Math.min(...group.map(widget => widget.x));
  const top = Math.min(...group.map(widget => widget.y));
  const right = Math.max(...group.map(widget => widget.x + widget.w));
  const bottom = Math.max(...group.map(widget => widget.y + widget.h));
  if (step) {
    x = Math.round(x / step) * step;
    y = Math.round(y / step) * step;
  }
  return {
    x: Math.max(-left, Math.min(x - anchor.x, width - right)),
    y: Math.max(-top, Math.min(y - anchor.y, height - bottom)),
  };
}

export function moveGroup(page: Page, widgetId: string, delta: Coordinates): Page {
  const anchor = page.widgets.find(widget => widget.id === widgetId);
  if (!anchor || (!delta.x && !delta.y)) return page;
  return {
    ...page,
    widgets: page.widgets.map(widget => movesWith(widget, anchor)
      ? { ...widget, x: widget.x + delta.x, y: widget.y + delta.y }
      : widget),
  };
}
