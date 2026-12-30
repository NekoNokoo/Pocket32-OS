import type { MonoAsset, Telemetry } from '../protocol/types';

type Sample = { data: Telemetry; cover?: MonoAsset };
const context = new WeakMap<Telemetry, { history: Telemetry[]; cover?: MonoAsset }>();
export const coverOf = (data?: Telemetry) => data && context.get(data)?.cover;
export const historyOf = (data?: Telemetry) => data ? context.get(data)?.history ?? [data] : [];

// State belongs to a single socket. A stale cover must not survive pairing with a different host.
export function createSampleCache() {
  let previous: Telemetry[] = [];
  let cached: Sample['cover'];
  return (data: Telemetry) => {
    const { cover, coverId } = data.media ?? {};
    if (coverId && cover && cached?.name !== coverId && /^[A-Za-z0-9+/]{2731}=$/.test(cover)) {
      cached = { name: coverId, width: 128, height: 128, bits: cover };
    }
    const history = [...previous, data];
    context.set(data, { history, cover: coverId === cached?.name ? cached : undefined });
    // Retain numeric values only. Avoid keeping chains of snapshots alive through the WeakMap.
    previous = [...previous.slice(-30), { mode: data.mode, metrics: data.metrics }];
    return data;
  };
}
