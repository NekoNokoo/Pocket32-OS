import { tr } from './language';
import { useEffect, useRef, useState } from 'react';
import type { ApplicationPage } from '../../protocol/types';
import type { BridgeConnection } from './connection';

export function InstalledApplications({ bridge }: { bridge: BridgeConnection }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);

  return <>
    <button type="button" className="quiet" onClick={() => {
      dialog.current?.showModal();
      setOpen(true);
    }}>{tr("Установленные приложения")}</button>
    <dialog className="panel device-dialog inventory-dialog" ref={dialog} aria-labelledby="applications-title" onClose={() => setOpen(false)}>
      <div className="panel-heading">
        <h2 id="applications-title">{tr("Установленные приложения")}</h2>
        <button type="button" className="icon-button" aria-label={tr("Закрыть")} onClick={() => dialog.current?.close()}>×</button>
      </div>
      {open && (bridge.status === 'online'
        ? <ApplicationList key={bridge.generation} request={bridge.request} mock={bridge.mode === 'mock'} />
        : <p role="status">{tr("Bridge недоступен")}</p>)}
    </dialog>
  </>;
}

function ApplicationList({ request, mock }: { request: BridgeConnection['request']; mock: boolean }) {
  const [draft, setDraft] = useState('');
  const [view, setView] = useState({ query: '', offsets: [0], refresh: false });
  const [response, setResponse] = useState<{ page?: ApplicationPage; error?: string; view: typeof view }>();

  useEffect(() => {
    let active = true;
    request('application.list', { query: view.query, offset: view.offsets.at(-1), refresh: view.refresh })
      .then(reply => {
        if (active) setResponse({ page: reply.payload as ApplicationPage, view });
      })
      .catch(error => {
        if (active) setResponse({ error: error instanceof Error ? error.message : tr("Список приложений недоступен"), view });
      });
    return () => { active = false; };
  }, [request, view]);

  const current = response?.view === view ? response : undefined;
  const page = current?.page;
  const next = page?.next;
  return <div className="device-panel">
    {!mock && <p>{tr("Чтобы запускать программу с ридера, откройте «Добавить виджет» → «Добавить приложение» в редакторе.")}</p>}
    {mock && <p className="muted">{tr("Mock Mode · демонстрационные приложения")}</p>}
    <form className="inventory-search" onSubmit={event => {
      event.preventDefault();
      setView({ query: draft.trim(), offsets: [0], refresh: false });
    }}>
      <label>{tr("Название приложения")}<input type="search" value={draft} maxLength={128} onChange={event => setDraft(event.target.value)} /></label>
      <button type="submit" className="quiet" disabled={!current}>{tr("Найти")}</button>
      <button type="button" className="quiet" disabled={!current} onClick={() => setView({ ...view, offsets: [0], refresh: true })}>{tr("Обновить")}</button>
    </form>
    {!current && <p role="status">{tr("Читаем список приложений…")}</p>}
    {current?.error && <p role="status" className="warning">{current.error}</p>}
    {page?.partial && <p role="status" className="warning">{tr("Часть списка недоступна")}</p>}
    {page?.applications.length === 0 && <p role="status">{tr("Приложения не найдены")}</p>}
    {!!page?.applications.length && <div className="inventory-results">
      <table aria-label={tr("Установленные приложения")}>
        <thead><tr><th scope="col">{tr("Название")}</th><th scope="col">{tr("Версия")}</th><th scope="col">{tr("Издатель")}</th><th scope="col">{tr("Тип")}</th></tr></thead>
        <tbody>{page.applications.map(({ name, version, publisher, source }) => <tr key={JSON.stringify([name, version, publisher, source])}>
          <td>{name}</td><td>{version || '—'}</td><td>{publisher || '—'}</td><td>{source === 'desktop' ? 'Win32' : 'MSIX / AppX'}</td>
        </tr>)}</tbody>
      </table>
    </div>}
    {(view.offsets.length > 1 || next !== undefined) && <div className="device-actions">
      <button className="quiet" type="button" disabled={!current || view.offsets.length <= 1}
        onClick={() => setView({ ...view, offsets: view.offsets.slice(0, -1), refresh: false })}>{tr("Назад")}</button>
      <button className="quiet" type="button" disabled={next === undefined}
        onClick={() => {
          if (next !== undefined) setView({ ...view, offsets: [...view.offsets, next], refresh: false });
        }}>{tr("Далее")}</button>
    </div>}
  </div>;
}
