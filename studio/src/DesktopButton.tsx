import { useState } from 'react';
import { tr } from './language';
import type { DesktopPanel } from '../../protocol/types';
import type { BridgeConnection } from './connection';

export function DesktopButton({ bridge, panel }: DesktopPanel & {bridge: BridgeConnection}) {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  async function open() {
    setProblem('');
    setBusy(true);
    try {
      const result = await bridge.request('desktop.open', {panel});
      if (result.type !== 'desktop.opened') throw new Error(tr("Bridge не подтвердил запрос"));
    } catch (reason) {
      setProblem(reason instanceof Error ? reason.message : tr("Не удалось открыть окно Windows."));
    } finally { setBusy(false); }
  }
  return <div className="desktop-button">
    <button type="button" className={panel === 'setup' ? 'primary' : 'quiet'}
      onClick={() => void open()} disabled={busy || bridge.status !== 'online'}>
      {panel === 'setup' ? tr("Настроить подключение") : tr("Обновления Pocket32")}
    </button>
    {problem && <p className="error" role="alert">{problem}</p>}
  </div>;
}
