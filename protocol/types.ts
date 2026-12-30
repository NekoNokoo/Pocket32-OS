export const VERSION = 1;
export const MAX_MESSAGE = 96 * 1024;
export const MIN_WIDGET_FONT_SIZE = 10;
export const MAX_WIDGET_FONT_SIZE = 64;

export type Orientation = 'portrait' | 'landscape';
export type LogicalCPUSource = `cpu.logical.${number}.${number}.percent`;
export const logicalCPU = (source: string) => /^cpu\.logical\.(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3})\.percent(?![\s\S])/.exec(source);

export type MetricKey = LogicalCPUSource | 'cpu.percent' | 'cpu.frequency.mhz' | 'ram.percent' | 'gpu.percent' | 'gpu.vram.percent'
  | 'ram.total.gib' | 'ram.used.gib' | 'ram.available.gib' | 'disk.system.total.gib' | 'disk.system.free.gib'
  | 'disk.system.read.mibps' | 'disk.system.write.mibps'
  | 'network.recv.mibps' | 'network.send.mibps' | 'network.link'
  | 'system.uptime.min' | 'system.power.state' | 'system.battery.percent'
  | 'cpu.temperature.celsius' | 'cpu.package.watts' | 'gpu.radeon.temperature.celsius' | 'gpu.radeon.hotspot.celsius'
  | 'gpu.radeon.frequency.mhz' | 'gpu.radeon.package.watts' | 'gpu.radeon.fan.rpm'
  | 'disk.temperature.celsius' | 'disk.system.temperature.celsius' | 'reader.battery.percent' | 'audio.volume.percent' | 'disk.system.used.percent';
export type WidgetKind = 'text' | 'metric' | 'progress' | 'action' | 'page' | 'image' | 'gauge' | 'clock' | 'status' | 'separator' | 'media' | 'history';

export interface MonoAsset {
  name: string;
  width: number;
  height: number;
  bits: string;
}

export const MAX_ASSETS = 8;
export const MAX_ASSET_BYTES = 48_000;

export const bitmapStride = (width: number) => Math.ceil(width / 8);
export const bitmapByteLength = (asset: Pick<MonoAsset, 'width' | 'height'>) => bitmapStride(asset.width) * asset.height;

export interface WidgetStyle {
  card?: 'outline' | 'plain' | 'black' | 'pill';
  radius?: number;
  stroke?: number;
  align?: 'left' | 'center' | 'right';
  symbol?: string;
  title?: boolean;
  units?: boolean;
  density?: 'compact' | 'normal' | 'airy';
  layout?: 'auto' | 'dots' | 'solid' | 'segments' | 'absolute' | 'both' | 'right' | 'below' | 'time' | 'date' | 'icon' | 'text' | 'horizontal' | 'tile';
  min?: number;
  max?: number;
  interval?: number;
}

export interface Widget {
  style?: WidgetStyle;
  id: string;
  kind: WidgetKind;
  label: string;
  x: number;
  y: number;
  w: number;
  h: number;
  source?: MetricKey;
  target?: string;
  group?: string;
  icon?: string;
  fontSize?: number;
}

export interface Page {
  island?: 'full' | 'compact' | 'hidden';
  theme?: 'outline' | 'plain' | 'black';
  indicators?: number;
  dots?: boolean;
  preferredSource?: string;
  id: string;
  title: string;
  widgets: Widget[];
}

export type Key = 'left' | 'right' | 'home';
export type Gesture = 'short' | 'long' | 'double';
export type ButtonEvent = `${Key}.${Gesture}`;
export type Binding = {
  kind: 'previous' | 'next' | 'home' | 'page' | 'action';
  target?: string;
};

export interface Profile {
  version: 1 | 2 | 3;
  id: string;
  title: string;
  orientation: Orientation;
  refreshMs: number;
  pages: Page[];
  buttons?: Partial<Record<ButtonEvent, Binding>>;
  assets?: Record<string, MonoAsset>;
}

export interface ProfileRecord {
  revision: number;
  profile: Profile;
}

export interface ProfileCatalog {
  revision: number;
  activeId: string;
  profiles: { id: string; title: string }[];
}

export type HostMode = 'mock' | 'windows';

export type BridgeHello = { mode: HostMode; actionEpoch?: string };
export type PairRequest =
  | { role: 'studio'; code: string; actionEpoch?: never } // 12 hex digits or a 64-digit loopback launch ticket
  | { role: 'device'; code: string; actionEpoch?: string };
export type DeviceActionRequest = { id: string; actionEpoch?: string };

export interface ProcessPage {
  processes: { pid: number; name: string; threads: number }[];
  next?: number;
}

export interface ApplicationPage {
  applications: { name: string; version?: string; publisher?: string; source: 'desktop' | 'packaged' }[];
  next?: number;
  partial: boolean;
}

export interface NetworkInterfacePage {
  interfaces: { index: number; name: string; status: 'up' | 'down' | 'dormant' | 'unknown'; address?: string }[];
  next?: number;
}

export interface ActionSummary {
  id: string;
  label: string;
  kind: 'application' | 'script' | 'macro' | 'media' | 'diagnostic' | 'shortcut' | 'open' | 'link';
}

export interface ScriptReport {
  stdout: string;
  stderr: string;
  exitCode?: number;
  truncated: boolean;
}

export interface ActionCancelRequest {
  requestId: string;
}

export interface DeviceSDSetup {
  v: 1;
  host: string;
  port: number;
  ca: string;
  pin: string;
}

export interface MediaInfo {
  title?: string; artist?: string; album?: string; source?: string; playing?: boolean;
  position?: number; duration?: number; coverId?: string; cover?: string;
}
export interface Telemetry {
  media?: MediaInfo;
  utcOffsetMinutes?: number;
  mode: HostMode;
  metrics: Partial<{ [K in MetricKey]: { status: 'ok' | 'unavailable'; value?: number } }>;
}

export interface Envelope<T = unknown> {
  v: number;
  type: string;
  requestId?: string;
  timestamp: string;
  payload: T;
}

export const viewport = (orientation: Orientation) =>
  orientation === 'portrait' ? { width: 480, height: 800 } : { width: 800, height: 480 };
export type DeviceMediaPermission = { enabled: boolean };
export type DeviceStatus = {
  mediaEnabled?: boolean;
  state: 'disabled' | 'unpaired' | 'paired' | 'online';
  address?: string;
  codeAvailable: boolean;
  codeRevision: number;
};

export type DevicePairingCode = { code: string; revision: number; expiresAt: string };

export type MacroStep = { action: string } | { delayMs: number };

export interface StudioMacro {
  id: string;
  label: string;
  onError: 'stop' | 'continue';
  steps: MacroStep[];
}

export interface MacroCatalog {
  revision: number;
  macros: StudioMacro[];
}

export interface MacroRun {
  id: string;
  revision: number;
}

export interface MacroCancel {
  requestId: string;
}

export interface MacroProgress {
  processed: number;
  total: number;
  failed: number;
}

export interface Shortcut {
  id: string;
  label: string;
  keys: string[];
  device: boolean;
}

export interface ShortcutCatalog {
  revision: number;
  shortcuts: Shortcut[];
}

export interface ShortcutOptions {
  catalog: ShortcutCatalog;
  keys: string[];
}

export interface DeviceLaunchers {
  revision: number;
  items: (Pick<ActionSummary, 'id' | 'label'> & {
    kind: 'application' | 'media' | 'shortcut' | 'diagnostic';
  })[];
}

export interface UpdateOfferRequest {
  current: number;
}

export interface UpdateOffer {
  id: string;
  header: string;
}

export interface UpdateChunkRequest {
  id: string;
  offset: number;
}

export interface UpdateChunk extends UpdateChunkRequest {
  data: string;
}

export interface DeviceProfileActivation {
  id: string;
  revision: number;
}

export interface SleepSet { bits: string }
export interface SleepSaved { custom: boolean }
export interface SleepImage extends SleepSet { crc: number }
export interface SleepAck { ok: boolean }

export interface ApplicationChoice {
  id: string;
  label: string;
  allowed: boolean;
  saved?: boolean;
}
export interface ApplicationSave {
  strict?: boolean;
  token: string;
  label: string;
  args: string[];
  workingDir: string;
  icon?: MonoAsset;
}
export interface ApplicationPreview extends ApplicationChoice, ApplicationSave {
  signed?: boolean;
  path: string;
  shortcut?: string;
  changed?: boolean;
  originalIcon?: MonoAsset;
}
export type ApplicationSelection = ApplicationPreview | { cancelled: true };
export interface ApplicationChoices {
  items: ApplicationChoice[];
  next?: number;
}

export type EinkSettings = { mode: number; fullAfter: number; intervalMs: number };

export interface StartupState {
  login: boolean;
  tray: boolean;
  monitor: boolean;
  port: number;
  warning?: string;
}

export type StartupSave = Omit<StartupState, 'warning'> & { choose: boolean };

export interface PowerSettings {
  minutes: number;
  keepOnline: boolean;
  keepCharging: boolean;
  afterDisconnect: boolean;
}

export type DesktopPanel = { panel: 'setup' | 'updates' };
export type SensorProbe = { port: number };
export type SensorProbeResult = { available: boolean };
