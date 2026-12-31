'use client';

import { useEffect, useRef } from 'react';

import { useReducedMotion } from '@/hooks';

import { CatFigure } from './cat-figure';
import styles from './walking-cat.module.css';

type CatMode = 'walk' | 'turn' | 'sit' | 'stretch' | 'look';

interface CatEngine {
  x: number;
  startX: number;
  targetX: number;
  walkT: number;
  walkDur: number;
  facing: 1 | -1;
  pendingFacing: 1 | -1;
  turnT: number;
  flipScale: number;
  mode: CatMode;
  modeStart: number;
  modeDur: number;
  gaitAmp: number;
  phase: number;
  hopY: number;
  hopVel: number;
  squashY: number;
  squashVel: number;
  headDeg: number;
  eyeX: number;
  eyeY: number;
  sitBlend: number;
  stretchBlend: number;
  tailTipLag: number;
  tailTipVel: number;
  ringLag: number;
  ringVel: number;
  earFlickL: number;
  earFlickR: number;
  nextEarFlick: number;
  stalkCooldown: number;
  hovering: boolean;
  nextBlink: number;
  blinkUntil: number;
}

const STRIDE_PX = 54;
const WALK_SPEED_PX = 104;
const MAX_STEP_PX = 380;
const TURN_DURATION = 0.22;

const clamp = (v: number, lo: number, hi: number) => Math.max(lo, Math.min(hi, v));
const lerp = (a: number, b: number, k: number) => a + (b - a) * k;
const sineInOut = (t: number) => 0.5 - 0.5 * Math.cos(Math.PI * clamp(t, 0, 1));

// Prominent, fluid Gitorgasm hero cat: two-segment spring tail with commit-node ring, independent ear flicks, floor-curious stalking, displacement-locked gait, and offscreen sleep.
export function WalkingCat() {
  const reduced = useReducedMotion();
  const rootRef = useRef<HTMLDivElement>(null);
  const hopRef = useRef<HTMLDivElement>(null);
  const flipRef = useRef<HTMLDivElement>(null);
  const svgRef = useRef<SVGSVGElement>(null);
  const bodyRef = useRef<SVGGElement>(null);
  const headRef = useRef<SVGGElement>(null);
  const earLRef = useRef<SVGGElement>(null);
  const earRRef = useRef<SVGGElement>(null);
  const eyesRef = useRef<SVGGElement>(null);
  const pupilsRef = useRef<SVGGElement>(null);
  const tailBaseRef = useRef<SVGGElement>(null);
  const tailTipRef = useRef<SVGGElement>(null);
  const ringRef = useRef<SVGGElement>(null);
  const legNFRef = useRef<SVGGElement>(null);
  const legFFRef = useRef<SVGGElement>(null);
  const legNBRef = useRef<SVGGElement>(null);
  const legFBRef = useRef<SVGGElement>(null);
  const engineRef = useRef<CatEngine | null>(null);
  const pointerRef = useRef({ x: -1, y: -1, movedAt: 0 });

  useEffect(() => {
    const root = rootRef.current;
    if (!root) return;

    const readBounds = () => {
      const stage = root.parentElement;
      const stageWidth = stage?.clientWidth ?? window.innerWidth;
      const catWidth = root.offsetWidth || 136;
      const inset = window.matchMedia('(min-width: 640px)').matches ? 28 : 16;
      return {
        minX: inset,
        maxX: Math.max(inset + 60, stageWidth - catWidth - inset),
        catWidth,
      };
    };

    let cachedBounds = readBounds();

    const resetStaticPose = () => {
      cachedBounds = readBounds();
      root.style.transform = `translate3d(${cachedBounds.minX}px, 0px, 0px)`;
      if (hopRef.current) hopRef.current.style.transform = '';
      if (flipRef.current) flipRef.current.style.transform = 'scaleX(1)';
      if (svgRef.current) svgRef.current.style.transform = 'rotate(-14deg)';
      if (bodyRef.current) bodyRef.current.style.transform = '';
      if (headRef.current) headRef.current.style.transform = '';
      if (earLRef.current) earLRef.current.style.transform = '';
      if (earRRef.current) earRRef.current.style.transform = '';
      if (tailBaseRef.current) tailBaseRef.current.style.transform = '';
      if (tailTipRef.current) tailTipRef.current.style.transform = '';
      if (ringRef.current) ringRef.current.style.transform = '';
      if (legNFRef.current) legNFRef.current.style.transform = '';
      if (legFFRef.current) legFFRef.current.style.transform = '';
      if (legNBRef.current) legNBRef.current.style.transform = 'scaleY(0.3)';
      if (legFBRef.current) legFBRef.current.style.transform = 'scaleY(0.3)';
      if (eyesRef.current) eyesRef.current.style.transform = '';
      if (pupilsRef.current) pupilsRef.current.style.transform = '';
    };

    if (reduced) {
      resetStaticPose();
      window.addEventListener('resize', resetStaticPose, { passive: true });
      return () => window.removeEventListener('resize', resetStaticPose);
    }

    const pickDestination = (from: number) => {
      const { minX, maxX } = cachedBounds;
      const span = Math.max(60, maxX - minX);
      const maxJump = Math.min(MAX_STEP_PX, span * 0.65);
      const minJump = Math.min(120, maxJump * 0.55);
      const dir = from <= minX + 48 ? 1 : from >= maxX - 48 ? -1 : Math.random() < 0.5 ? 1 : -1;
      const dist = minJump + Math.random() * Math.max(20, maxJump - minJump);
      return clamp(from + dir * dist, minX, maxX);
    };

    const beginWalk = (state: CatEngine, now: number, dest?: number, speed = WALK_SPEED_PX) => {
      const target = clamp(dest ?? pickDestination(state.x), cachedBounds.minX, cachedBounds.maxX);
      const dist = Math.abs(target - state.x);
      if (dist < 12) return;
      const nextFacing: 1 | -1 = target >= state.x ? 1 : -1;
      state.startX = state.x;
      state.targetX = target;
      state.walkT = 0;
      state.walkDur = clamp(dist / speed, 0.75, 3.6);
      state.modeStart = now;
      if (nextFacing !== state.facing) {
        state.mode = 'turn';
        state.pendingFacing = nextFacing;
        state.turnT = 0;
        state.modeDur = TURN_DURATION * 1000;
      } else {
        state.mode = 'walk';
        state.modeDur = state.walkDur * 1000;
      }
    };

    const now = performance.now();
    const startX = clamp(
      Math.round(cachedBounds.minX + (cachedBounds.maxX - cachedBounds.minX) * 0.18),
      cachedBounds.minX,
      cachedBounds.maxX
    );
    const state: CatEngine = {
      x: startX,
      startX,
      targetX: startX,
      walkT: 0,
      walkDur: 2,
      facing: 1,
      pendingFacing: 1,
      turnT: 0,
      flipScale: 1,
      mode: 'walk',
      modeStart: now,
      modeDur: 2000,
      gaitAmp: 0,
      phase: 0,
      hopY: 0,
      hopVel: 0,
      squashY: 1,
      squashVel: 0,
      headDeg: 0,
      eyeX: 0,
      eyeY: 0,
      sitBlend: 0,
      stretchBlend: 0,
      tailTipLag: 0,
      tailTipVel: 0,
      ringLag: 0,
      ringVel: 0,
      earFlickL: 0,
      earFlickR: 0,
      nextEarFlick: now + 1800,
      stalkCooldown: 0,
      hovering: false,
      nextBlink: now + 2200,
      blinkUntil: 0,
    };
    beginWalk(state, now);
    engineRef.current = state;

    const onPointerMove = (event: PointerEvent) => {
      const t = performance.now();
      pointerRef.current = { x: event.clientX, y: event.clientY, movedAt: t };

      // Curious floor stalk: when the visitor brings the pointer near the hero floor, trot over and sit to watch it.
      const stageRect = root.parentElement?.getBoundingClientRect();
      if (
        !stageRect ||
        t < state.stalkCooldown ||
        state.mode === 'turn' ||
        event.clientY < stageRect.bottom - 190 ||
        event.clientY > stageRect.bottom
      ) {
        return;
      }
      const desiredX = clamp(
        event.clientX - stageRect.left - cachedBounds.catWidth * 0.72,
        cachedBounds.minX,
        cachedBounds.maxX
      );
      if (Math.abs(desiredX - state.x) > 95) {
        state.stalkCooldown = t + 3200;
        beginWalk(state, t, desiredX, WALK_SPEED_PX * 1.35);
      }
    };

    const onResize = () => {
      cachedBounds = readBounds();
      state.x = clamp(state.x, cachedBounds.minX, cachedBounds.maxX);
      state.startX = state.x;
      state.targetX = clamp(state.targetX, cachedBounds.minX, cachedBounds.maxX);
      state.walkT = 0;
      state.walkDur = clamp(Math.abs(state.targetX - state.x) / WALK_SPEED_PX, 0.7, 3.6);
    };

    window.addEventListener('pointermove', onPointerMove, { passive: true });
    window.addEventListener('resize', onResize, { passive: true });

    let rafId = 0;
    let visible = true;
    let lastTime = now;

    const tick = (t: number) => {
      if (!visible) {
        rafId = 0;
        return;
      }
      const dt = Math.min(0.05, (t - lastTime) / 1000);
      lastTime = t;
      const bounds = cachedBounds;
      const prevX = state.x;

      if (state.mode === 'turn') {
        state.turnT = Math.min(1, state.turnT + dt / TURN_DURATION);
        state.gaitAmp = lerp(state.gaitAmp, 0, 1 - Math.exp(-14 * dt));
        const squeeze = 0.36 + 0.64 * Math.abs(Math.cos(Math.PI * state.turnT));
        if (state.turnT >= 0.5) state.facing = state.pendingFacing;
        state.flipScale = state.facing * squeeze;
        if (state.turnT >= 1) {
          state.flipScale = state.facing;
          state.mode = 'walk';
          state.walkT = 0;
          state.modeStart = t;
          state.modeDur = state.walkDur * 1000;
        }
      } else if (state.mode === 'walk') {
        state.flipScale = state.facing;
        state.walkT = Math.min(1, state.walkT + dt / state.walkDur);
        state.x = clamp(
          lerp(state.startX, state.targetX, sineInOut(state.walkT)),
          bounds.minX,
          bounds.maxX
        );
        const stepDx = Math.abs(state.x - prevX);
        state.phase += (stepDx / STRIDE_PX) * Math.PI * 2;
        const ramp = Math.min(1, state.walkT * 5, (1 - state.walkT) * 5);
        state.gaitAmp = lerp(state.gaitAmp, Math.max(0, ramp), 1 - Math.exp(-14 * dt));
        if (state.walkT >= 1) {
          const roll = Math.random();
          state.mode = roll < 0.5 ? 'sit' : roll < 0.76 ? 'look' : 'stretch';
          state.modeStart = t;
          state.modeDur = state.mode === 'sit' ? 3200 + Math.random() * 2200 : 2200;
        }
      } else {
        state.flipScale = state.facing;
        state.gaitAmp = lerp(state.gaitAmp, 0, 1 - Math.exp(-12 * dt));
        if (t - state.modeStart >= state.modeDur) beginWalk(state, t);
      }

      const poseK = 1 - Math.exp(-7 * dt);
      state.sitBlend = lerp(state.sitBlend, state.mode === 'sit' ? 1 : 0, poseK);
      const stretching = state.mode === 'stretch' && t - state.modeStart < state.modeDur * 0.72;
      state.stretchBlend = lerp(state.stretchBlend, stretching ? 1 : 0, poseK);

      if (state.hopY < 0 || state.hopVel !== 0) {
        state.hopY += state.hopVel * dt;
        state.hopVel += 760 * dt;
        if (state.hopY >= 0) {
          state.hopY = 0;
          state.hopVel = 0;
          state.squashY = 0.84;
          state.squashVel = 2.6;
        }
      }
      const squashForce = (1 - state.squashY) * 130 - state.squashVel * 11;
      state.squashVel += squashForce * dt;
      state.squashY += state.squashVel * dt;

      // Secondary-motion spring lag on tail tip and floating Gitorgasm commit ring
      const baseTailDeg =
        Math.sin(t * 0.0038 + state.phase * 0.24) * (10 + state.gaitAmp * 7) +
        (state.hovering ? -10 : 0);
      const tipTarget = baseTailDeg * 1.25 - (state.x - prevX) * 2.2;
      state.tailTipVel += ((tipTarget - state.tailTipLag) * 68 - state.tailTipVel * 9) * dt;
      state.tailTipLag += state.tailTipVel * dt;

      const ringTarget = state.tailTipLag * 0.35 + Math.sin(t * 0.0052) * 2.2;
      state.ringVel += ((ringTarget - state.ringLag) * 52 - state.ringVel * 7) * dt;
      state.ringLag += state.ringVel * dt;

      // Occasional independent ear flicks for unmistakable life
      if (t >= state.nextEarFlick) {
        state.nextEarFlick = t + 2400 + Math.random() * 3600;
        if (Math.random() < 0.5) state.earFlickL = -16;
        else state.earFlickR = 16;
      }
      state.earFlickL = lerp(state.earFlickL, 0, 1 - Math.exp(-14 * dt));
      state.earFlickR = lerp(state.earFlickR, 0, 1 - Math.exp(-14 * dt));

      let targetHead = 0;
      let targetEyeX = 0;
      let targetEyeY = 0;
      if (state.mode === 'sit' && pointerRef.current.x >= 0) {
        const rect = root.getBoundingClientRect();
        const dx = (pointerRef.current.x - (rect.left + rect.width * 0.55)) * state.facing;
        const dy = pointerRef.current.y - (rect.top + rect.height * 0.35);
        const angle = (Math.atan2(dy, Math.max(Math.abs(dx), 48)) * 180) / Math.PI;
        targetHead = clamp(angle * 0.26, -15, 11);
        targetEyeX = clamp(dx / 160, -1.6, 1.6);
        targetEyeY = clamp(dy / 160, -1.2, 1.2);
      } else if (state.mode === 'look') {
        const p = (t - state.modeStart) / state.modeDur;
        targetHead = p < 0.45 ? -13 : p < 0.78 ? 10 : 0;
        targetEyeY = p < 0.45 ? -1 : p < 0.78 ? 1.1 : 0;
      } else if (state.hovering) {
        targetHead = -8;
      }
      state.headDeg = lerp(state.headDeg, targetHead, 1 - Math.exp(-9 * dt));
      state.eyeX = lerp(state.eyeX, targetEyeX, 1 - Math.exp(-11 * dt));
      state.eyeY = lerp(state.eyeY, targetEyeY, 1 - Math.exp(-11 * dt));

      if (t >= state.nextBlink) {
        state.blinkUntil = t + 125;
        state.nextBlink = t + 2600 + Math.random() * 3400;
      }
      const squint = t < state.blinkUntil || state.hovering || state.stretchBlend > 0.45;
      const purrX = state.hovering ? Math.sin(t * 0.068) * 0.75 : 0;

      const swing = Math.sin(state.phase) * 24 * state.gaitAmp;
      const liftA = -Math.max(0, Math.cos(state.phase)) * 3.2 * state.gaitAmp;
      const liftB = -Math.max(0, -Math.cos(state.phase)) * 3.2 * state.gaitAmp;
      const bob = -Math.abs(Math.cos(state.phase)) * 2.2 * state.gaitAmp;
      const breathe = 1 + Math.sin(t * 0.0024) * 0.022;

      const hindScaleY = 1 - state.sitBlend * 0.7;
      const foreStretch = -36 * state.stretchBlend;
      const svgTilt = -15 * state.sitBlend + 9 * state.stretchBlend;
      const stretchDropY = 3.8 * state.stretchBlend;

      root.style.transform = `translate3d(${state.x.toFixed(2)}px, 0px, 0px)`;
      if (hopRef.current) {
        hopRef.current.style.transform = `translate3d(${purrX.toFixed(2)}px, ${state.hopY.toFixed(2)}px, 0px)`;
      }
      if (flipRef.current) {
        flipRef.current.style.transform = `scaleX(${state.flipScale.toFixed(3)})`;
      }
      if (svgRef.current) {
        svgRef.current.style.transform = `translate3d(0px, ${(bob + stretchDropY).toFixed(2)}px, 0px) rotate(${svgTilt.toFixed(2)}deg) scaleY(${state.squashY.toFixed(3)})`;
      }
      if (bodyRef.current) bodyRef.current.style.transform = `scaleY(${breathe.toFixed(4)})`;
      if (headRef.current)
        headRef.current.style.transform = `rotate(${state.headDeg.toFixed(2)}deg)`;
      if (earLRef.current)
        earLRef.current.style.transform = `rotate(${state.earFlickL.toFixed(2)}deg)`;
      if (earRRef.current)
        earRRef.current.style.transform = `rotate(${state.earFlickR.toFixed(2)}deg)`;
      if (tailBaseRef.current) {
        tailBaseRef.current.style.transform = `rotate(${baseTailDeg.toFixed(2)}deg)`;
      }
      if (tailTipRef.current) {
        tailTipRef.current.style.transform = `rotate(${(state.tailTipLag * 0.45).toFixed(2)}deg)`;
      }
      if (ringRef.current) {
        ringRef.current.style.transform = `translate3d(0px, ${state.ringLag.toFixed(2)}px, 0px)`;
      }
      if (legNFRef.current) {
        legNFRef.current.style.transform = `translate3d(0px, ${liftA.toFixed(2)}px, 0px) rotate(${(swing + foreStretch).toFixed(2)}deg)`;
      }
      if (legFBRef.current) {
        legFBRef.current.style.transform = `translate3d(0px, ${liftA.toFixed(2)}px, 0px) rotate(${swing.toFixed(2)}deg) scaleY(${hindScaleY.toFixed(3)})`;
      }
      if (legFFRef.current) {
        legFFRef.current.style.transform = `translate3d(0px, ${liftB.toFixed(2)}px, 0px) rotate(${(-swing + foreStretch).toFixed(2)}deg)`;
      }
      if (legNBRef.current) {
        legNBRef.current.style.transform = `translate3d(0px, ${liftB.toFixed(2)}px, 0px) rotate(${(-swing).toFixed(2)}deg) scaleY(${hindScaleY.toFixed(3)})`;
      }
      if (eyesRef.current) eyesRef.current.style.transform = squint ? 'scaleY(0.16)' : 'scaleY(1)';
      if (pupilsRef.current) {
        pupilsRef.current.style.transform = `translate3d(${state.eyeX.toFixed(2)}px, ${state.eyeY.toFixed(2)}px, 0px)`;
      }

      rafId = window.requestAnimationFrame(tick);
    };

    const stage = root.parentElement;
    const observer =
      stage && typeof IntersectionObserver !== 'undefined'
        ? new IntersectionObserver(
            entries => {
              const inView = Boolean(entries[0]?.isIntersecting);
              if (inView === visible) return;
              visible = inView;
              if (visible && !rafId) {
                lastTime = performance.now();
                rafId = window.requestAnimationFrame(tick);
              } else if (!visible && rafId) {
                window.cancelAnimationFrame(rafId);
                rafId = 0;
              }
            },
            { threshold: 0 }
          )
        : null;
    if (stage && observer) observer.observe(stage);

    rafId = window.requestAnimationFrame(tick);
    return () => {
      observer?.disconnect();
      if (rafId) window.cancelAnimationFrame(rafId);
      window.removeEventListener('pointermove', onPointerMove);
      window.removeEventListener('resize', onResize);
    };
  }, [reduced]);

  function handleClick() {
    const state = engineRef.current;
    const root = rootRef.current;
    if (!state || !root || reduced) return;
    const stage = root.parentElement;
    const stageWidth = stage?.clientWidth ?? window.innerWidth;
    const catWidth = root.offsetWidth || 136;
    const inset = window.matchMedia('(min-width: 640px)').matches ? 28 : 16;
    const maxX = Math.max(inset + 60, stageWidth - catWidth - inset);

    if (state.hopY === 0) {
      state.hopVel = -265;
      state.squashY = 1.12;
      state.squashVel = 0;
      state.earFlickL = -18;
      state.earFlickR = 18;
    }
    state.startX = state.x;
    state.targetX = clamp(state.x + state.facing * 170, inset, maxX);
    state.walkT = 0;
    state.walkDur = clamp(Math.abs(state.targetX - state.x) / (WALK_SPEED_PX * 1.25), 0.75, 1.8);
    state.mode = 'walk';
    state.modeStart = performance.now();
    state.modeDur = state.walkDur * 1000;
  }

  const figure = (
    <CatFigure
      svgRef={svgRef}
      bodyRef={bodyRef}
      headRef={headRef}
      earLRef={earLRef}
      earRRef={earRRef}
      eyesRef={eyesRef}
      pupilsRef={pupilsRef}
      tailBaseRef={tailBaseRef}
      tailTipRef={tailTipRef}
      ringRef={ringRef}
      legNFRef={legNFRef}
      legFFRef={legFFRef}
      legNBRef={legNBRef}
      legFBRef={legFBRef}
    />
  );

  if (reduced) {
    return (
      <div ref={rootRef} aria-hidden="true" className={styles.petRoot}>
        <div ref={hopRef} className={styles.petHop}>
          <div ref={flipRef} className={styles.petFlip}>
            {figure}
          </div>
        </div>
      </div>
    );
  }

  return (
    <div ref={rootRef} className={styles.petRoot}>
      <button
        type="button"
        onClick={handleClick}
        onPointerEnter={() => {
          if (engineRef.current) engineRef.current.hovering = true;
        }}
        onPointerLeave={() => {
          if (engineRef.current) engineRef.current.hovering = false;
        }}
        aria-label="Hop the Gitorgasm cat companion"
        className={styles.petButton}
      >
        <div ref={hopRef} className={styles.petHop}>
          <div ref={flipRef} className={styles.petFlip}>
            {figure}
          </div>
        </div>
      </button>
    </div>
  );
}
