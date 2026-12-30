import { tr } from '../studio/src/language';
import type { Gesture, Key } from '../protocol/types';
import { PhysicalKey } from './PhysicalKey';

export function DeviceKeys({ sleeping, onGesture, onPower }: {
  sleeping: boolean;
  onGesture(key: Key, gesture: Gesture): void;
  onPower(): void;
}) {
  return (
    <div className="hardware" role="group" aria-label={tr("Виртуальные кнопки")}>
      <PhysicalKey label={tr("Левая кнопка")} disabled={sleeping} onGesture={kind => onGesture('left', kind)} />
      <PhysicalKey label="Home" disabled={sleeping} onGesture={kind => onGesture('home', kind)} />
      <PhysicalKey label={tr("Правая кнопка")} disabled={sleeping} onGesture={kind => onGesture('right', kind)} />
      <button aria-pressed={sleeping} type="button" onClick={onPower}>Power</button>
    </div>
  );
}
