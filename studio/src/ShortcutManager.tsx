import { tr } from './language';
import { useEffect, useRef, useState } from 'react';
import type { Shortcut, ShortcutCatalog, ShortcutOptions } from '../../protocol/types';
import { BridgeError, type BridgeConnection } from './connection';

const keyLabels: Record<string, string> = {
  Control: 'Ctrl', Escape: 'Esc', ArrowLeft: '←', ArrowRight: '→', ArrowUp: '↑', ArrowDown: '↓',
  Space: tr("Пробел"), PageUp: 'Page Up', PageDown: 'Page Down',
};

function keyLabel(key: string) {
  return keyLabels[key] ?? key.replace(/^(Key|Digit)/, '');
}

export function ShortcutManager({ bridge }: { bridge: BridgeConnection }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);
  const [data, setData] = useState<ShortcutOptions>();
  const [draft, setDraft] = useState<Shortcut>();
  const [notice, setNotice] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [conflict, setConflict] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [retry, setRetry] = useState(0);
  const online = bridge.status === 'online';
  const request = bridge.request;
  const saved = data?.catalog.shortcuts.find(item => item.id === draft?.id);
  const dirty = saved !== draft;
  const locked = !online || busy || conflict;

  useEffect(() => {
    if (!open || !online || data) return;
    let live = true;
    void request('shortcut.list', {}).then(response => {
      if (live) setData(response.payload as ShortcutOptions);
    }).catch((problem: Error) => {
      if (live) setError(problem.message);
    });
    return () => { live = false; };
  }, [open, online, data, request, retry]);

  function choose(item?: Shortcut) {
    setDraft(item);
    setError('');
    setNotice('');
    setConfirmDelete(false);
  }

  async function save(remove = false) {
    if (locked || !draft || !data) return;
    setBusy(true);
    setError('');
    setNotice('');
    const shortcuts = data.catalog.shortcuts.filter(item => item.id !== draft.id);
    if (!remove) {
      const index = data.catalog.shortcuts.findIndex(item => item.id === draft.id);
      shortcuts.splice(index < 0 ? shortcuts.length : index, 0, { ...draft, label: draft.label.trim() });
    }
    const next: ShortcutCatalog = { revision: data.catalog.revision, shortcuts };
    try {
      const message = await request('shortcut.save', next);
      const catalog = message.payload as ShortcutCatalog;
      setData({ ...data, catalog });
      choose(catalog.shortcuts.find(item => item.id === draft.id));
      setNotice(remove ? tr("Сочетание удалено") : tr("Сочетание сохранено"));
    } catch (problem) {
      setError(problem instanceof Error ? problem.message : tr("Bridge не подтвердил запрос"));
      if (problem instanceof BridgeError && problem.code === 'conflict') setConflict(true);
    } finally {
      setBusy(false);
    }
  }

  function reload() {
    choose();
    setConflict(false);
    setData(undefined);
    setRetry(value => value + 1);
  }

  return <>
    <button type="button" className="quiet" onClick={() => {
      dialog.current?.showModal();
      setOpen(true);
    }}>{tr("Сочетания клавиш")}</button>
    <dialog ref={dialog} className="panel device-dialog shortcut-dialog" aria-labelledby="shortcut-title"
      onClose={() => setOpen(false)}>
      <div className="panel-heading">
        <h2 id="shortcut-title">{tr("Сочетания клавиш")}</h2>
        <button type="button" className="icon-button" aria-label={tr("Закрыть")} onClick={() => dialog.current?.close()}>×</button>
      </div>
      {!online && <p className="secondary" role="status">{tr("Bridge недоступен")}</p>}
      {online && !data && !error && <p className="secondary" role="status">{tr("Загружаем сочетания…")}</p>}
      {data && <>
        <div className="macro-picker">
          <label>{tr("Сохранённые сочетания")}
            <select value={saved?.id ?? ''} disabled={locked || dirty} onChange={event =>
              choose(data.catalog.shortcuts.find(item => item.id === event.target.value))}>
              <option value="">{tr("Выберите сочетание")}</option>
              {data.catalog.shortcuts.map(item => <option key={item.id} value={item.id}>{item.label}</option>)}
            </select>
          </label>
          <button type="button" className="quiet" disabled={locked || dirty || data.catalog.shortcuts.length >= 32} onClick={() =>
            choose({ id: 'shortcut.' + crypto.randomUUID(), label: '', keys: [], device: false })}>{tr("Новое сочетание")}</button>
        </div>
        {draft && <form className="macro-form" onSubmit={event => { event.preventDefault(); void save(); }}>
          <fieldset className="macro-form" disabled={locked}>
            <label>{tr("Название сочетания")}
              <input required maxLength={80} value={draft.label} onChange={event => setDraft({ ...draft, label: event.target.value })} />
            </label>
            <label>{tr("Добавить клавишу")}
              <select value="" disabled={draft.keys.length >= 4} onChange={event =>
                setDraft({ ...draft, keys: [...draft.keys, event.target.value] })}>
                <option value="" disabled>{tr("Выберите до четырёх клавиш")}</option>
                {data.keys.filter(key => !draft.keys.includes(key)).map(key => <option key={key} value={key}>{keyLabel(key)}</option>)}
              </select>
            </label>
            {draft.keys.length > 0 && <ul className="shortcut-keys" aria-label={tr("Выбранные клавиши")}>
              {draft.keys.map(key => <li key={key}>
                <kbd>{keyLabel(key)}</kbd>
                <button type="button" className="icon-button" aria-label={`${tr("Убрать ")}${keyLabel(key)}`}
                  onClick={() => setDraft({ ...draft, keys: draft.keys.filter(item => item !== key) })}>×</button>
              </li>)}
            </ul>}
            <label className="shortcut-permission">
              <input type="checkbox" checked={draft.device} onChange={event => setDraft({ ...draft, device: event.target.checked })} />
              {tr("Разрешить запуск с X4 Pro по LAN")}
            </label>
            <div className="macro-footer device-actions">
              <button type="submit" className="primary" disabled={!dirty || !draft.keys.length || !draft.label.trim()}>{tr("Сохранить")}</button>
              {dirty && <button type="button" className="quiet" onClick={() => choose(saved)}>{tr("Сбросить правки")}</button>}
              {saved && !dirty && !confirmDelete && <button type="button" className="quiet"
                onClick={() => setConfirmDelete(true)}>{tr("Удалить сочетание")}</button>}
              {confirmDelete && <>
                <button type="button" className="quiet" onClick={() => setConfirmDelete(false)}>{tr("Отмена")}</button>
                <button type="button" className="quiet" onClick={() => void save(true)}>{tr("Подтвердить удаление")}</button>
              </>}
            </div>
          </fieldset>
        </form>}
      </>}
      {notice && <p className="success" role="status">{notice}</p>}
      {error && <p className="error" role="alert">{error}</p>}
      {online && (conflict || !data && error) && <button type="button" className="quiet" onClick={reload}>{tr("Загрузить каталог")}</button>}
    </dialog>
  </>;
}
