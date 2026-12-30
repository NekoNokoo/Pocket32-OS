import { tr } from '../studio/src/language';
import { useEffect, useRef } from 'react';
import type { Gesture } from '../protocol/types';

export function PhysicalKey({ label, onGesture, disabled }: {
  label: string;
  onGesture(gesture: Gesture): void;
  disabled: boolean;
}) {
  const down = useRef<number | undefined>(undefined);
  const short = useRef<number | undefined>(undefined);
  const fire = useRef(onGesture);
  useEffect(() => { fire.current = onGesture; }, [onGesture]);
  useEffect(() => () => {
    window.clearTimeout(short.current);
    short.current = undefined;
    down.current = undefined;
  }, [disabled]);

  return (
    <button type="button" disabled={disabled} title={tr("Короткое, длительное или двойное нажатие")}
      onPointerDown={event => {
        if (event.button !== 0) return;
        down.current = performance.now();
        event.currentTarget.setPointerCapture(event.pointerId);
      }}
      onPointerUp={() => {
        if (down.current === undefined) return;
        const held = performance.now() - down.current;
        down.current = undefined;
        if (held >= 500) {
          window.clearTimeout(short.current);
          short.current = undefined;
          fire.current('long');
        } else if (short.current !== undefined) {
          window.clearTimeout(short.current);
          short.current = undefined;
          fire.current('double');
        } else {
          short.current = window.setTimeout(() => {
            short.current = undefined;
            fire.current('short');
          }, 260);
        }
      }}
      onPointerCancel={() => { down.current = undefined; }}
      onClick={event => { if (event.detail === 0) fire.current('short'); }}>
      {label}
    </button>
  );
}
