import { useEffect, useState } from 'react';

const clockFormat = new Intl.DateTimeFormat('ru-RU', {
  hour: '2-digit', minute: '2-digit', hourCycle: 'h23',
});

export function useDeviceClock() {
  const [value, setValue] = useState(() => clockFormat.format(Date.now()));
  useEffect(() => {
    let timer: number;
    const refresh = () => {
      const now = Date.now();
      setValue(clockFormat.format(now));
      window.clearTimeout(timer);
      timer = window.setTimeout(refresh, 60_000 - now % 60_000 + 10);
    };
    refresh();
    document.addEventListener('visibilitychange', refresh);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener('visibilitychange', refresh);
    };
  }, []);
  return value;
}
