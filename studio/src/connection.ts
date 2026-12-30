import { tr } from './language';
import { createSampleCache } from '../../simulator/samples';
import { useCallback, useEffect, useRef, useState } from 'react';
import { MAX_MESSAGE, VERSION, type ActionSummary, type BridgeHello, type Envelope, type HostMode, type MacroProgress, type ProfileCatalog, type ProfileRecord, type Telemetry } from '../../protocol/types';

export type Role = 'studio' | 'device';
export type ConnectionStatus = 'idle' | 'connecting' | 'online' | 'reconnecting' | 'offline';

type Sample = { data: Telemetry; at: string; stale: boolean };
type Problem = { code: string; message: string };
type RequestOptions = { requestId?: string; onProgress?: (progress: MacroProgress) => void };
type Pending = { resolve: (message: Envelope) => void; reject: (reason: Error) => void; timer: number; onProgress?: RequestOptions['onProgress'] };

export class BridgeError extends Error {
  constructor(readonly code: string, message: string) {
    super(message);
  }
}

export function useBridge(role: Role, enabled = true) {
  const storageKey = 'pocket32.session.' + role;
  const token = useRef<string | null>(sessionStorage.getItem(storageKey));
  const pairCode = useRef('');
  const [attempt, setAttempt] = useState(0);
  const [generation, setGeneration] = useState(0);
  const [status, setStatus] = useState<ConnectionStatus>('idle');
  const [mode, setMode] = useState<HostMode>();
  const [actions, setActions] = useState<readonly ActionSummary[]>([]);
  const [catalog, setCatalog] = useState<ProfileCatalog>();
  const [record, setRecord] = useState<ProfileRecord>();
  const [sample, setSample] = useState<Sample>();
  const [authError, setAuthError] = useState('');
  const sender = useRef<(type: string, payload: unknown, options?: RequestOptions) => Promise<Envelope>>(unavailable);
  const request = useCallback((type: string, payload: unknown, options?: RequestOptions) =>
    sender.current(type, payload, options), []);

  useEffect(() => {
    if (enabled && role === 'studio' && location.pathname === '/studio' && location.hash.startsWith('#launch=')) {
      const ticket = location.hash.slice('#launch='.length);
      history.replaceState(history.state, '', location.pathname + location.search);
      if (location.hostname === '127.0.0.1' && /^[a-f0-9]{64}$/.test(ticket)) {
        pairCode.current = ticket;
        token.current = null;
      }
    }
    const markSampleStale = () => {
      setSample(current => current && !current.stale ? { ...current, stale: true } : current);
    };
    let code = pairCode.current;
    if (!enabled || (!token.current && !code)) {
      markSampleStale();
      setStatus(enabled ? 'idle' : 'offline');
      return;
    }

    let socket: WebSocket | undefined;
    let reconnectTimer = 0;
    let heartbeatTimer = 0;
    let telemetryTimer = 0;
    let disposed = false;
    let delay = 400;
    const pending = new Map<string, Pending>();

    const clearPending = () => {
      for (const request of pending.values()) {
        window.clearTimeout(request.timer);
        request.reject(new BridgeError('disconnected', tr("Связь прервалась. Результат запроса неизвестен.")));
      }
      pending.clear();
      sender.current = unavailable;
    };

    const connect = () => {
      if (disposed) return;
      setStatus(token.current ? 'reconnecting' : 'connecting');
      const url = new URL('/ws', window.location.origin);
      url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
      const ws = new WebSocket(url);
      const prepareSample = createSampleCache();
      socket = ws;
      let lastSeen = Date.now();
      let authenticated = false;
      let receivedSnapshot = false;
      const send = (type: string, payload: unknown, requestId: string = crypto.randomUUID()) => {
        const frame: Envelope = { v: VERSION, type, requestId, timestamp: new Date().toISOString(), payload };
        const data = JSON.stringify(frame);
        if (new TextEncoder().encode(data).length > MAX_MESSAGE) {
          throw new BridgeError('message_too_large', tr("Профиль слишком большой. Уменьшите число виджетов или длину подписей."));
        }
        ws.send(data);
      };
      const timedOut = window.setTimeout(() => {
        if (!receivedSnapshot) ws.close();
      }, 10_000);

      ws.onmessage = event => {
        if (disposed) return;
        const message: Envelope = JSON.parse(event.data);
        lastSeen = Date.now();
        if (message.v !== VERSION) {
          setAuthError(tr("Версии клиента и Bridge различаются."));
          ws.close();
          return;
        }
        if (message.type === 'hello' && !authenticated) {
          const host = (message.payload as BridgeHello).mode;
          setMode(host);
          if (role === 'studio') setActions([]);
          if (token.current) send('auth', { token: token.current });
          else send('pair.request', { role, code });
          return;
        }
        if (!authenticated) {
          const rejectAuthentication = (problem: string) => {
            setAuthError(problem);
            setRecord(undefined);
            setSample(undefined);
            setMode(undefined);
            setActions([]);
            setCatalog(undefined);
            token.current = null;
            code = '';
            pairCode.current = '';
            sessionStorage.removeItem(storageKey);
            ws.close();
          };
          if (message.type === 'error') {
            rejectAuthentication(code.length === 64
              ? tr("Ссылка для входа устарела. Снова откройте ярлык Pocket32 на компьютере.")
              : (message.payload as Problem).message);
            return;
          }
          if (message.type !== 'pair.response' && message.type !== 'auth') return;
          const body = message.payload as { role: Role; token?: string };
          if (body.role !== role) {
            rejectAuthentication(tr("Эта сессия выдана для другого клиента."));
            return;
          }
          if (body.token) {
            token.current = body.token;
            sessionStorage.setItem(storageKey, body.token);
            setGeneration(previous => previous + 1);
          }
          code = '';
          pairCode.current = '';
          authenticated = true;
          setAuthError('');
          sender.current = (type, payload, options) => new Promise((resolve, reject) => {
            if (ws.readyState !== WebSocket.OPEN) {
              reject(new BridgeError('disconnected', tr("Bridge отключён")));
              return;
            }
            const id = options?.requestId ?? crypto.randomUUID();
            let timeout = 5_000;
            if (type === 'action.execute' || type === 'action.preview' || type === 'macro.run') timeout = 45_000;
            if (type === 'application.list') timeout = 8_000;
            // The Windows file dialog stays open while the user browses.
            if (type === 'application.pick' || type === 'startup.save') timeout = 10 * 60_000;
            if (['application.edit', 'application.save', 'application.allow', 'asset.actionIcon'].includes(type)) timeout = 60_000;
            if (type === 'power.set' || type === 'sleep.set' || type === 'eink.set' || type === 'eink.clear') timeout = 10000;
            const timer = window.setTimeout(() => {
              pending.delete(id);
              reject(new BridgeError('timeout', tr("Bridge не подтвердил запрос")));
            }, timeout);
            pending.set(id, { resolve, reject, timer, onProgress: options?.onProgress });
            try {
              send(type, payload, id);
            } catch (error) {
              pending.delete(id);
              window.clearTimeout(timer);
              reject(error);
            }
          });
          heartbeatTimer = window.setInterval(() => {
            if (Date.now() - lastSeen > 22_000) ws.close();
            else if (ws.readyState === WebSocket.OPEN) send('heartbeat', {});
          }, 9_000);
          return;
        }
        switch (message.type) {
          case 'profile.snapshot':
          case 'profile.saved': {
            const next = message.payload as ProfileRecord;
            const initial = !receivedSnapshot;
            receivedSnapshot = true;
            setRecord(previous => !initial && previous && previous.revision > next.revision ? previous : next);
            if (initial) {
              window.clearTimeout(timedOut);
              delay = 400;
              setStatus('online');
            }
            if (role === 'studio' && message.type === 'profile.snapshot') send('profile.list', {});
            break;
          }
          case 'telemetry.snapshot':
            setSample({ data: prepareSample(message.payload as Telemetry), at: message.timestamp, stale: false });
            window.clearTimeout(telemetryTimer);
            telemetryTimer = window.setTimeout(markSampleStale, 5_000);
            break;
          case 'profile.catalog':
            setCatalog(message.payload as ProfileCatalog);
            break;
          case 'action.catalog':
            setActions((message.payload as { actions: ActionSummary[] }).actions);
            break;
          case 'action.progress':
            if (message.requestId) pending.get(message.requestId)?.onProgress?.(message.payload as MacroProgress);
            return;
          case 'action.started':
            return;
        }
        const request = message.requestId && pending.get(message.requestId);
        if (request && message.requestId) {
          pending.delete(message.requestId);
          window.clearTimeout(request.timer);
          if (message.type === 'error') {
            const problem = message.payload as Problem;
            request.reject(new BridgeError(problem.code, problem.message));
          } else {
            request.resolve(message);
          }
        }
      };
      ws.onclose = () => {
        window.clearTimeout(timedOut);
        window.clearInterval(heartbeatTimer);
        window.clearTimeout(telemetryTimer);
        if (disposed) return;
        markSampleStale();
        clearPending();
        if (token.current) {
          setStatus('reconnecting');
          reconnectTimer = window.setTimeout(connect, delay);
          delay = Math.min(delay * 2, 8_000);
        } else {
          if (code) setAuthError(tr("Bridge недоступен. Проверьте, что он запущен."));
          code = '';
          pairCode.current = '';
          setStatus('idle');
        }
      };
    };

    connect();
    return () => {
      disposed = true;
      window.clearTimeout(reconnectTimer);
      window.clearInterval(heartbeatTimer);
      window.clearTimeout(telemetryTimer);
      clearPending();
      socket?.close();
    };
  }, [attempt, enabled, role, storageKey]);

  return {
    status, record, sample, authError, generation, mode, actions, catalog,
    pair(code: string) {
      setAuthError('');
      pairCode.current = code.trim().toLowerCase();
      setAttempt(value => value + 1);
    },
    request,
  };
}

function unavailable(): Promise<Envelope> {
  return Promise.reject(new BridgeError('disconnected', tr("Bridge отключён")));
}

export type BridgeConnection = ReturnType<typeof useBridge>;
