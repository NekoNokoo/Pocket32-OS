import { tr } from '../studio/src/language';
import type { Telemetry, Widget } from '../protocol/types';

function metricUnit(source: Widget['source']) {
  if (source === 'network.link') return 'link';
  if (source === 'system.power.state') return 'power';
  if (source === 'system.uptime.min') return 'minutes';
  if (source?.endsWith('.mhz')) return tr("МГц");
  if (source?.endsWith('.celsius')) return '°C';
  if (source?.endsWith('.watts')) return tr("Вт");
  if (source?.endsWith('.rpm')) return tr("об/мин");
  if (source?.endsWith('.gib')) return tr("ГиБ");
  if (source?.endsWith('.mibps')) return tr("МиБ/с");
  return '%';
}

export function metricValue(telemetry: Telemetry | undefined, source: Widget['source']) {
  const metric = source && telemetry?.metrics[source];
  if (!metric || metric.status !== 'ok' || typeof metric.value !== 'number' || !Number.isFinite(metric.value)) return;
  const unit = metricUnit(source);
  if (unit === 'link') return metric.value === 0 || metric.value === 1 ? metric.value : undefined;
  if (unit === 'power') return Number.isInteger(metric.value) && metric.value >= 0 && metric.value <= 2 ? metric.value : undefined;
  if (unit === 'minutes') return Number.isInteger(metric.value) && metric.value >= 0 && metric.value < 2 ** 49 ? metric.value : undefined;
  if (source === 'cpu.frequency.mhz') return Number.isInteger(metric.value) && metric.value > 0 && metric.value < 2 ** 32 ? metric.value : undefined;
  if (unit === tr("МГц") || unit === tr("об/мин")) {
    return Number.isInteger(metric.value) && metric.value >= 0 && metric.value <= 100_000 ? metric.value : undefined;
  }
  if (unit === '°C') {
    return metric.value >= -273.15 && metric.value <= 1000 ? Math.round(metric.value * 10) / 10 : undefined;
  }
  if (unit === '%') return Math.max(0, Math.min(100, Math.round(metric.value)));
  const max = unit === tr("Вт") ? 100_000 : unit === tr("ГиБ") ? 2 ** 34 : 2 ** 44;
  if (metric.value >= 0 && metric.value <= max) return Math.round(metric.value * 10) / 10;
}

export function formatMetricValue(value: number | undefined, source: Widget['source']) {
  if (value === undefined) return;
  const unit = metricUnit(source);
  if (unit === 'link') return value === 1 ? tr("Подключено") : tr("Отключено");
  if (unit === 'power') return [tr("От батареи"), tr("От сети"), tr("Заряжается")][value];
  if (unit === tr("МГц") || unit === tr("об/мин")) return value + ' ' + unit;
  if (unit === 'minutes') {
    const days = Math.floor(value / 1440);
    const hours = String(Math.floor(value / 60) % 24).padStart(2, '0');
    const minutes = String(value % 60).padStart(2, '0');
    return (days ? days + tr(" д ") : '') + hours + ':' + minutes;
  }
  return unit === '%' ? value + unit : value.toFixed(1) + ' ' + unit;
}
