import { locale, tr } from '../studio/src/language';
import type { MetricKey, Telemetry } from '../protocol/types';
import { formatMetricValue, metricValue } from './render';

const readings: ReadonlyArray<[MetricKey, string]> = [
  ['cpu.percent', tr("Процессор")],
  ['cpu.frequency.mhz', tr("Частота CPU")],
  ['ram.percent', tr("Память")],
  ['gpu.percent', tr("Графика")],
  ['gpu.vram.percent', tr("Видеопамять")],
  ['ram.total.gib', tr("Всего RAM")],
  ['ram.used.gib', tr("Занято RAM")],
  ['ram.available.gib', tr("Доступно RAM")],
  ['disk.system.total.gib', tr("Системный диск · всего")],
  ['disk.system.free.gib', tr("Системный диск · свободно")],
  ['disk.system.temperature.celsius', tr("Температура системного диска")],
  ['disk.temperature.celsius', tr("Макс. температура накопителей")],
  ['disk.system.read.mibps', tr("Чтение системного диска")],
  ['disk.system.write.mibps', tr("Запись системного диска")],
  ['network.recv.mibps', tr("Приём по сети")],
  ['network.send.mibps', tr("Передача по сети")],
  ['network.link', tr("Физическая сеть ПК")],
  ['system.uptime.min', tr("Время работы ПК")],
  ['system.power.state', tr("Питание ПК")],
  ['system.battery.percent', tr("Заряд ПК")],
];

export function TelemetryReadings({ telemetry, timestamp, showTimestamp = false }: {
  telemetry?: Telemetry;
  timestamp?: string;
  showTimestamp?: boolean;
}) {
  return (
    <dl className="readings">
      {readings.map(([key, label]) => {
        const value = metricValue(telemetry, key);
        return <div key={key}><dt>{label}</dt><dd>{formatMetricValue(value, key) ?? tr("Недоступно")}</dd></div>;
      })}
      {showTimestamp && (
        <div><dt>{tr("Последнее обновление")}</dt><dd>{timestamp
          ? <time dateTime={timestamp}>{new Date(timestamp).toLocaleTimeString(locale())}</time>
          : '—'}</dd></div>
      )}
    </dl>
  );
}
