'use client';

import { useEffect, useRef, useState } from 'react';

import { MascotFigure } from './mascot-figure';
import { useReducedMotionPreference } from './use-reduced-motion-preference';

const WAVE_MS = 1600;

export function BrandCat({ collapsed }: { collapsed: boolean }) {
  const reduced = useReducedMotionPreference();
  const [run, setRun] = useState(0);
  const [waving, setWaving] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const size = collapsed ? 28 : 40;

  useEffect(() => () => clearTimeout(timer.current ?? undefined), []);

  if (reduced) {
    return (
      <span aria-hidden="true" className="inline-flex shrink-0">
        <MascotFigure pose="idle" size={size} />
      </span>
    );
  }

  const wave = (restart: boolean) => {
    if (waving && !restart) return;
    setWaving(true);
    // A new key remounts the SVG, which restarts the CSS animation from 0%.
    setRun(count => count + 1);
    clearTimeout(timer.current ?? undefined);
    timer.current = setTimeout(() => setWaving(false), WAVE_MS);
  };

  return (
    <button
      type="button"
      aria-label="Wave at the cat"
      className="inline-flex shrink-0 cursor-pointer rounded-md"
      onPointerEnter={() => wave(false)}
      onClick={() => wave(true)}
    >
      <MascotFigure key={run} pose={waving ? 'wave' : 'idle'} playing={waving} size={size} />
    </button>
  );
}
