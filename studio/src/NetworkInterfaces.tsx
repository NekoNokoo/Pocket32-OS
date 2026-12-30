import { tr } from './language';
import { useEffect, useRef, useState } from 'react';
import type { NetworkInterfacePage } from '../../protocol/types';
import type { BridgeConnection } from './connection';

const statusNames = { up: tr("Подключён"), down: tr("Отключён"), dormant: tr("Ожидание"), unknown: tr("Неизвестно") };

export function NetworkInterfaces({ bridge }: { bridge: BridgeConnection }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);

  return <>
    <button type="button" className="quiet" onClick={() => {
      dialog.current?.showModal();
      setOpen(true);
    }}>{tr("Сетевые интерфейсы")}</button>
    <dialog className="panel device-dialog inventory-dialog" ref={dialog} aria-labelledby="network-interfaces-title" onClose={() => setOpen(false)}>
      <div className="panel-heading">
        <h2 id="network-interfaces-title">{tr("Сетевые интерфейсы")}</h2>
        <button type="button" className="icon-button" aria-label={tr("Закрыть")} onClick={() => dialog.current?.close()}>×</button>
      </div>
      {open && (bridge.status === 'online'
        ? <InterfaceList key={bridge.generation} request={bridge.request} mock={bridge.mode === 'mock'} />
        : <p role="status">{tr("Bridge недоступен")}</p>)}
    </dialog>
  </>;
}

function InterfaceList({ request, mock }: { request: BridgeConnection['request']; mock: boolean }) {
  const [draft, setDraft] = useState('');
  const [view, setView] = useState({ query: '', offsets: [0] });
  const [response, setResponse] = useState<{ page?: NetworkInterfacePage; error?: string; view: typeof view }>();

  useEffect(() => {
    let active = true;
    request('network.interface.list', { query: view.query, offset: view.offsets.at(-1) })
      .then(reply => {
        if (active) setResponse({ page: reply.payload as NetworkInterfacePage, view });
      })
      .catch(error => {
        if (active) setResponse({ error: error instanceof Error ? error.message : tr("Список интерфейсов недоступен"), view });
      });
    return () => { active = false; };
  }, [request, view]);

  const current = response?.view === view ? response : undefined;
  const page = current?.page;
  const next = page?.next;
  return <div className="device-panel">
    {mock && <p className="muted">{tr("Mock Mode · демонстрационные интерфейсы")}</p>}
    <form className="inventory-search" onSubmit={event => {
      event.preventDefault();
      setView({ query: draft.trim(), offsets: [0] });
    }}>
      <label>{tr("Имя интерфейса")}<input type="search" value={draft} maxLength={128} onChange={event => setDraft(event.target.value)} /></label>
      <button type="submit" className="quiet" disabled={!current}>{tr("Найти")}</button>
      <button type="button" className="quiet" disabled={!current} onClick={() => setView({ ...view, offsets: [0] })}>{tr("Обновить")}</button>
    </form>
    {!current && <p role="status">{tr("Читаем сетевые интерфейсы…")}</p>}
    {current?.error && <p role="status" className="warning">{current.error}</p>}
    {page?.interfaces.length === 0 && <p role="status">{tr("Интерфейсы не найдены")}</p>}
    {!!page?.interfaces.length && <div className="inventory-results">
      <table aria-label={tr("Сетевые интерфейсы")}>
        <thead><tr><th scope="col">{tr("Имя")}</th><th scope="col">{tr("Индекс")}</th><th scope="col">{tr("Состояние")}</th><th scope="col">{tr("IP-адрес")}</th></tr></thead>
        <tbody>{page.interfaces.map(({ name, index, status, address }) => <tr key={JSON.stringify([name, index, status, address])}>
          <td>{name}</td><td>{index}</td><td>{statusNames[status]}</td><td className="network-address">{address ?? '—'}</td>
        </tr>)}</tbody>
      </table>
    </div>}
    {(view.offsets.length > 1 || next !== undefined) && <div className="device-actions">
      <button className="quiet" type="button" disabled={!current || view.offsets.length <= 1}
        onClick={() => setView({ ...view, offsets: view.offsets.slice(0, -1) })}>{tr("Назад")}</button>
      <button className="quiet" type="button" disabled={next === undefined} onClick={() => {
        if (next !== undefined) setView({ ...view, offsets: [...view.offsets, next] });
      }}>{tr("Далее")}</button>
    </div>}
  </div>;
}
