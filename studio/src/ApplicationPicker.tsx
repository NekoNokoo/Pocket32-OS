import { tr } from './language';
import { useEffect, useRef, useState } from 'react';
import type { ApplicationChoice, ApplicationChoices, ApplicationPreview, ApplicationSave, ApplicationSelection, MonoAsset, Profile, Widget } from '../../protocol/types';
import type { BridgeConnection } from './connection';
import { ApplicationEditor } from './ApplicationEditor';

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
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [offset, setOffset] = useState(0);
  const [page, setPage] = useState<ApplicationChoices>();
  const [notice, setNotice] = useState('');
  const [busy, setBusy] = useState('');
  const [draft, setDraft] = useState<{ app: ApplicationPreview; adding: boolean }>();
  const [removing, setRemoving] = useState<string>();
  const { request } = bridge;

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
    setRemoving(undefined);
    setNotice('');
    const timer = setTimeout(() => {
      request('application.launchers', { query, offset }).then(reply => {
        if (active) setPage(reply.payload as ApplicationChoices);
      }).catch(error => { if (active) setNotice(error.message); });
    }, 200);
    return () => { active = false; clearTimeout(timer); };
  }, [open, draft, request, query, offset, bridge.generation]);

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
        if (reply.type !== 'application.allowed') throw new Error(tr("Bridge не подтвердил разрешение"));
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
    <dialog ref={dialog} className="panel device-dialog inventory-dialog" aria-labelledby="apps-title"
      onClose={() => { setOpen(false); setDraft(undefined); setNotice(''); onClose(); }} onCancel={e => { if (busy) e.preventDefault(); }}>
      <div className="panel-heading">
        <h2 id="apps-title">{slot && (!draft || draft.adding) ? tr("Приложение для «") + (slot.label || tr("Плитка")) + '»'
          : draft ? (draft.adding ? tr("Добавить приложение") : tr("Изменить приложение")) : tr("Приложения Windows")}</h2>
        <button type="button" className="icon-button" disabled={!!busy} aria-label={tr("Закрыть")} onClick={() => dialog.current?.close()}>×</button>
      </div>
      {draft ? <ApplicationEditor key={draft.app.token} profile={profile} app={draft.app} adding={draft.adding} slot={draft.adding ? slot : undefined}
        busy={!!busy} onSave={save} onCancel={() => setDraft(undefined)}
        onPick={() => void preview(draft.adding, draft.app.saved ? draft.app.id : undefined, true)} /> : <>
        <p>{slot ? tr("Выберите программу для этой плитки. Размер, положение и оформление сохранятся. После выбора опубликуйте профиль.")
          : tr("Разрешите ридеру запускать программу одним касанием. Опубликуйте профиль, чтобы плитка появилась на экране.")}</p>
        <div className="inventory-search">
          <label>{tr("Поиск приложения")}<input autoFocus type="search" placeholder={tr("Например, Steam")} value={query} maxLength={128}
            disabled={!!busy} onChange={event => { setQuery(event.target.value); setOffset(0); }} /></label>
          <button type="button" className="primary" disabled={!!busy || full}
            onClick={() => void preview(true, undefined, true)}>{tr("Выбрать .exe вручную")}</button>
        </div>
        <p className="muted">{tr("Можно выбрать локальную программу (.exe) или ярлык (.lnk). Файлы остаются на компьютере.")}</p>
        {full && <p className="warning">{tr("На странице уже 32 виджета. Выберите другую страницу для добавления.")}</p>}
        {!!page?.items.length && <div className="inventory-results">
          <table aria-label={tr("Приложения для запуска")}><tbody>
            {page.items.map(item => <tr key={item.id}>
              <td>{item.label}</td>
              <td>{removing === item.id ? <>
                <p>{tr("Плитки и кнопки перестанут запускать программу. Файл останется на компьютере.")}</p>
                <div className="device-actions">
                  <button type="button" className="quiet" disabled={!!busy} onClick={() => void revoke(item.id, true)}>{tr("Подтвердить удаление")}</button>
                  <button type="button" className="quiet" disabled={!!busy} onClick={() => setRemoving(undefined)}>{tr("Отмена")}</button>
                </div>
              </> : <div className="device-actions">
                <button className="primary" type="button" disabled={!!busy || full} onClick={() => void select(item)}>
                  {slot ? (item.allowed ? tr("Назначить") : item.saved ? tr("Проверить и назначить") : tr("Разрешить и назначить"))
                    : item.allowed ? tr("Добавить плитку") : item.saved ? tr("Проверить и добавить") : tr("Разрешить и добавить")}
                </button>
                {item.saved && <button type="button" className="quiet" disabled={!!busy}
                  onClick={() => void preview(false, item.id)}>{tr("Изменить")}</button>}
                {item.allowed && <button type="button" className="quiet" disabled={!!busy}
                  onClick={() => void revoke(item.id, false)}>{tr("Отозвать доступ")}</button>}
                {item.saved && <button type="button" className="quiet" disabled={!!busy}
                  onClick={() => setRemoving(item.id)}>{tr("Удалить из каталога")}</button>}
              </div>}</td>
            </tr>)}
          </tbody></table>
        </div>}
        {(offset > 0 || page?.next !== undefined) && <div className="device-actions">
          <button type="button" className="quiet" disabled={!!busy || !offset} onClick={() => setOffset(Math.max(offset - 32, 0))}>{tr("Назад")}</button>
          <button type="button" className="quiet" disabled={!!busy || !page?.next} onClick={() => setOffset(page?.next ?? 0)}>{tr("Далее")}</button>
        </div>}
        <p className="muted">{tr("После обновления программы нажмите «Изменить», проверьте параметры и разрешите запуск заново.")}</p>
      </>}
      <div role="status">{busy || notice || (!draft && (!page ? tr("Ищем приложения…") : !page.items.length ? tr("Подходящих приложений Windows не найдено.") : ''))}</div>
    </dialog>
  </>;
}
