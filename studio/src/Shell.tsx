import { tr } from './language';
import { useState, type KeyboardEventHandler, type ReactNode } from 'react';
import type { BridgeConnection, Role } from './connection';

const labels = {
  idle: tr("Требуется сопряжение"),
  connecting: tr("Подключение"),
  online: tr("Bridge подключён"),
  reconnecting: tr("Переподключение"),
  offline: tr("Связь отключена"),
};

export function Shell({ role, bridge, children, tools, onKeyDown }: {
  role: Role; bridge: BridgeConnection; children: ReactNode; tools?: ReactNode; onKeyDown?: KeyboardEventHandler<HTMLElement>;
}) {
  return (
    <div className={role === "studio" ? "shell workspace-a" : "shell"}>
      <div className="titlebar"><span className="brand-mark" aria-hidden="true" /> Pocket32</div>
      <nav className="rail" aria-label={tr("Приложения Pocket32")}>
        <a href="/studio" aria-label="Pocket Studio" aria-current={role === 'studio' ? 'page' : undefined} title="Pocket Studio">
          <span className="rail-icon studio-icon" aria-hidden="true" />
        </a>
        <a href="/simulator" aria-label="Pocket Simulator" aria-current={role === 'device' ? 'page' : undefined} title="Pocket Simulator">
          <span className="rail-icon simulator-icon" aria-hidden="true" />
        </a>
      </nav>
      <main className="work" onKeyDown={onKeyDown} tabIndex={onKeyDown ? -1 : undefined}>
        <header className="work-header">
          <h1>{role === "studio" ? <><span className="brand-mark" aria-hidden="true" />Pocket32 Studio</> : "Pocket Simulator"}</h1>
          {tools && <div className="studio-tools">{tools}</div>}
          <div className="connection-bar">
            {bridge.mode && <span className="mode">{bridge.mode === 'mock' ? 'Mock Mode' : 'Windows'}</span>}
            <span className="connection" data-status={bridge.status} role="status">{labels[bridge.status]}</span>
          </div>
        </header>
        {children}
      </main>
    </div>
  );
}

export function PairingPanel({ bridge }: { bridge: BridgeConnection }) {
  const [code, setCode] = useState('');
  return (
    <form className="pairing panel" onSubmit={event => {
      event.preventDefault();
      bridge.pair(code);
      setCode('');
    }}>
      <svg className="pair-symbol" width="72" height="48" viewBox="0 0 72 48" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" aria-hidden="true">
        <rect x="2" y="6" width="41" height="27" rx="5"/><path d="M22 33v7m-9 0h18"/>
        <rect x="49" y="10" width="21" height="33" rx="4"/><path d="M58 38h3"/>
      </svg>
      <h2>{location.pathname === '/studio' ? tr("Вход в Pocket Studio") : tr("Подключение симулятора")}</h2>
      <p>{location.pathname === '/studio'
        ? tr("Для автоматического входа откройте ярлык Pocket32 или файл Pocket32.exe. Если у вас есть код Studio, введите его ниже.")
        : tr("Введите одноразовый код симулятора. Код для ридера сюда не подходит.")}</p>
      <p>{location.pathname === '/studio'
        ? tr("Получите код Pocket Studio в меню Bridge в трее → «Новые коды сопряжения».")
        : tr("Используйте DEVICE_CODE из терминала или код симулятора из меню Bridge.")}</p>
      <label>{tr("Код сопряжения")}
        <input aria-describedby="code-hint" autoComplete="off" autoCapitalize="off" spellCheck={false} type="password" required
          minLength={12} maxLength={12} pattern="[a-fA-F0-9]{12}" value={code}
          onPaste={event => {
            const pasted = event.clipboardData.getData('text').trim();
            if (/^[a-f0-9]{12}$/i.test(pasted)) {
              event.preventDefault();
              setCode(pasted);
            }
          }}
          onChange={event => setCode(event.target.value)} />
      </label>
      <small id="code-hint">{tr("12 знаков · действует 10 минут")}</small>
      <button className="primary" type="submit" disabled={bridge.status === 'connecting'}>{tr("Подключить")}</button>
      {bridge.authError && <p className="error" role="alert">{bridge.authError}</p>}
    </form>
  );
}

export function ConnectionGate({ bridge }: { bridge: BridgeConnection }) {
  if (bridge.status === 'idle') return <PairingPanel bridge={bridge} />;
  return <p className="waiting" role="status">{tr("Загрузка профиля…")}</p>;
}
