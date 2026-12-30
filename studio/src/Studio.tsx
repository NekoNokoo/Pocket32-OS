import { tr } from './language';
import { StartupSettings } from './StartupSettings';
import { useEffect, useRef, useState, type CSSProperties, type KeyboardEvent } from 'react';
import { bitmapByteLength, MAX_ASSETS, MAX_ASSET_BYTES, MAX_MESSAGE, viewport, type MonoAsset, type Orientation, type Page, type Profile, type ProfileRecord, type Widget, type WidgetKind } from '../../protocol/types';
import { EInkScreen, type ResizeHandle } from '../../simulator/EInkScreen';
import { makeFrame } from '../../simulator/render';
import { useDeviceClock } from '../../simulator/deviceClock';
import { ButtonInspector } from './ButtonInspector';
import { ApplicationPicker } from './ApplicationPicker';
import { addAppTile } from './applicationTile';
import { AssetLibrary } from './AssetLibrary';
import { importMonoImage } from './monoImport';
import { ConnectionGate, Shell } from './Shell';
import { WidgetInspector } from './WidgetInspector';
import { ProfileLibrary } from './ProfileLibrary';
import { monitoringPage, monitoringPresets, monitoringProfile, type MonitoringPreset } from './monitoringPresets';
import { WorkspaceHelp } from './WorkspaceHelp';
import { DeviceManager } from './DeviceManager';
import { ProcessManager } from './ProcessManager';
import { InstalledApplications } from './InstalledApplications';
import { NetworkInterfaces } from './NetworkInterfaces';
import { MacroManager } from './MacroManager';
import { ShortcutManager } from './ShortcutManager';
import { StudioPreview, usePreviewAction } from './StudioPreview';
import { LayerPanel } from './LayerPanel';
import { fitGroupDelta, groupWidgets, moveGroup, removeWidget, ungroupWidget } from './groupEdit';
import { BridgeError, useBridge } from './connection';
import {
  alignmentGuides, availableHistory, changedDraft, clamp, defaultGridStep, duplicateWidget, editPage, editWidget,
  gridSteps, makeWidget,
  imageIsUsed, orient, recordEdit, resizeWidgetBox, sameProfile, sameRevision, shiftWidgetLayer, withoutPage,
  type Coordinates, type History, type Revision, type WidgetBox,
} from './profileEdit';
import { WidgetLibrary, PageStyle } from './DictelloControls';
import { DictelloGallery } from './DictelloGallery';
import './editor.css';
import { PageThumbnail, ToolIcon } from './StudioTools';
import type { DeviceStatus } from '../../protocol/types';

type Drag = { base: Revision; pageId: string; widgetId: string; delta?: Coordinates; box?: WidgetBox };
type Editor = { history?: History; drag?: Drag };
type CopiedWidget = { profileId: string; pageId: string; widget: Widget };

function applyDrag(page: Page, drag: Drag) {
  if (drag.box) return editWidget(page, drag.widgetId, drag.box);
  return drag.delta ? moveGroup(page, drag.widgetId, drag.delta) : page;
}

export function Studio() {
  const bridge = useBridge('studio');
  const minute = useDeviceClock();
  const previewExecution = usePreviewAction(bridge);
  const [editor, setEditor] = useState<Editor>({});
  const [pageId, setPage] = useState('');
  const [pagePreset, setPagePreset] = useState<MonitoringPreset | 'rounds'>('summary');
  const [widgetId, setWidget] = useState('');
  const [clipboard, setClipboard] = useState<CopiedWidget>();
  const [layerSelection, setLayerSelection] = useState<{ pageId: string; ids: ReadonlySet<string> }>();
  const [readerState, setReaderState] = useState<DeviceStatus['state']>();
  const [zoom, setZoom] = useState(100);
  const [snap, setSnap] = useState(false);
  const [gridStep, setGridStep] = useState(defaultGridStep);
  const [saving, setSaving] = useState(false);
  const [unconfirmedPublish, setUnconfirmedPublish] = useState<Revision>();
  const [assigning, setAssigning] = useState(false);
  const [previewMode, setPreviewMode] = useState(false);
  const previewButton = useRef<HTMLButtonElement>(null);
  const focusEditor = useRef(false);
  useEffect(() => {
    if (!previewMode && focusEditor.current) {
      previewButton.current?.focus();
      focusEditor.current = false;
    }
  }, [previewMode]);
  const [notice, setNotice] = useState<{ text: string; error?: boolean }>();

  useEffect(() => {
    if (!notice || notice.error) return;
    const timer = window.setTimeout(() => setNotice(undefined), 5500);
    return () => clearTimeout(timer);
  }, [notice]);

  const editorVisible = !!bridge.record && bridge.status !== 'idle' && bridge.status !== 'connecting';
  useEffect(() => {
    if (!editorVisible) setEditor(previous => previous.drag ? { history: previous.history } : previous);
  }, [editorVisible]);

  useEffect(() => {
    const saved = bridge.record;
    if (!unconfirmedPublish || !saved || bridge.status !== 'online' || editor.drag) return;
    const draft = changedDraft(editor.history);
    if (draft?.profile !== unconfirmedPublish.profile || bridge.generation !== unconfirmedPublish.generation) {
      setUnconfirmedPublish(undefined);
      return;
    }
    if (saved.revision <= unconfirmedPublish.revision) return;
    setUnconfirmedPublish(undefined);
    if (saved.revision === unconfirmedPublish.revision + 1 && sameProfile(saved.profile, unconfirmedPublish.profile)) {
      setEditor({});
      setNotice({ text: tr("Опубликована ревизия ") + saved.revision });
    }
  }, [bridge.record, bridge.status, bridge.generation, editor, unconfirmedPublish]);

  const galleryButton = useRef<HTMLButtonElement>(null);
  const devicesButton = useRef<HTMLButtonElement>(null);
  const dirty = !!changedDraft(editor.history);
  useEffect(() => {
    if (!dirty) return;
    function warn(event: BeforeUnloadEvent) {
      event.preventDefault();
      event.returnValue = true;
    }
    window.addEventListener('beforeunload', warn);
    return () => window.removeEventListener('beforeunload', warn);
  }, [dirty]);

  if (!bridge.record || !editorVisible) {
    return <Shell role="studio" bridge={bridge}><ConnectionGate bridge={bridge} /></Shell>;
  }

  const live: Revision = { ...bridge.record, generation: bridge.generation };
  const history = availableHistory(editor.history, live);
  const draft = changedDraft(history);
  const drag = editor.drag;
  const current = draft ?? drag?.base ?? live;
  const { profile, revision } = current;
  const position = Math.max(0, profile.pages.findIndex(page => page.id === pageId));
  const page = profile.pages[position];
  const preview = drag?.pageId === page.id ? applyDrag(page, drag) : page;
  const markedLayers = new Set(layerSelection?.pageId === page.id
    ? page.widgets.filter(widget => layerSelection.ids.has(widget.id)).map(widget => widget.id)
    : []);
  const selected = preview.widgets.find(widget => widget.id === widgetId);
  const freeTiles = page.widgets.filter(w => w.kind === 'action' && w.target?.startsWith('unassigned.'));
  const slot = assigning && selected?.kind === 'action' ? selected : undefined;
  const canAssign = bridge.mode === 'windows' && bridge.status === 'online' && !saving && !drag;
  const assign = (pageId: string, id: string) => {
    setPage(pageId);
    setWidget(id);
    setLayerSelection(undefined);
    setPreviewMode(false);
    setAssigning(true);
  };
  const layer = page.widgets.findIndex(widget => widget.id === selected?.id);
  const size = viewport(profile.orientation);
  const outdated = !!draft && !sameRevision(draft, live);
  const editingLocked = saving || !!drag;
  const copied = clipboard?.profileId === profile.id ? clipboard.widget : undefined;
  const canPaste = !!copied && page.widgets.length < 32 &&
    (copied.kind !== 'page' || profile.pages.some(item => item.id === copied.target)) &&
    (copied.kind !== 'image' || (!!copied.target && Object.hasOwn(profile.assets ?? {}, copied.target))) &&
    (!copied.icon || Object.hasOwn(profile.assets ?? {}, copied.icon));
  const moving = drag?.delta && preview.widgets.find(widget => widget.id === drag.widgetId);
  const guides = moving ? alignmentGuides(page.widgets.filter(widget => !moving.group || widget.group !== moving.group), moving, size) : undefined;
  const defaultAction = bridge.actions[0]?.id;
  const defaultImage = Object.keys(profile.assets ?? {})[0];
  const frame = makeFrame(size, preview, profile.assets, (position + 1) + ' / ' + profile.pages.length, {
    version: profile.version, telemetry: bridge.sample?.data, status: tr("Редактор"), minute, online: bridge.status === 'online',
    actionsEnabled: true, selected: selected?.id,
  });

  const changeProfile = (update: (profile: Profile) => Profile) => {
    if (editingLocked) return;
    setEditor(previous => ({ history: recordEdit(previous.history, live, update) }));
    setNotice(undefined);
  };
  const changePage = (update: (page: Page) => Page) => {
    changeProfile(p => editPage(p, page.id, update));
  };
  const changeWidget = (id: string, patch: Partial<Widget>) => {
    changeProfile(p => {
      const next = editPage(p, page.id, item => editWidget(item, id, patch));
      return next !== p && patch.fontSize !== undefined && next.version === 1 ? { ...next, version: 2 } : next;
    });
  };
  const moveCursor = (direction: -1 | 1) => {
    if (editingLocked) return;
    setEditor(previous => {
      const active = availableHistory(previous.history, live);
      if (!active) return previous;
      const cursor = clamp(active.cursor + direction, 0, active.entries.length - 1);
      return { history: { ...active, cursor } };
    });
    setNotice(undefined);
  };
  const startMove = (widget: Widget) => {
    setEditor(previous => ({ ...previous, drag: { base: live, pageId: page.id, widgetId: widget.id } }));
  };
  const moveWidget = (widget: Widget, x: number, y: number) => {
    const next = fitGroupDelta(page, widget.id, profile, x, y, snap ? gridStep : undefined);
    if (!next) return;
    setEditor(previous => {
      const active = previous.drag;
      if (!active || active.widgetId !== widget.id || (active.delta?.x === next.x && active.delta.y === next.y)) {
        return previous;
      }
      return { ...previous, drag: { ...active, delta: next } };
    });
    setNotice(undefined);
  };
  const resizeWidget = (widget: Widget, handle: ResizeHandle, dx: number, dy: number) => {
    const next = resizeWidgetBox(widget, size, handle, dx, dy, snap ? gridStep : undefined);
    setEditor(previous => {
      const active = previous.drag;
      if (!active || active.widgetId !== widget.id) return previous;
      const last = active.box ?? widget;
      if (last.x === next.x && last.y === next.y && last.w === next.w && last.h === next.h) return previous;
      return { ...previous, drag: { ...active, box: next } };
    });
    setNotice(undefined);
  };
  const endMove = (widget: Widget, cancel?: boolean) => {
    setEditor(previous => {
      const active = previous.drag;
      if (!active || active.widgetId !== widget.id) return previous;
      const history = cancel ? previous.history : recordEdit(previous.history, active.base,
        p => editPage(p, active.pageId, page => applyDrag(page, active)));
      return { history };
    });
  };
  const appendPage = (next: Page, ...rest: Page[]) => {
    if (profile.pages.length + rest.length >= 12) return;
    changeProfile(p => ({ ...p, version: next.island ? 3 : p.version, pages: [...p.pages, next, ...rest] }));
    selectPage(next.id);
  };
  const addWidget = (kind: WidgetKind, initial?: Partial<Widget>) => {
    const target = initial?.target ?? (kind === 'image' ? defaultImage : defaultAction);
    if (page.widgets.length >= 32 || ((kind === 'image' || kind === 'action') && !target)) return;
    const next = { ...makeWidget(kind, page, profile, target), ...initial };
    changePage(p => ({ ...p, widgets: [...p.widgets, next] }));
    setWidget(next.id);
  };
  const duplicateSelected = (widget: Widget) => {
    if (page.widgets.length >= 32) return;
    const next = duplicateWidget(widget, profile);
    changePage(p => ({ ...p, widgets: [...p.widgets, next] }));
    setWidget(next.id);
  };
  const copyWidget = (widget: Widget) => {
    setClipboard({ profileId: profile.id, pageId: page.id, widget });
    setNotice({ text: tr("Виджет скопирован") });
  };
  const pasteWidget = () => {
    if (!copied || !canPaste) return;
    const box = { ...copied, w: Math.min(copied.w, size.width), h: Math.min(copied.h, size.height) };
    const next = duplicateWidget(box, profile, clipboard?.pageId === page.id ? undefined : 0);
    changeProfile(p => {
      const updated = editPage(p, page.id, item => ({ ...item, widgets: [...item.widgets, next] }));
      return next.fontSize !== undefined && updated.version === 1 ? { ...updated, version: 2 } : updated;
    });
    setWidget(next.id);
  };
  const deleteWidget = (id: string) => changePage(page => removeWidget(page, id));
  const editorKeys = (event: KeyboardEvent<HTMLElement>) => {
    const target = event.target;
    if (editingLocked || event.defaultPrevented || event.repeat || event.altKey || event.nativeEvent.isComposing ||
        !(target instanceof Element) || target.closest('input, textarea, select, [contenteditable], dialog')) return;

    const command = event.ctrlKey || event.metaKey;
    const key = event.key.toLowerCase();
    if (command && (key === 'z' || (key === 'y' && !event.shiftKey))) {
      const direction = key === 'y' || event.shiftKey ? 1 : -1;
      if (!history || history.cursor + direction < 0 || history.cursor + direction >= history.entries.length) return;
      event.preventDefault();
      event.currentTarget.focus({ preventScroll: true });
      moveCursor(direction);
    } else if (selected && !event.shiftKey && command && key === 'd' && page.widgets.length < 32) {
      event.preventDefault();
      event.currentTarget.focus({ preventScroll: true });
      duplicateSelected(selected);
    } else if (selected && !event.shiftKey && command && key === 'c' && window.getSelection()?.isCollapsed !== false) {
      event.preventDefault();
      copyWidget(selected);
    } else if (!event.shiftKey && command && key === 'v' && canPaste) {
      event.preventDefault();
      event.currentTarget.focus({ preventScroll: true });
      pasteWidget();
    } else if (selected && !event.shiftKey && !command && (key === 'delete' || key === 'backspace')) {
      event.preventDefault();
      event.currentTarget.focus({ preventScroll: true });
      deleteWidget(selected.id);
    }
  };
  const publish = async () => {
    if (!draft || editingLocked || outdated) return;
    setSaving(true);
    setUnconfirmedPublish(undefined);
    setNotice(undefined);
    try {
      const message = await bridge.request('profile.update', { revision: draft.revision, profile: draft.profile });
      if (message.type !== 'profile.saved') throw new Error(tr("Bridge не подтвердил публикацию"));
      setEditor({});
      setNotice({ text: tr("Опубликована ревизия ") + (message.payload as ProfileRecord).revision });
    } catch (error) {
      if (error instanceof BridgeError && (error.code === 'disconnected' || error.code === 'timeout')) {
        setUnconfirmedPublish(draft);
      }
      const text = error instanceof BridgeError && error.code === 'invalid_profile'
        ? tr("Проверьте названия, параметры и назначения в профиле.")
        : (error as Error).message;
      setNotice({ text, error: true });
    } finally {
      setSaving(false);
    }
  };
  const createProfile = () => {
    const id = crypto.randomUUID();
    const firstPage = crypto.randomUUID();
    changeProfile(current => ({
      version: 1, id, title: tr("Новый профиль"), orientation: current.orientation, refreshMs: current.refreshMs,
      pages: [{ id: firstPage, title: tr("Главная"), widgets: [] }],
    }));
    selectPage(firstPage);
  };
  const copyProfile = () => {
    const id = crypto.randomUUID();
    changeProfile(profile => ({ ...profile, id, title: Array.from(tr("Копия · ") + profile.title).slice(0, 60).join('') }));
  };
  const importProfile = async (file: File) => {
    if (editingLocked || draft || bridge.status !== 'online') return;
    setSaving(true);
    setNotice(undefined);
    try {
      if (file.size > MAX_MESSAGE) throw new Error(tr("Файл профиля слишком большой"));
      let decoded: unknown;
      try {
        decoded = JSON.parse(await file.text());
      } catch {
        throw new Error(tr("В файле профиля некорректный JSON"));
      }
      const valid = await bridge.request('profile.validate', decoded);
      if (valid.type !== 'profile.validated') throw new Error(tr("Bridge не подтвердил формат профиля"));
      const imported = { ...(valid.payload as Profile), id: crypto.randomUUID() };
      changeProfile(() => imported);
      selectPage('');
      setNotice({ text: tr("Импортирован черновик") });
    } catch (error) {
      setNotice({ text: (error as Error).message, error: true });
    } finally {
      setSaving(false);
    }
  };
  const addImage = async (load: () => Promise<MonoAsset>) => {
    if (editingLocked) return;
    const existing = Object.values(profile.assets ?? {});
    if (existing.length >= MAX_ASSETS) return;
    setSaving(true);
    setNotice(undefined);
    try {
      const image = await load();
      const used = existing.reduce((total, asset) => total + bitmapByteLength(asset), 0);
      if (used + bitmapByteLength(image) > MAX_ASSET_BYTES) {
        throw new Error(tr("Изображения не помещаются в профиль. Удалите неиспользуемый ресурс или импортируйте изображение меньшего размера."));
      }
      const id = crypto.randomUUID();
      changeProfile(current => ({ ...current, assets: { ...current.assets, [id]: image } }));
    } catch (error) {
      setNotice({ text: (error as Error).message, error: true });
    } finally {
      setSaving(false);
    }
  };
  const importActionIcon = (id: string) => {
    if (bridge.status !== 'online') return;
    void addImage(async () => {
      const response = await bridge.request('asset.actionIcon', { id });
      if (response.type !== 'asset.actionIcon.result') throw new Error(tr("Bridge не вернул иконку приложения"));
      return (response.payload as { asset: MonoAsset }).asset;
    });
  };
  const removeImage = (id: string) => {
    changeProfile(current => {
      if (!current.assets || imageIsUsed(current, id)) return current;
      const assets = { ...current.assets };
      delete assets[id];
      return { ...current, assets: Object.keys(assets).length ? assets : undefined };
    });
  };
  const chooseProfile = async (kind: 'profile.activate' | 'profile.delete', id: string) => {
    if (editingLocked || draft || bridge.status !== 'online') return;
    setSaving(true);
    setNotice(undefined);
    try {
      const response = await bridge.request(kind, { id, revision: live.revision });
      if (response.type !== 'profile.saved') throw new Error(tr("Bridge не подтвердил изменение библиотеки"));
      setEditor({});
      if (kind === 'profile.activate') selectPage('');
    } catch (error) {
      setNotice({ text: (error as Error).message, error: true });
    } finally {
      setSaving(false);
    }
  };
  const reload = () => {
    setEditor({});
    setNotice(undefined);
  };
  const selectPage = (id: string) => {
    setPage(id);
    setWidget('');
    setLayerSelection(undefined);
  };
  const markLayer = (id: string, checked: boolean) => {
    setLayerSelection(previous => {
      const ids = new Set(previous?.pageId === page.id ? previous.ids : []);
      if (checked) ids.add(id);
      else ids.delete(id);
      return { pageId: page.id, ids };
    });
  };
  if (previewMode) {
    return <Shell role="studio" bridge={bridge}>
      <StudioPreview profile={profile} initialPage={page.id} revision={draft ? undefined : live.revision} minute={minute}
        bridge={bridge} execution={previewExecution} onAssign={canAssign ? assign : undefined} onExit={() => {
          focusEditor.current = true;
          setPreviewMode(false);
        }} />
    </Shell>;
  }
  return (
    <Shell role="studio" bridge={bridge} onKeyDown={editorKeys} tools={<>
      {bridge.mode === 'windows' && <button className="reader-badge" id="reader-connection"
        data-online={bridge.status === 'online' && readerState === 'online'} onClick={() => devicesButton.current?.click()}>
        {bridge.status !== 'online' ? tr("Bridge недоступен") : readerState === 'online' ? tr("X4 Pro подключён") :
          readerState === 'paired' ? tr("X4 Pro · нет связи") : readerState === 'disabled' ? tr("X4 Pro · LAN выключен") : readerState ? tr("Подключить X4 Pro") : tr("Проверяем подключение…")}
      </button>}
      <div className="publish-bar">
        <button ref={previewButton} className="quiet" type="button" disabled={editingLocked}
          onClick={() => setPreviewMode(true)}><ToolIcon name="eye" />{tr("Предпросмотр")}</button>
        <button className="primary publish" type="button" onClick={() => void publish()}
          disabled={!draft || editingLocked || outdated || bridge.status !== 'online'}>
          <ToolIcon name="upload" />{saving ? tr("Публикация…") : tr("Отправить на ридер")}
        </button>
      </div>

    </>}>
      <div className="editor-layout">
        <aside className="editor-sidebar">
          <div className="sidebar-scroll">
          <a className="profile-link" href="#profiles"><ToolIcon name="user"/><span>{profile.title || tr("Профиль без названия")}</span><b>⌄</b></a>
          <fieldset disabled={editingLocked} className="panel page-panel" id="pages">
            <div className="panel-heading">
              <h2>{tr("Страницы")}</h2>
              <button type="button" className="icon-button" aria-label={tr("Добавить страницу")} title={tr("Добавить страницу")}
                onClick={() => appendPage({
                  id: crypto.randomUUID(), title: tr("Страница ") + (profile.pages.length + 1), widgets: [],
                })} disabled={profile.pages.length >= 12}>+</button>
            </div>
            <div className="list page-strip">
              {profile.pages.map((item, index) => (
                <button type="button" key={item.id} aria-pressed={item.id === page.id}
                  onClick={() => selectPage(item.id)}>
                  <PageThumbnail profile={profile} page={item} index={index} minute={minute} telemetry={bridge.sample?.data} />
                  <span>{item.title || tr("Без названия")}</span>
                </button>
              ))}
            </div>
          </fieldset>
          <nav className="section-links" aria-label={tr("Разделы редактора")}>
            <a href="#pages">{tr("Страницы")}</a>
            <a href="#widgets">{tr("Виджеты")}</a>
            <a href="#pc-tools" title={tr("Инструменты ПК")}>{tr("ПК")}</a>
            <a href="#profiles">{tr("Профили")}</a>
            <a href="#layers">{tr("Слои")}</a>
          </nav>
          <fieldset id="widgets" disabled={editingLocked} className="panel widget-library">
            <DictelloGallery trigger={galleryButton} current={profile} minute={minute} telemetry={bridge.sample?.data}
              mayCreate={!draft && bridge.catalog?.revision === live.revision && bridge.catalog.profiles.length < 16}
              onNew={next => { changeProfile(() => next); selectPage(next.pages[0].id); }} onAppend={appendPage} />
            {bridge.mode === 'windows' && freeTiles.length > 0 &&
              <section className="free-tiles" aria-label={tr("Свободные плитки")}>
                <h2>{tr("Свободные плитки")} <span>{freeTiles.length}</span></h2>
                <p>{tr("Выберите плитку, чтобы назначить приложение.")}</p>
                <div>{freeTiles.map(tile => <button type="button" className="quiet" key={tile.id}
                  aria-label={tr("Настроить плитку «") + tile.label + '»'} disabled={!canAssign}
                  onClick={() => assign(page.id, tile.id)}><span aria-hidden="true">＋</span>{tile.label}</button>)}</div>
              </section>}
            <h2>{tr("Добавить виджет")}</h2>
            {bridge.mode === 'windows' && <ApplicationPicker bridge={bridge} profile={profile} slot={slot} key={slot?.id ?? 'library'}
              onClose={() => setAssigning(false)} full={!slot && page.widgets.length >= 32}
              onAdd={(item, icon) => {
                const tile = addAppTile(profile, page.id, item, icon, slot?.id);
                changeProfile(() => tile.profile);
                setWidget(tile.widget.id);
                setNotice({ text: slot ? tr("Назначено «") + item.label + tr("». Опубликуйте профиль, чтобы обновить ридер.") :
                  tile.placed ? tr("Плитка добавлена. Опубликуйте профиль.") :
                  tr("Плитка добавлена поверх других виджетов. Переместите её перед публикацией.") });
              }} />}
            <WidgetLibrary full={page.widgets.length >= 32} action={defaultAction} image={defaultImage} onAdd={addWidget} />
          </fieldset>
          <fieldset disabled={editingLocked} className="panel">
            <label>{tr("Пресет страницы")}
              <select value={pagePreset} disabled={profile.pages.length >= 12}
                onChange={event => setPagePreset(event.target.value as typeof pagePreset)}>
                <option value="rounds" disabled={profile.pages.length > 9}>{tr("Все три с круговыми шкалами")}</option>
                {Object.entries(monitoringPresets).map(([id, title]) => <option key={id} value={id}>{title}</option>)}
              </select>
            </label>
            {pagePreset === 'rounds' ? <>
              <button type="button" className="quiet" disabled={profile.pages.length > 9}
                onClick={() => appendPage(monitoringPage('summary', profile.orientation),
                  monitoringPage('gaming', profile.orientation), monitoringPage('thermal', profile.orientation))}>
                {tr("Добавить 3 страницы")}
              </button>
              {profile.pages.length > 9 && <p>{tr("Нужно три свободных места. Можно добавить страницы по одной.")}</p>}
            </> : <button type="button" className="quiet" disabled={profile.pages.length >= 12}
              onClick={() => appendPage(monitoringPage(pagePreset, profile.orientation, bridge.sample?.data))}>{tr("Добавить пресет")}</button>}
          </fieldset>
          <section id="pc-tools" className="panel pc-tools" aria-label={tr("Инструменты ПК")}>
            <h2>{tr("Инструменты ПК")}</h2>
            <ProcessManager bridge={bridge} />
            <InstalledApplications bridge={bridge} />
            <NetworkInterfaces bridge={bridge} />
            <MacroManager bridge={bridge} />
            <ShortcutManager bridge={bridge} />
          </section>
          <ProfileLibrary catalog={bridge.catalog} revision={live.revision} profile={profile}
            disabled={editingLocked || bridge.status !== 'online'} dirty={!!draft}
            onNew={createProfile} onMonitoring={orientation => {
              const next = monitoringProfile(profile, bridge.sample?.data, orientation);
              changeProfile(() => next);
              selectPage(next.pages[0].id);
            }} onCopy={copyProfile} onImport={file => void importProfile(file)}
            onChoose={(kind, id) => void chooseProfile(kind, id)} />
          <AssetLibrary profile={profile} disabled={editingLocked}
            applications={bridge.mode === 'windows' ? bridge.actions.filter(action => action.kind === 'application') : []}
            iconAvailable={bridge.status === 'online'} onImportIcon={importActionIcon}
            onImport={file => void addImage(() => importMonoImage(file, size))} onRemove={removeImage} />
          <LayerPanel page={page} selected={selected} marked={markedLayers} locked={editingLocked}
            onSelect={setWidget} onMark={markLayer} onGroup={() => {
              changePage(page => groupWidgets(page, markedLayers));
              setLayerSelection(undefined);
            }} onUngroup={id => changePage(page => ungroupWidget(page, id))} />
          </div>
          <div className="sidebar-footer">
      <WorkspaceHelp windows={bridge.mode === 'windows'} openGallery={() => galleryButton.current?.click()}
        openDevices={() => devicesButton.current?.click()} />
      <DeviceManager bridge={bridge} trigger={devicesButton} onStatus={setReaderState} />
      {bridge.mode === 'windows' && <StartupSettings bridge={bridge} />}
          </div>
        </aside>

        <div className="stage studio-stage" data-snap={snap} style={{
          '--grid-x': `${100 * gridStep / size.width}%`, '--grid-y': `${100 * gridStep / size.height}%`,
        } as CSSProperties}>
          <div className="stage-toolbar">
            <a href="#widgets" className="add-widget"><ToolIcon name="plus"/>{tr("Виджет")}</a>
        <div className="editor-actions">
          <div className="editor-history" role="group" aria-label={tr("История изменений")}>
            <button className="quiet" type="button" aria-keyshortcuts="Control+Z Meta+Z" onClick={() => moveCursor(-1)}
              disabled={editingLocked || !history || history.cursor === 0} aria-label={tr("Отменить")} title={tr("Отменить")}><ToolIcon name="undo"/></button>
            <button className="quiet" type="button" aria-keyshortcuts="Control+Y Control+Shift+Z Meta+Shift+Z" onClick={() => moveCursor(1)}
              disabled={editingLocked || !history || history.cursor >= history.entries.length - 1} aria-label={tr("Повторить")} title={tr("Повторить")}><ToolIcon name="redo"/></button>
          </div>
        </div>
            <label className="zoom"><ToolIcon name="zoom"/>
              <select aria-label={tr("Масштаб холста")} value={zoom} onChange={event => setZoom(Number(event.target.value))}>
                {[50,75,100,125,150,200].map(level => <option key={level} value={level}>{level} %</option>)}
              </select>
            </label>
          </div>
          <div className="stage-header">
            <div className="canvas-pages">
              <button type="button" aria-label={tr("На страницу назад")} disabled={editingLocked || !position}
                onClick={() => selectPage(profile.pages[position - 1].id)}>‹</button>
              <select aria-label={tr("Страница на холсте")} value={position} disabled={editingLocked}
                onChange={event => selectPage(profile.pages[Number(event.target.value)].id)}>
                {profile.pages.map((item, index) => <option value={index} key={item.id}>
                  {index + 1} / {profile.pages.length} · {item.title || tr("Страница без названия")}
                </option>)}
              </select>
              <button type="button" aria-label={tr("На страницу вперёд")} disabled={editingLocked || position + 1 >= profile.pages.length}
                onClick={() => selectPage(profile.pages[position + 1].id)}>›</button>
            </div>
            <span className="frame-spec">{size.width} × {size.height}</span>
          </div>
          <div className="canvas-scroll" style={{'--zoom': zoom / 100} as CSSProperties}>
          <div className={'device-frame ' + profile.orientation}>
            <EInkScreen frame={frame} page={preview} editing selected={selected?.id} refreshMs={0} guides={guides}
              onWidget={widget => setWidget(widget.id)}
              onAssign={canAssign ? widget => assign(page.id, widget.id) : undefined}
              onMoveStart={startMove} onMoveEnd={endMove} onMove={saving ? undefined : moveWidget}
              onResize={saving ? undefined : resizeWidget} />
          </div>
          </div>
          <div className="stage-footer">
            <div className="editor-actions">
          <button className="quiet editor-snap" type="button" aria-pressed={snap}
            title={tr("Привязка при перемещении виджета")} onClick={() => setSnap(!snap)} disabled={editingLocked}>{tr("Сетка")} {gridStep} px</button>
          <select className="editor-grid-step" aria-label={tr("Шаг сетки")} title={tr("Шаг сетки")}
            value={gridStep} onChange={event => setGridStep(Number(event.target.value))} disabled={editingLocked}>
            {gridSteps.map(step => <option key={step} value={step}>{step} px</option>)}
          </select>
        </div>
        <span className="revision">{outdated ? tr("В Bridge есть новая ревизия") : draft ? tr("Есть изменения") : tr("Ревизия ") + revision}</span>
        {notice && <span className={notice.error ? 'error' : 'success'} role={notice.error ? 'alert' : 'status'}>{notice.text}</span>}
        {outdated && <button className="quiet" type="button" onClick={reload} disabled={editingLocked}>{tr("Загрузить ревизию Bridge")}</button>}
          </div>
        </div>

        <aside className="editor-inspector" aria-label={tr("Свойства")} key={selected?.id ?? page.id}>
          <fieldset disabled={editingLocked} className="panel-group">
            {selected ? (
              <WidgetInspector execution={previewExecution} revision={draft || bridge.status !== 'online' ? undefined : live.revision}
                windows={bridge.mode === 'windows'} key={selected.id} widget={selected} profile={profile} actions={bridge.actions} telemetry={bridge.sample?.data}
                onAssign={canAssign ? () => assign(page.id, selected.id) : undefined}
                onChange={patch => changeWidget(selected.id, patch)}
                onDuplicate={page.widgets.length < 32 ? () => duplicateSelected(selected) : undefined}
                onLayerBack={layer > 0 ? () => changePage(p => shiftWidgetLayer(p, selected.id, -1)) : undefined}
                onLayerForward={layer < page.widgets.length - 1 ? () => changePage(p => shiftWidgetLayer(p, selected.id, 1)) : undefined}
                onDelete={() => deleteWidget(selected.id)} />
            ) : (
              <section className="panel">
                <h2>{tr("Страница")}</h2>
                <label>{tr("Название страницы")}
                  <input maxLength={60} value={page.title} onChange={event => {
                    const title = event.target.value;
                    changePage(p => p.title === title ? p : { ...p, title });
                  }} />
                </label>
                <PageStyle page={page} profile={profile} onChange={patch => changePage(p => ({ ...p, ...patch }))} />
                {profile.pages.length > 1 && <button className="quiet" type="button" onClick={() => {
                  changeProfile(p => withoutPage(p, page.id));
                  selectPage('');
                }}>{tr("Удалить страницу")}</button>}
              </section>
            )}
            <section className="panel clipboard-tools" aria-label={tr("Буфер виджетов")}>
              <div className="editor-tool-row">
                <button className="quiet" type="button" aria-label={tr("Копировать виджет")} aria-keyshortcuts="Control+C Meta+C"
                  onClick={() => selected && copyWidget(selected)} disabled={!selected}>{tr("Копировать")}</button>
                <button className="quiet" type="button" aria-label={tr("Вставить виджет")} aria-keyshortcuts="Control+V Meta+V"
                  onClick={pasteWidget} disabled={!canPaste}>{tr("Вставить")}</button>
              </div>
            </section>
            <section className="panel">
              <h2>{tr("Профиль")}</h2>
              <label>{tr("Название профиля")}
                <input maxLength={60} value={profile.title} onChange={event => {
                  const title = event.target.value;
                  changeProfile(p => p.title === title ? p : { ...p, title });
                }} />
              </label>
              <label>{tr("Ориентация")}
                <select value={profile.orientation} onChange={event => {
                  const orientation = event.target.value as Orientation;
                  changeProfile(p => orient(p, orientation));
                }}>
                  <option value="portrait">{tr("Портретная")}</option>
                  <option value="landscape">{tr("Альбомная")}</option>
                </select>
              </label>
              <label>{tr("Интервал обновления, мс")}
                <input className="numeric" type="number" min={250} max={10000} step={250} value={profile.refreshMs}
                  onChange={event => {
                    const value = event.target.valueAsNumber;
                    if (Number.isFinite(value)) {
                      const refreshMs = clamp(Math.round(value), 250, 10000);
                      changeProfile(p => p.refreshMs === refreshMs ? p : { ...p, refreshMs });
                    }
                  }} />
              </label>
            </section>
            <section className="panel">
              <h2>{tr("Медиасессия Windows")}</h2>
              <label>{tr("Предпочтительный источник")}
                <input maxLength={128} placeholder={tr("Автоматически")}
                  value={profile.pages.find(p => p.preferredSource)?.preferredSource ?? ''}
                  onChange={event => {
                    const value = event.target.value;
                    changeProfile(p => ({ ...p, version: 3, pages: p.pages.map((item, index) => ({
                      ...item, preferredSource: !index && value.trim() ? value : undefined,
                    })) }));
                  }} />
              </label>
              <small>{tr("Часть имени приложения, например Spotify.")}</small>
              {bridge.sample?.data.media?.source && <button type="button" className="quiet"
                onClick={() => changeProfile(p => ({ ...p, version: 3, pages: p.pages.map((item, index) => ({
                  ...item, preferredSource: !index ? bridge.sample?.data.media?.source?.slice(0, 128) : undefined,
                })) }))}>{tr("Выбрать")} {bridge.sample.data.media.source}</button>}
            </section>
            <ButtonInspector profile={profile} actions={bridge.actions} onChange={buttons => changeProfile(p => ({ ...p, buttons }))} />
          </fieldset>
        </aside>
      </div>
    </Shell>
  );
}
