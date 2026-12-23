'use client';

import type { ReactNode } from 'react';
import { useEffect, useState } from 'react';
import { ReactLenis } from 'lenis/react';

import { useReducedMotion } from '@/hooks';

interface Props {
  children: ReactNode;
}

// Smooth inertial scroll on desktop fine-pointer devices only; keeps native touch momentum and respects reduced motion.
export function LandingScroll({ children }: Props) {
  const reduced = useReducedMotion();
  const [enableLenis, setEnableLenis] = useState(false);

  useEffect(() => {
    const finePointer = window.matchMedia('(hover: hover) and (pointer: fine)');
    const sync = () => setEnableLenis(!reduced && finePointer.matches);
    sync();
    finePointer.addEventListener('change', sync);
    return () => finePointer.removeEventListener('change', sync);
  }, [reduced]);

  if (!enableLenis) return <>{children}</>;

  return (
    <ReactLenis
      root
      options={{
        lerp: 0.14,
        wheelMultiplier: 0.95,
        smoothWheel: true,
        anchors: true,
      }}
    >
      {children}
    </ReactLenis>
  );
}
