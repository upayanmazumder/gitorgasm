import type { RefObject } from 'react';

import styles from './walking-cat.module.css';

export interface CatSvgRefs {
  svgRef: RefObject<SVGSVGElement | null>;
  bodyRef: RefObject<SVGGElement | null>;
  headRef: RefObject<SVGGElement | null>;
  earLRef: RefObject<SVGGElement | null>;
  earRRef: RefObject<SVGGElement | null>;
  eyesRef: RefObject<SVGGElement | null>;
  pupilsRef: RefObject<SVGGElement | null>;
  tailBaseRef: RefObject<SVGGElement | null>;
  tailTipRef: RefObject<SVGGElement | null>;
  ringRef: RefObject<SVGGElement | null>;
  legNFRef: RefObject<SVGGElement | null>;
  legFFRef: RefObject<SVGGElement | null>;
  legNBRef: RefObject<SVGGElement | null>;
  legFBRef: RefObject<SVGGElement | null>;
  coat?: 'marigold' | 'ivory';
}

const HIND_LEG =
  'M-7.5 -5C-9.5 7-6.5 15-4.2 22c1.4 3.6.4 6.2 2.4 8H5.4c2 0 2.2-2.4.7-4C4.2 19 6.2 9 7.5 -5Z';
const FORE_LEG =
  'M-4.8 -4C-4.8 8-4 18-4 24c0 3.4 1 6 3.5 6H4.8c2 0 2.2-2.4.7-3.8C4.2 20 4.8 9 4.8 -4Z';

// Original Gitorgasm editorial cat supporting marigold and ivory tuxedo coats, independent flicking ears, two-segment whip tail, and signature tail-tip commit ring.
export function CatFigure({
  svgRef,
  bodyRef,
  headRef,
  earLRef,
  earRRef,
  eyesRef,
  pupilsRef,
  tailBaseRef,
  tailTipRef,
  ringRef,
  legNFRef,
  legFFRef,
  legNBRef,
  legFBRef,
  coat = 'marigold',
}: CatSvgRefs) {
  const fur = coat === 'ivory' ? '#fff4d6' : 'var(--mascot-fur)';
  const shade = coat === 'ivory' ? '#d8cca6' : 'var(--mascot-shade)';
  const ruff = coat === 'ivory' ? '#f6bc25' : '#fff4d6';
  const ringStroke = '#f6bc25';

  return (
    <svg ref={svgRef} viewBox="0 0 156 96" className={styles.petSvg} aria-hidden="true">
      <g ref={tailBaseRef} className={styles.tailBasePivot}>
        <path
          d="M42 56C25 54 16 44 17 31"
          fill="none"
          stroke={fur}
          strokeWidth="7.5"
          strokeLinecap="round"
        />
        <g ref={tailTipRef} className={styles.tailTipPivot}>
          <path
            d="M17 31C18 22 22 16 28 15"
            fill="none"
            stroke={fur}
            strokeWidth="6.5"
            strokeLinecap="round"
          />
          <g ref={ringRef} className={styles.ringPivot}>
            <circle cx="34" cy="11" r="5.2" fill="#090909" stroke={ringStroke} strokeWidth="2.8" />
          </g>
        </g>
      </g>

      <g transform="translate(57 63)">
        <g ref={legFBRef} className={styles.legPivot}>
          <path d={HIND_LEG} fill={shade} />
          <path
            d="M-2.2 25.5H5.8C6.6 27.6 6.2 30 4.6 30H-1.8C-2.8 29-2.8 27-2.2 25.5Z"
            fill="#181814"
          />
        </g>
      </g>
      <g transform="translate(99 63)">
        <g ref={legFFRef} className={styles.legPivot}>
          <path d={FORE_LEG} fill={shade} />
          <path
            d="M-2.2 25.5H5.2C6 27.6 5.6 30 4 30H-1.2C-2.4 29-2.6 27-2.2 25.5Z"
            fill="#181814"
          />
        </g>
      </g>

      <g ref={bodyRef} className={styles.bodyPivot}>
        <path
          d="M41 62c-6-15 6-26 29-26 17 0 29 1.5 38 6.5 3-7.5 8.5-11.5 14.5-9.5l-5 19c-3 3.2-4 6.2-5 9.2-5.5 3.2-11.5 5.2-19 5.2H55c-7 0-12-2-14-4.4Z"
          fill={fur}
        />
        <path d="M95 45c7 2 13 6 15 13-3.5 4-9 6.2-16 6.2 3.2-5 3.8-12 1-19.2Z" fill={ruff} />
        <path
          d="M65 36.2c3.2 0 6 .5 8.6 1.2l-2.6 7.4c-2.6-.6-5.2-.8-7.8-.6Z"
          fill="#181814"
          opacity="0.22"
        />
      </g>

      <g transform="translate(49 63)">
        <g ref={legNBRef} className={styles.legPivot}>
          <path d={HIND_LEG} fill={fur} />
          <path
            d="M-2.2 25.5H5.8C6.6 27.6 6.2 30 4.6 30H-1.8C-2.8 29-2.8 27-2.2 25.5Z"
            fill="#181814"
          />
        </g>
      </g>
      <g transform="translate(107 63)">
        <g ref={legNFRef} className={styles.legPivot}>
          <path d={FORE_LEG} fill={fur} />
          <path
            d="M-2.2 25.5H5.2C6 27.6 5.6 30 4 30H-1.2C-2.4 29-2.6 27-2.2 25.5Z"
            fill="#181814"
          />
        </g>
      </g>

      <g ref={headRef} className={styles.headPivot}>
        <g ref={earLRef} className={styles.earLPivot}>
          <path d="M108 28 L111 9 L122 20 Z" fill={fur} />
          <path d="M111 9 L115.4 13.4 L110.2 15.6 Z" fill="#181814" />
          <path d="M112 24 L113.4 15.8 L118.4 21 Z" fill={ruff} opacity="0.55" />
        </g>
        <g ref={earRRef} className={styles.earRPivot}>
          <path d="M124 20 L136 8.5 L136 27 Z" fill={fur} />
          <path d="M136 8.5 L136 15.2 L131.4 13 Z" fill="#181814" />
          <path d="M127 21 L133 15 L133 24 Z" fill={ruff} opacity="0.55" />
        </g>

        <ellipse cx="123" cy="34" rx="17.5" ry="15.8" fill={fur} />
        <ellipse cx="131" cy="40" rx="8.5" ry="6.2" fill={ruff} />

        <g ref={eyesRef} className={styles.eyesPivot}>
          <g ref={pupilsRef}>
            <ellipse cx="126.5" cy="33" rx="2.8" ry="3.5" fill="#090909" />
            <ellipse cx="135.5" cy="33" rx="2.3" ry="3.2" fill="#090909" />
            <circle cx="127.4" cy="31.7" r="1" fill="#ffffff" />
            <circle cx="136.3" cy="31.7" r="0.85" fill="#ffffff" />
          </g>
        </g>

        <path d="M130.2 38.6h3.4l-1.7 1.9Z" fill="#090909" />
        <path
          d="M129.3 41.6c.9 1.2 2.1.8 2.6-.5.5 1.3 1.7 1.7 2.6.5"
          fill="none"
          stroke="#090909"
          strokeWidth="1.25"
          strokeLinecap="round"
        />
        <path
          d="M138.5 38.5l10-1.8M138.5 41.8l10 .9M118.5 39.2l-9-1.3M118.5 42.2l-9 .8"
          stroke="#090909"
          strokeWidth="1.15"
          strokeLinecap="round"
          opacity="0.58"
        />
      </g>
    </svg>
  );
}
