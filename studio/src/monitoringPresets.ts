import { tr } from './language';
import { logicalCPU, viewport, type LogicalCPUSource, type MetricKey, type Orientation, type Page, type Profile, type Telemetry, type Widget } from '../../protocol/types';

export const monitoringTitle = tr("Мониторинг ПК");

export const monitoringPresets = {
  summary: tr("Сводка"),
  gaming: tr("Игровой"),
  thermal: tr("Температуры"),
  overview: tr("Обзор ПК"),
  cpu: tr("CPU и память"),
  radeon: 'Radeon',
  storage: tr("Диски и сеть"),
} as const;

export type MonitoringPreset = keyof typeof monitoringPresets;
type Reading = readonly [source: MetricKey, label: string];
const overviewCPUCount = 16;
const processorsPerPage = 32;
const maxProcessorPages = 8; // Four of the twelve profile pages are the main presets.

type RoundPreset = 'summary' | 'gaming' | 'thermal';
const readings: Record<Exclude<MonitoringPreset, RoundPreset>, readonly Reading[]> = {
  overview: [
    ['cpu.percent', tr("Загрузка CPU")],
    ['gpu.percent', tr("Загрузка GPU")],
    ['ram.percent', tr("Загрузка RAM")],
    ['disk.system.free.gib', tr("Свободно, диск")],
    ['network.link', tr("Сеть ПК")],
    ['system.uptime.min', tr("Время работы")],
    ['system.power.state', tr("Питание ПК")],
    ['system.battery.percent', tr("Заряд ПК")],
  ],
  cpu: [
    ['cpu.frequency.mhz', tr("Частота CPU")],
    ['cpu.temperature.celsius', tr("Температура CPU")],
    ['cpu.package.watts', tr("Мощность CPU")],
    ['ram.total.gib', tr("Всего RAM")],
    ['ram.used.gib', tr("Занято RAM")],
    ['ram.available.gib', tr("Доступно RAM")],
  ],
  radeon: [
    ['gpu.percent', tr("Загрузка GPU")],
    ['gpu.vram.percent', tr("Занято VRAM")],
    ['gpu.radeon.temperature.celsius', tr("Температура GPU")],
    ['gpu.radeon.hotspot.celsius', 'Hot Spot'],
    ['gpu.radeon.frequency.mhz', tr("Частота GPU")],
    ['gpu.radeon.package.watts', tr("Мощность GPU")],
    ['gpu.radeon.fan.rpm', tr("Вентилятор")],
  ],
  storage: [
    ['disk.system.free.gib', tr("Свободно, диск")],
    ['disk.system.total.gib', tr("Всего, диск")],
    ['disk.system.temperature.celsius', tr("Системный диск")],
    ['disk.temperature.celsius', tr("Макс. температура")],
    ['disk.system.read.mibps', tr("Чтение диска")],
    ['disk.system.write.mibps', tr("Запись на диск")],
    ['network.recv.mibps', tr("Приём по сети")],
    ['network.send.mibps', tr("Передача по сети")],
  ],
};

function processorReadings(telemetry: Telemetry | undefined): Reading[] {
  const detected = Object.keys(telemetry?.metrics ?? {}).flatMap(source => {
    const match = logicalCPU(source);
    return match ? [{ source: source as LogicalCPUSource, group: Number(match[1]), index: Number(match[2]) }] : [];
  }).sort((a, b) => a.group - b.group || a.index - b.index);
  if (!detected.length) {
    return Array.from({ length: overviewCPUCount }, (_, index) => [`cpu.logical.0.${index}.percent`, `0,${index}`]);
  }
  return detected.map(({ source, group, index }) => [source, `${group},${index}`]);
}

function metricGrid(items: readonly Reading[], width: number, columns: number, top: number, height: number, gap: number): Widget[] {
  const margin = 32;
  const cellWidth = Math.floor((width - margin * 2 - gap * (columns - 1)) / columns);
  return items.map(([source, label], index) => ({
    id: source, kind: 'metric', source, label, w: cellWidth, h: height,
    x: margin + (index % columns) * (cellWidth + gap),
    y: top + Math.floor(index / columns) * (height + gap),
  }));
}

const loads: readonly Reading[] = [
  ['cpu.percent', 'CPU'], ['gpu.percent', 'GPU'],
  ['ram.percent', tr("ОЗУ")], ['gpu.vram.percent', 'VRAM'],
];
const temperatures: readonly Reading[] = [
  ['cpu.temperature.celsius', tr("Темп. CPU")], ['gpu.radeon.temperature.celsius', tr("Темп. GPU")],
];
const details: Record<RoundPreset, readonly Reading[]> = {
  summary: [['ram.available.gib', tr("Свободно ОЗУ")]],
  gaming: [
    ['gpu.radeon.hotspot.celsius', 'Hot Spot'],
    ['gpu.radeon.fan.rpm', tr("Вентилятор GPU")],
    ['gpu.radeon.package.watts', tr("Мощность GPU")],
  ],
  thermal: [
    ['gpu.radeon.hotspot.celsius', 'Hot Spot'],
    ['disk.system.temperature.celsius', tr("Системный диск")],
    ['disk.temperature.celsius', tr("Макс. по дискам")],
  ],
};

function roundPage(preset: RoundPreset, orientation: Orientation): Page {
  const { width, height } = viewport(orientation);
  const gauges: Widget[] = loads.map(([source, label]) => ({
    id: source, kind: 'gauge', source, label, x: 0, y: 0, w: 0, h: 0,
  }));
  const metrics: Widget[] = [...temperatures, ...details[preset]].map(([source, label]) => ({
    id: source, kind: 'metric', source, label, x: 0, y: 0, w: 0, h: 0,
  }));
  metrics.push({ id: 'clock', kind: 'clock', label: tr("Время"), x: 0, y: 0, w: 0, h: 0 });
  const widgets = preset === 'thermal' ? [...metrics, ...gauges] : [...gauges, ...metrics];
  const rows = orientation === 'portrait' ? Array<number>(widgets.length / 2).fill(2)
    : preset === 'summary' ? [4, 4] : preset === 'thermal' ? [3, 3, 4] : [4, 3, 3];
  const gap = 12;
  const top = 92;
  const rowHeight = Math.floor((height - top - 76 - gap * (rows.length - 1)) / rows.length);
  let index = 0;
  rows.forEach((columns, row) => {
    const cell = Math.floor((width - 64 - gap * (columns - 1)) / columns);
    for (let col = 0; col < columns; col++) {
      Object.assign(widgets[index++], {
        x: 32 + col * (cell + gap), y: top + row * (rowHeight + gap), w: cell, h: rowHeight,
      });
    }
  });
  return { id: crypto.randomUUID(), title: monitoringPresets[preset], widgets };
}

function basePage(preset: MonitoringPreset, orientation: Orientation, telemetry?: Telemetry): Page {
  if (preset === 'summary' || preset === 'gaming' || preset === 'thermal') return roundPage(preset, orientation);
  if (preset === 'cpu') return cpuPage(orientation, processorReadings(telemetry));
  const { width } = viewport(orientation);
  const landscape = orientation === 'landscape';
  return {
    id: crypto.randomUUID(), title: monitoringPresets[preset],
    widgets: metricGrid(readings[preset], width, landscape ? 3 : 2, 92, landscape ? 96 : 128, 12),
  };
}

function cpuPage(orientation: Orientation, processors: readonly Reading[]): Page {
  const { width } = viewport(orientation);
  const landscape = orientation === 'landscape';
  return {
    id: crypto.randomUUID(), title: monitoringPresets.cpu,
    widgets: [
      ...metricGrid(readings.cpu, width, landscape ? 3 : 2, 92, landscape ? 62 : 64, 12),
      { id: 'processors', kind: 'text', label: tr("Логические CPU"), x: 32, y: landscape ? 240 : 314, w: width - 64, h: 40 },
      ...metricGrid(processors.slice(0, overviewCPUCount), width, landscape ? 8 : 4, landscape ? 292 : 360, landscape ? 54 : 82, 10),
    ],
  };
}

export function monitoringProfile(current: Profile, telemetry?: Telemetry, orientation = current.orientation): Profile {
  const { refreshMs } = current;
  const processors = processorReadings(telemetry);
  const end = Math.min(processors.length, overviewCPUCount + maxProcessorPages * processorsPerPage);
  const { width } = viewport(orientation);
  const landscape = orientation === 'landscape';
  const extraPages: Page[] = [];
  for (let start = overviewCPUCount; start < end; start += processorsPerPage) {
    const stop = Math.min(start + processorsPerPage, end);
    extraPages.push({
      id: crypto.randomUUID(), title: `${tr("Логические CPU ")}${start + 1}–${stop}`,
      widgets: metricGrid(processors.slice(start, stop), width, landscape ? 8 : 4, 92, 68, 10),
    });
  }
  return {
    version: 3, id: crypto.randomUUID(), title: monitoringTitle, orientation, refreshMs,
    pages: [
      monitoringPage('overview', orientation),
      styleMonitoring(cpuPage(orientation, processors)),
      ...extraPages.map(styleMonitoring),
      monitoringPage('radeon', orientation),
      monitoringPage('storage', orientation),
    ],
    buttons: {
      'left.short': { kind: 'previous' },
      'right.short': { kind: 'next' },
      'home.short': { kind: 'home' },
    },
  };
}

function styleMonitoring(page: Page): Page {
  return {
    ...page, island: 'full', dots: true,
    widgets: page.widgets.map(w => {
      if (w.kind === 'clock' || w.kind === 'text') return { ...w, style: { card: 'plain' } };
      if (w.source?.startsWith('cpu.logical.')) return { ...w, style: { radius: 10, density: 'compact' } };
      const symbol = w.source === 'cpu.percent' ? 'cpu' : w.source === 'gpu.percent' ? 'gpu'
        : w.source === 'ram.percent' ? 'ram' : undefined;
      return { ...w, style: { symbol, density: w.h < 100 ? 'compact' : 'normal' } };
    }),
  };
}

export function monitoringPage(preset: MonitoringPreset, orientation: Orientation, telemetry?: Telemetry) {
  return styleMonitoring(basePage(preset, orientation, telemetry));
}

export const dictelloNames = {
  home: tr("Главная"), monitor: tr("Мониторинг"), game: tr("Игровой"), music: tr("Музыка"),
  deck: 'Stream Deck', minimal: tr("Минимализм"), temps: tr("Температуры"), desk: tr("Рабочий стол"), all: tr("Полный комплект"),
};
export type DictelloPreset = keyof typeof dictelloNames;
export const dictelloKeys = Object.keys(dictelloNames) as DictelloPreset[];
type Single = Exclude<DictelloPreset, 'all'>;
type Tile = Omit<Widget, 'id' | 'x' | 'y' | 'w' | 'h'>;
type Style = NonNullable<Widget['style']>;
export type DeckGrid = { rows: number; columns: number };
export const defaultDeck = (orientation: Orientation) => orientation === 'portrait'
  ? { rows: 4, columns: 3 } : { rows: 2, columns: 6 };

const clock: Tile = { kind: 'clock', label: tr("Время"), style: { card: 'plain', layout: 'right' } };
const player: Tile = { kind: 'media', label: tr("Сейчас играет") };
const metric = (source: MetricKey, label: string, kind: Widget['kind'] = 'metric', style?: Style): Tile =>
  ({ source, kind, label, style });
const cpu = metric('cpu.percent', tr("Процессор"), 'gauge', { symbol: 'cpu' });
const gpu = metric('gpu.percent', tr("Видеокарта"), 'gauge', { symbol: 'gpu' });
const ram = metric('ram.percent', tr("Память"), 'progress', { symbol: 'ram', layout: 'absolute' });
const vram = metric('gpu.vram.percent', tr("Видеопамять"), 'progress', { layout: 'dots' });
const volume = metric('audio.volume.percent', tr("Громкость"), 'progress', { symbol: 'volume', layout: 'dots' });
const cpuTemp = metric('cpu.temperature.celsius', tr("Температура CPU"), 'gauge', { min: 20, max: 100 });
const gpuTemp = metric('gpu.radeon.temperature.celsius', tr("Температура GPU"), 'gauge', { min: 20, max: 110 });
const traffic = [metric('network.recv.mibps', tr("Загрузка")), metric('network.send.mibps', tr("Отдача"))];
const history = [cpuTemp, gpuTemp].map((w): Tile => ({ ...w, label: w.source === 'cpu.temperature.celsius' ? 'CPU' : 'GPU', kind: 'history' }));
const power = [metric('cpu.package.watts', tr("Мощность CPU")), metric('gpu.radeon.package.watts', tr("Мощность GPU")),
  metric('gpu.radeon.fan.rpm', tr("Вентилятор"))];
const stats = [metric('cpu.percent', 'CPU'), metric('gpu.percent', 'GPU'), metric('ram.percent', 'RAM')];

function app(index: number, label = tr("Программа ") + (index + 1), symbol = 'app'): Tile {
  return { kind: 'action', label, target: 'unassigned.' + index, style: { symbol, layout: 'tile' } };
}
const apps = [
  { ...app(0, 'Discord', 'discord'), style: { symbol: 'discord', card: 'black', layout: 'tile' } },
  app(1, 'Steam', 'steam'), app(2, tr("Музыка"), 'music'),
] satisfies Tile[];
export const mediaCommands = [
  ['play_pause', tr("Пуск / пауза"), 'play'], ['previous', tr("Предыдущий"), 'prev'], ['next', tr("Следующий"), 'next'],
  ['play', tr("Воспроизвести"), 'play'], ['pause', tr("Пауза"), 'pause'], ['forward', tr("Вперёд"), 'forward'],
  ['backward', tr("Назад"), 'back'], ['volume_up', tr("Громче"), 'up'], ['volume_down', tr("Тише"), 'down'],
  ['mute', tr("Без звука"), 'mute'], ['volume.50', tr("Громкость 50%"), 'volume'],
] as const;

export function mediaButton([command, label, symbol]: typeof mediaCommands[number]): Tile {
  return { kind: 'action', target: 'media.' + command, label, style: { symbol, layout: 'horizontal' } };
}

function dictelloPage(id: Single, orientation: Orientation, grid: DeckGrid): Page {
  const { width, height } = viewport(orientation);
  const wide = orientation === 'landscape';
  const page: Page = { id: crypto.randomUUID(), title: dictelloNames[id], island: 'full', dots: true, widgets: [] };
  const row = (y: number, h: number, items: Tile[], x = 8, span = width - 16, gap = 12) => {
    const stride = (span + gap) / items.length;
    items.forEach((item, i) => {
      const start = Math.round(stride * i);
      page.widgets.push({
        ...item, id: crypto.randomUUID(), x: x + start, y, w: Math.round(stride * (i + 1)) - start - gap, h,
      });
    });
  };
  switch (id) {
    case 'home':
      if (wide) {
        row(52, 94, [clock], 8, 326);
        row(158, 158, [ram], 8, 326);
        row(52, 264, [cpu, gpu], 346, 446);
        row(328, 112, apps);
      } else {
        row(52, 112, [clock]);
        row(172, 286, [cpu, gpu]);
        row(476, 110, [ram]);
        row(606, 144, apps);
      }
      break;
    case 'monitor':
      if (wide) {
        row(52, 92, [clock, ram, vram]);
        row(156, 284, [cpu, gpu], 8, 506);
        row(156, 136, [traffic[0]], 526, 266);
        row(304, 136, [traffic[1]], 526, 266);
      } else {
        row(52, 96, [clock]);
        row(160, 278, [cpu, gpu]);
        row(450, 94, [ram]);
        row(556, 94, [vram]);
        row(662, 96, traffic);
      }
      break;
    case 'game': {
      const games = [apps[1], app(2, 'HoYoPlay'), apps[0]];
      if (wide) {
        row(52, 288, [gpu], 8, 254);
        row(52, 174, [cpu], 274, 196);
        row(238, 102, [ram], 274, 196);
        row(52, 96, [vram], 482, 310);
        row(160, 180, games, 482, 310);
        row(352, 88, [player]);
      } else {
        row(52, 324, [gpu], 8, 258);
        row(52, 208, [cpu], 278, 194);
        row(272, 104, [ram], 278, 194);
        row(388, 98, [vram]);
        row(498, 140, games);
        row(650, 108, [player]);
      }
      break;
    }
    case 'music':
      row(52, wide ? 76 : 106, [clock]);
      row(wide ? 140 : 170, wide ? 300 : 588, [player]);
      break;
    case 'deck': {
      const columns = Math.max(1, Math.min(7, Math.floor(grid.columns)));
      const rows = Math.max(1, Math.min(Math.floor(28 / columns), wide ? 5 : 8, Math.floor(grid.rows)));
      const stride = (height - 180) / rows;
      for (let i = 0; i < rows; i++) {
        const y = Math.round(i * stride);
        row(52 + y, Math.round((i + 1) * stride) - y - 10, Array.from({ length: columns }, (_, j) =>
          apps[i * columns + j] ?? app(i * columns + j)), 8, width - 16, 10);
      }
      row(height - 128, 88, [1, 0, 2, 9].map(i => {
        const button = mediaButton(mediaCommands[i]);
        return { ...button, style: { ...button.style, layout: 'icon', card: i === 0 ? 'black' : 'outline' } };
      }));
      break;
    }
    case 'minimal':
      row(wide ? 86 : 152, wide ? 172 : 316, [{ ...clock, style: { card: 'plain', layout: 'below' } }]);
      row(wide ? 294 : 534, 108, stats.map(s => ({ ...s, style: { card: 'plain' } })));
      break;
    case 'temps':
      if (wide) {
        row(52, 262, [cpuTemp, gpuTemp], 8, 532);
        row(326, 114, history, 8, 532);
        power.forEach((w, index) => row(52 + 133 * index, 121, [w], 552, 240));
      } else {
        row(52, 302, [cpuTemp, gpuTemp]);
        row(366, 132, history);
        row(510, 118, power.slice(0, 2));
        row(640, 118, power.slice(2));
      }
      break;
    case 'desk':
      if (wide) {
        row(52, 88, [clock], 8, 346);
        row(152, 100, stats, 8, 346);
        row(264, 176, apps, 8, 346);
        row(52, 274, [player], 366, 426);
        row(338, 102, [volume], 366, 426);
      } else {
        row(52, 100, [clock]);
        row(164, 112, stats);
        row(288, 202, [player]);
        row(502, 98, [volume]);
        row(612, 146, apps);
      }
      break;
  }
  return page;
}

export function dictelloProfile(id: DictelloPreset, orientation: Orientation, refreshMs: number,
  grid = defaultDeck(orientation)): Profile {
  const pages = dictelloKeys.filter((key): key is Single => key !== 'all' && (id === 'all' || id === key))
    .map(key => dictelloPage(key, orientation, grid));
  return {
    version: 3, id: crypto.randomUUID(), title: 'Dictello — ' + dictelloNames[id], orientation, refreshMs, pages,
    buttons: { 'left.short': { kind: 'previous' }, 'right.short': { kind: 'next' }, 'home.short': { kind: 'home' } },
  };
}
