import { tr } from '../studio/src/language';
import type { Widget } from '../protocol/types';

const commands = {
  previous: [tr("Предыдущий трек"), 'prev'],
  play_pause: [tr("Воспроизведение или пауза"), 'play'],
  next: [tr("Следующий трек"), 'next'],
  volume_down: [tr("Уменьшить громкость"), 'down'],
  mute: [tr("Отключить или включить звук"), 'mute'],
  volume_up: [tr("Увеличить громкость"), 'up'],
} as const;

// Geometry is also used to paint the controls, so hit regions cannot drift from their icons.
export function mediaControls({ x, y, w, h }: Widget) {
  const height = Math.min(h, Math.max(40, Math.min(68, Math.floor(h / 4))));
  const buttons = Object.entries(commands).slice(h < 160 ? 1 : 0, h >= 300 && w >= 300 ? 6 : 3);
  const edge = (i: number) => Math.ceil(i * w / buttons.length);
  return buttons.map(([command, [label, symbol]], i) => ({
    target: 'media.' + command, label, symbol, x: x + edge(i), y: y + h - height,
    w: edge(i + 1) - edge(i), h: height,
  }));
}
