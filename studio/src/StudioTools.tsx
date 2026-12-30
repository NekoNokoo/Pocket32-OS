import { useEffect, useRef } from 'react';
import { viewport, type Profile, type Page, type Telemetry } from '../../protocol/types';
import { makeFrame, paintFrame } from '../../simulator/render';
import { tr } from './language';

const paths = {
  undo: 'M9 5 3 11l6 6M3 11h11a6 6 0 0 1 0 12h-3',
  redo: 'M15 5l6 6-6 6m6-6H10a6 6 0 0 0 0 12h3',
  upload: 'M12 16V3m-6 6 6-6 6 6M4 15v5h16v-5',
  eye: 'M2 12Q12 -4 22 12 12 28 2 12M15 12a3 3 0 1 1-6 0 3 3 0 0 1 6 0',
  user: 'M16 7a4 4 0 1 1-8 0 4 4 0 0 1 8 0M5 21a7 7 0 0 1 14 0Z',
  zoom: 'M17 10a7 7 0 1 1-14 0 7 7 0 0 1 14 0m-2 5 6 6',
  plus: 'M12 3v18M3 12h18',
};
export function ToolIcon({name}: {name: keyof typeof paths}) {
  return <svg width="19" height="19" viewBox="0 0 24 25" stroke="currentColor" fill="none" strokeWidth="1.8"
    strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d={paths[name]} /></svg>;
}

// Snapshot a page when its layout changes. Live telemetry belongs on the central canvas.
export function PageThumbnail({profile, page, index, minute, telemetry}: {
  profile: Profile; page: Page; index: number; minute: string; telemetry?: Telemetry;
}) {
  const ref = useRef<HTMLCanvasElement>(null);
  const {orientation, assets, version, pages} = profile;
  const size = viewport(orientation);
  useEffect(() => {
    const canvas = ref.current!;
    const timer = window.setTimeout(() => {
      const ctx = canvas.getContext('2d');
      if (!ctx) return;
      const frame = makeFrame(viewport(orientation), page, assets, (index + 1) + ' / ' + pages.length, {
        version, minute, telemetry, online: !!telemetry, status: tr("Редактор"), actionsEnabled: true,
      });
      paintFrame(ctx, frame, {x: 0, y: 0, w: frame.width, h: frame.height});
    }, 80);
    return () => clearTimeout(timer);
  }, [page, orientation, assets, version, index, pages.length, minute, !!telemetry]);
  return <canvas aria-hidden="true" ref={ref} {...size} />;
}
