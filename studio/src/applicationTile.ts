import { tr } from './language';
import { bitmapByteLength, MAX_ASSET_BYTES, MAX_ASSETS, viewport, type ApplicationChoice, type MonoAsset, type Profile } from '../../protocol/types';
import { editPage, makeWidget } from './profileEdit';

export function addAppTile(profile: Profile, pageId: string, app: Pick<ApplicationChoice, 'id' | 'label'>, icon?: MonoAsset, slotId?: string) {
  const page = profile.pages.find(p => p.id === pageId);
  const slot = page?.widgets.find(w => w.id === slotId && w.kind === 'action');
  if (slotId !== undefined && !slot) throw new Error(tr("Плитка больше не существует. Выберите её заново."));
  if (!page || (!slot && page.widgets.length >= 32)) throw new Error(tr("Выберите страницу со свободным местом"));
  const sameName = slot?.label.trim().toLowerCase() === app.label.trim().toLowerCase();
  const widget = slot ? { ...slot, target: app.id, icon: sameName ? slot.icon : undefined,
    style: slot.style && { ...slot.style, symbol: sameName ? slot.style.symbol : 'app' } } : makeWidget('action', page, profile, app.id);
  widget.label = app.label;
  const { width, height } = viewport(profile.orientation);
  if (!slot) widget.w = Math.min(256, Math.max(192, 84 + Array.from(app.label).length * 13));
  // Prefer an empty slot, keeping controls away from the system bars.
  let placed = !!slot;
  slots: for (let y = 98; !slot && y <= height - 60 - widget.h; y += 8) {
    for (let x = 32; x <= width - 32 - widget.w; x += 8) {
      if (page.widgets.every(w => w.x >= x + widget.w + 8 || w.x + w.w + 8 <= x ||
        w.y >= y + widget.h + 8 || w.y + w.h + 8 <= y)) {
        Object.assign(widget, { x, y });
        placed = true;
        break slots;
      }
    }
  }

  let assets = profile.assets;
  if (icon) {
    const images = Object.entries(assets ?? {});
    const existing = images.find(([, a]) => a.bits === icon.bits && a.width === icon.width && a.height === icon.height);
    if (existing) widget.icon = existing[0];
    else if (images.length < MAX_ASSETS && images.reduce((n, [, a]) => n + bitmapByteLength(a), bitmapByteLength(icon)) <= MAX_ASSET_BYTES) {
      widget.icon = crypto.randomUUID();
      assets = { ...assets, [widget.icon]: icon };
    }
  }
  if (widget.icon && widget.style) widget.style.symbol = undefined;
  const next = editPage(profile, pageId, p => ({
    ...p, widgets: slot ? p.widgets.map(w => w === slot ? widget : w) : [...p.widgets, widget],
  }));
  return { profile: { ...next, assets }, widget, placed };
}
