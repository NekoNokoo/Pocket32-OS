import { tr } from './language';
import { useEffect, useRef, useState } from 'react';
import type { ProcessPage } from '../../protocol/types';
import type { BridgeConnection } from './connection';

export function ProcessManager({ bridge }: { bridge: BridgeConnection }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);

  return <>
    <button type="button" className="quiet" onClick={() => {
      dialog.current?.showModal();
      setOpen(true);
    }}>{tr("Процессы")}</button>
    <dialog className="panel device-dialog process-dialog" ref={dialog} aria-labelledby="process-dialog-title" onClose={() => setOpen(false)}>
      <div className="panel-heading">
        <h2 id="process-dialog-title">{tr("Процессы")}</h2>
        <button type="button" className="icon-button" aria-label={tr("Закрыть")} onClick={() => dialog.current?.close()}>×</button>
      </div>
      {open && (bridge.status === 'online'
        ? <ProcessPanel key={bridge.generation} request={bridge.request} mock={bridge.mode === 'mock'} />
        : <p role="status">{tr("Bridge недоступен")}</p>)}
    </dialog>
  </>;
}

function ProcessPanel({ request, mock }: { request: BridgeConnection['request']; mock: boolean }) {
  const [draft, setDraft] = useState('');
  const [view, setView] = useState<{ query: string; cursors: (number | undefined)[] }>({ query: '', cursors: [undefined] });
  const [response, setResponse] = useState<{ page?: ProcessPage; error?: string; view: typeof view }>();

  useEffect(() => {
    let active = true;
    request('process.list', { query: view.query, after: view.cursors.at(-1) })
      .then(reply => {
        if (active) setResponse({ page: reply.payload as ProcessPage, view });
      })
      .catch(error => {
        if (active) setResponse({ error: error instanceof Error ? error.message : tr("Список процессов недоступен"), view });
      });
    return () => { active = false; };
  }, [request, view]);

  const current = response?.view === view ? response : undefined;
  const page = current?.page;
  const next = page?.next;
  return <div className="device-panel">
    {mock && <p className="muted">{tr("Mock Mode · демонстрационные процессы")}</p>}
    <form className="inventory-search" onSubmit={event => {
      event.preventDefault();
      setView({ query: draft.trim(), cursors: [undefined] });
    }}>
      <label>{tr("Имя процесса")}<input type="search" value={draft} maxLength={128} onChange={event => setDraft(event.target.value)} /></label>
      <button type="submit" className="quiet">{tr("Найти")}</button>
      <button type="button" className="quiet" onClick={() => setView({ ...view })}>{tr("Обновить")}</button>
    </form>
    {!current && <p role="status">{tr("Читаем список процессов…")}</p>}
    {current?.error && <p role="status" className="warning">{current.error}</p>}
    {page?.processes.length === 0 && <p role="status">{tr("Процессы не найдены")}</p>}
    {!!page?.processes.length && <div className="inventory-results process-results">
      <table aria-label={tr("Запущенные процессы")}>
        <thead><tr><th scope="col">{tr("Имя")}</th><th scope="col">PID</th><th scope="col">{tr("Потоки")}</th></tr></thead>
        <tbody>{page.processes.map(process => <tr key={process.pid}>
          <td>{process.name}</td><td>{process.pid}</td><td>{process.threads}</td>
        </tr>)}</tbody>
      </table>
    </div>}
    {(view.cursors.length > 1 || next !== undefined) && <div className="device-actions">
      <button className="quiet" type="button" disabled={!current || view.cursors.length <= 1}
        onClick={() => setView({ ...view, cursors: view.cursors.slice(0, -1) })}>{tr("Назад")}</button>
      <button className="quiet" type="button" disabled={next === undefined}
        onClick={() => setView({ ...view, cursors: [...view.cursors, next] })}>{tr("Далее")}</button>
    </div>}
  </div>;
}
