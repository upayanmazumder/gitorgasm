'use client';

import type { ReactNode } from 'react';
import { useEffect } from 'react';

import { useReducedMotion } from '@/hooks';

interface Props {
  children: ReactNode;
}

// Conditionally loads Lenis only on desktop fine-pointer devices; mobile and reduced-motion visitors pay zero JS bytes.
export function LandingScroll({ children }: Props) {
  const reduced = useReducedMotion();

  useEffect(() => {
    if (reduced) return;
    const finePointer = window.matchMedia('(hover: hover) and (pointer: fine)');
    if (!finePointer.matches) return;

    let frame = 0;
    let cancelled = false;
    let destroy: (() => void) | undefined;

    void import('lenis').then(({ default: Lenis }) => {
      if (cancelled) return;
      const lenis = new Lenis({
        lerp: 0.14,
        wheelMultiplier: 0.95,
        smoothWheel: true,
        anchors: true,
      });
      const raf = (time: number) => {
        lenis.raf(time);
        frame = window.requestAnimationFrame(raf);
      };
      frame = window.requestAnimationFrame(raf);
      destroy = () => {
        window.cancelAnimationFrame(frame);
        lenis.destroy();
      };
    });

    return () => {
      cancelled = true;
      destroy?.();
    };
  }, [reduced]);

  return <>{children}</>;
}
