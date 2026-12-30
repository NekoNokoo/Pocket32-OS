import { useState } from 'react';
import type { Binding, ButtonEvent, Gesture, Key, Profile, Widget } from '../protocol/types';

export function useDeviceControls(profile: Profile | undefined, execute: (id: string) => void, initialPage = '') {
  const [pageId, setPage] = useState(initialPage);
  const [sleeping, setSleeping] = useState(false);
  const position = profile ? Math.max(0, profile.pages.findIndex(page => page.id === pageId)) : 0;

  const navigate = (direction: 'previous' | 'next') => {
    if (!profile || sleeping) return;
    const offset = direction === 'next' ? 1 : -1;
    setPage(profile.pages[(position + offset + profile.pages.length) % profile.pages.length].id);
  };
  const invoke = (binding: Binding | undefined) => {
    if (!profile || !binding || sleeping) return;
    switch (binding.kind) {
      case 'previous':
      case 'next':
        navigate(binding.kind);
        break;
      case 'home':
        setPage(profile.pages[0].id);
        break;
      case 'page':
        setPage(binding.target ?? '');
        break;
      case 'action':
        if (binding.target) execute(binding.target);
    }
  };

  return {
    position, sleeping, navigate,
    togglePower: () => setSleeping(value => !value),
    gesture: (key: Key, gesture: Gesture) => invoke(profile?.buttons?.[(key + '.' + gesture) as ButtonEvent]),
    press: (widget: Widget) => {
      if (widget.kind === 'action' || widget.kind === 'page') {
        invoke({ kind: widget.kind, target: widget.target });
      }
    },
  };
}
