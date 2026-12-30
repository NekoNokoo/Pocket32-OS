import { tr } from './language';
import { useEffect, useRef, useState } from 'react';
import type { ApplicationChoice, ApplicationChoices, ApplicationPreview, ApplicationSave, ApplicationSelection, MonoAsset, Profile, Widget } from '../../protocol/types';
import type { BridgeConnection } from './connection';
import { ApplicationEditor } from './ApplicationEditor';
import { paintBitmap } from '../../simulator/monoBitmap';
import { symbol } from '../../simulator/symbols';
import './ApplicationPicker.css';

function AppMark({ item, icon }: { item: ApplicationChoice; icon?: MonoAsset }) {
  const ref = useRef<HTMLCanvasElement>(null);
  const name = item.label.trim().toLowerCase();
  useEffect(() => {
    const ctx = ref.current?.getContext('2d');
    if (!ctx) return;
    ctx.fillStyle = '#fff';
    ctx.fillRect(0, 0, 80, 80);
    if (icon) paintBitmap(ctx, icon, { x: 0, y: 0, w: 80, h: 80 });
    else symbol(ctx, name, 40, 40, 80, false);
  }, [name, icon]);
  if (icon || name === 'steam' || name === 'discord') {
    return <canvas aria-hidden="true" ref={ref} width={80} height={80} />;
  }
  return <span aria-hidden="true" className="app-monogram">{Array.from(name)[0]?.toUpperCase()}</span>;
}

interface Props {
  bridge: BridgeConnection;
  profile: Profile;
  full: boolean;
  slot?: Widget;
  onClose(): void;
  onAdd: (item: ApplicationChoice, icon?: MonoAsset) => void;
}

export function ApplicationPicker({ bridge, profile, full, slot, onClose, onAdd }: Props) {
  const dialog = useRef<HTMLDialogElement>(null);
  const search = useRef<HTMLInputElement>(null);
  const [selectedId, setSelectedId] = useState<string>();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [offset, setOffset] = useState(0);
  const [page, setPage] = useState<ApplicationChoices>();
  const [notice, setNotice] = useState('');
  const [busy, setBusy] = useState('');
  const [draft, setDraft] = useState<{ app: ApplicationPreview; adding: boolean }>();
  const [managing, setManaging] = useState(false);
  const [removing, setRemoving] = useState<string>();
  const { request } = bridge;
  const chosen = page?.items.find(item => item.id === selectedId);
  const action = !chosen ? (slot ? tr("Назначить") : tr("Добавить плитку"))
    : slot ? (chosen.allowed ? tr("Назначить") : chosen.saved ? tr("Проверить и назначить") : tr("Разрешить и назначить"))
    : chosen.allowed ? tr("Добавить плитку") : chosen.saved ? tr("Проверить и добавить") : tr("Разрешить и добавить");
  const icons = new Map<string, MonoAsset>();
  for (const p of profile.pages) for (const w of p.widgets) {
    const asset = w.icon && profile.assets?.[w.icon];
    if (asset && w.kind === 'action' && w.target) icons.set(w.target, asset);
  }

  useEffect(() => {
    if (open && !draft) search.current?.focus();
  }, [open, draft]);

  useEffect(() => {
    if (slot) {
      setOpen(true);
      dialog.current?.showModal();
    }
  }, [slot?.id]);

  useEffect(() => {
    if (!open || draft) return;
    let active = true;
    setPage(undefined);
    setManaging(false);
    setRemoving(undefined);
    setNotice('');
    const timer = setTimeout(() => {
      request('application.launchers', { query, offset }).then(reply => {
        if (!active) return;
        const result = reply.payload as ApplicationChoices;
        setPage(result);
        setSelectedId(result.items.find(item => item.id === slot?.target)?.id);
      }).catch(error => { if (active) setNotice(error.message); });
    }, 200);
    return () => { active = false; clearTimeout(timer); };
  }, [open, draft, request, query, offset, bridge.generation, slot?.target]);

  async function run(status: string, operation: () => Promise<void>) {
    if (busy) return;
    setBusy(status);
    setNotice('');
    try {
      await operation();
    } catch (error) {
      setNotice((error as Error).message);
    } finally {
      setBusy('');
    }
  }

  function preview(adding: boolean, id?: string, pick = false) {
    return run(pick ? tr("Выберите программу в открывшемся окне Windows…") : tr("Проверяем программу…"), async () => {
      const reply = await request(pick ? 'application.pick' : 'application.edit', id ? { id } : {});
      if (reply.type !== 'application.preview') throw new Error(tr("Bridge не подтвердил выбор"));
      const app = reply.payload as ApplicationSelection;
      if ('cancelled' in app) {
        setNotice(tr("Выбор отменён"));
        return;
      }
      setDraft({ app, adding });
    });
  }

  function save(settings: ApplicationSave) {
    if (!draft) return;
    return run(tr("Сохраняем…"), async () => {
      const reply = await request('application.save', settings);
      const { id } = draft.app;
      if (reply.type !== 'application.allowed' || (reply.payload as { id: string }).id !== id) {
        throw new Error(tr("Bridge не подтвердил разрешение"));
      }
      if (draft.adding) onAdd({ id, label: settings.label, allowed: true, saved: true }, settings.icon);
      dialog.current?.close();
    });
  }

  function revoke(id: string, remove: boolean) {
    return run(tr("Сохраняем…"), async () => {
      const reply = await request(remove ? 'application.remove' : 'application.revoke', { id });
      if (reply.type !== (remove ? 'application.removed' : 'application.revoked')) {
        throw new Error(tr("Bridge не подтвердил изменение"));
      }
      setManaging(false);
      setRemoving(undefined);
      setPage(current => current && ({ ...current, items: remove
        ? current.items.filter(i => i.id !== id)
        : current.items.map(i => i.id === id ? { ...i, saved: true, allowed: false } : i) }));
      setNotice(remove ? tr("Приложение удалено из каталога. Сам файл сохранён.") :
        tr("Разрешение отозвано. Плитки этого приложения больше не запускают его."));
    });
  }

  function select(item: ApplicationChoice) {
    const { id } = item;
    if (item.saved && !item.allowed) return preview(true, id);
    return run(slot ? tr("Назначаем приложение…") : tr("Добавляем плитку…"), async () => {
      if (!item.allowed) {
        const reply = await request('application.allow', { id });
        if (reply.type !== 'application.allowed' || (reply.payload as { id: string }).id !== id) throw new Error(tr("Bridge не подтвердил разрешение"));
      }
      let icon: MonoAsset | undefined;
      try {
        const result = await request('asset.actionIcon', { id });
        icon = (result.payload as { asset: MonoAsset }).asset;
      } catch {
        // Icons are optional. A title alone is a valid action tile.
      }
      onAdd(item, icon);
      dialog.current?.close();
    });
  }

  return <>
    <button className="quiet" type="button" disabled={bridge.status !== 'online'} onClick={() => {
      setQuery(''); setOffset(0); setPage(undefined); setOpen(true); dialog.current?.showModal();
    }}>{tr("Добавить приложение")}</button>
    <dialog ref={dialog} className={`panel device-dialog inventory-dialog ${draft ? '' : 'app-picker'}`} aria-labelledby="apps-title"
      onClose={() => { setOpen(false); setDraft(undefined); setNotice(''); onClose(); }} onCancel={e => { if (busy) e.preventDefault(); }}>
      <div className="panel-heading">
        <h2 id="apps-title">{!draft ? <>{tr("Выбрать приложение")}{slot && <span className="app-context"> «{slot.label || tr("Плитка")}»</span>}</> : slot && draft.adding ? tr("Приложение для «") + (slot.label || tr("Плитка")) + '»'
          : draft.adding ? tr("Добавить приложение") : tr("Изменить приложение")}</h2>
        <button type="button" className="icon-button" disabled={!!busy} aria-label={tr("Закрыть")} onClick={() => dialog.current?.close()}>×</button>
      </div>
      {draft ? <ApplicationEditor key={draft.app.token} profile={profile} app={draft.app} adding={draft.adding} slot={draft.adding ? slot : undefined}
        busy={!!busy} onSave={save} onCancel={() => setDraft(undefined)}
        onPick={() => void preview(draft.adding, draft.app.saved ? draft.app.id : undefined, true)} /> : <>
        <label className="app-search">
          <svg aria-hidden="true" viewBox="0 0 24 24"><circle cx="10" cy="10" r="7"/><path d="m15 15 6 6"/></svg>
          <input ref={search} type="search" aria-label={tr("Поиск приложения")} placeholder={tr("Поиск на компьютере")}
            value={query} maxLength={128} disabled={!!busy} onChange={event => { setQuery(event.target.value); setOffset(0); }} />
        </label>
        {full && <p className="warning">{tr("На странице уже 32 виджета. Выберите другую страницу для добавления.")}</p>}
        {!!page?.items.length && <div className="app-options" role="radiogroup" aria-label={tr("Приложения для запуска")}>
          {page.items.map(item => <label key={item.id}>
            <input name="application-choice" type="radio" checked={selectedId === item.id} disabled={!!busy}
              onChange={() => { setSelectedId(item.id); setManaging(false); setRemoving(undefined); setNotice(''); }} />
            <AppMark item={item} icon={icons.get(item.id)} />
            <span className="app-name" title={item.label}>{item.label}</span>
            {selectedId === item.id && <svg aria-hidden="true" viewBox="0 0 24 24"><path d="m3 12 6 6L21 6"/></svg>}
          </label>)}
        </div>}
        {(offset > 0 || page?.next !== undefined) && <div className="device-actions">
          <button type="button" className="quiet" disabled={!!busy || !offset} onClick={() => setOffset(Math.max(offset - 32, 0))}>{tr("Назад")}</button>
          <button type="button" className="quiet" disabled={!!busy || !page?.next} onClick={() => setOffset(page?.next ?? 0)}>{tr("Далее")}</button>
        </div>}
        <div className="app-files">
          <button type="button" disabled={!!busy || full} onClick={() => void preview(true, undefined, true)}>
            <svg aria-hidden="true" viewBox="0 0 24 24"><path d="M2 6q0-2 2-2h5l2 3h9q2 0 2 2v9q0 2-2 2H4q-2 0-2-2Z"/></svg>
            {tr("Выбрать EXE или LNK")}
          </button>
          {chosen && (chosen.allowed || chosen.saved) && <button type="button" aria-expanded={managing}
            aria-label={tr("Управление приложением")} title={tr("Управление приложением")} disabled={!!busy}
            onClick={() => { setManaging(!managing); setRemoving(undefined); }}>•••</button>}
        </div>
        {managing && chosen && <div className="app-manage">
          {removing === chosen.id ? <>
            <p>{tr("Плитки и кнопки перестанут запускать программу. Файл останется на компьютере.")}</p>
            <button type="button" className="quiet" disabled={!!busy} onClick={() => void revoke(chosen.id, true)}>{tr("Подтвердить удаление")}</button>
            <button type="button" className="quiet" disabled={!!busy} onClick={() => setRemoving(undefined)}>{tr("Отмена")}</button>
          </> : <>
            <p>{tr("После обновления программы нажмите «Изменить», проверьте параметры и разрешите запуск заново.")}</p>
            {chosen.saved && <button type="button" className="quiet" disabled={!!busy} onClick={() => void preview(false, chosen.id)}>{tr("Изменить")}</button>}
            {chosen.allowed && <button type="button" className="quiet" disabled={!!busy} onClick={() => void revoke(chosen.id, false)}>{tr("Отозвать доступ")}</button>}
            {chosen.saved && <button type="button" className="quiet" disabled={!!busy} onClick={() => setRemoving(chosen.id)}>{tr("Удалить из каталога")}</button>}
          </>}
        </div>}
        {!removing && <div className="app-confirm">
          <button type="button" className="quiet" disabled={!!busy} onClick={() => dialog.current?.close()}>{tr("Отмена")}</button>
          <button type="button" className="primary" disabled={!chosen || !!busy || full}
            title={chosen?.label} onClick={() => chosen && void select(chosen)}>{action}{chosen && ' ' + chosen.label}</button>
        </div>}
      </>}
      <div role="status">{busy || notice || (!draft && (!page ? tr("Ищем приложения…") : !page.items.length ? tr("Подходящих приложений Windows не найдено.") : ''))}</div>
    </dialog>
  </>;
}
