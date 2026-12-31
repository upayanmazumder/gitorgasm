'use client';

import { useState } from 'react';

import styles from './footer.module.css';

// Quiet third editorial cat curled asleep on top of the giant footer wordmark; clicking gives its ear a brief wakeful twitch.
export function SleepingCat() {
  const [twitched, setTwitched] = useState(false);

  function handlePoke() {
    setTwitched(true);
    window.setTimeout(() => setTwitched(false), 600);
  }

  return (
    <button
      type="button"
      onClick={handlePoke}
      data-twitched={twitched || undefined}
      aria-label="Napping Gitorgasm cat perched on the wordmark"
      className={styles.napCatBtn}
    >
      <span aria-hidden="true" className={styles.napZzz}>
        <span className={styles.napZ1}>z</span>
        <span className={styles.napZ2}>z</span>
      </span>
      <svg viewBox="0 0 144 66" className={styles.napSvg} aria-hidden="true">
        {/* Curled tail wrapped around the body with Gitorgasm's signature commit ring resting beside its paws */}
        <path
          d="M28 52C14 52 10 38 19 30c7-6 18-4 24 2"
          fill="none"
          stroke="#f6bc25"
          strokeWidth="7"
          strokeLinecap="round"
        />
        <circle cx="16" cy="24" r="4.5" fill="#090909" stroke="#f6bc25" strokeWidth="2.6" />

        {/* Curled breathing torso */}
        <g className={styles.napBody}>
          <path
            d="M26 56c-4-22 14-36 42-36 22 0 38 9 43 23 3 8-2 13-11 13H36c-6 0-9-3-10 0Z"
            fill="#f6bc25"
          />
          <path d="M58 21c6 0 12 1 16 3l-4 10c-5-1.5-10-2-15-1.5Z" fill="#181814" opacity="0.2" />
          <path d="M90 42c6 2 11 6 12 12-5 2-11 2-17 1 3-4 4-8 5-13Z" fill="#fff4d6" />
        </g>

        {/* Tucked head resting peacefully on front paws */}
        <g className={styles.napHead}>
          <g className={styles.napEar}>
            <path d="M95 30 L98 15 L108 24 Z" fill="#f6bc25" />
            <path d="M98 15 L102 19 L97.5 21 Z" fill="#181814" />
          </g>
          <path d="M110 24 L120 15 L120 30 Z" fill="#f6bc25" />
          <path d="M120 15 L120 21 L115.5 19 Z" fill="#181814" />

          <ellipse cx="109" cy="39" rx="16.5" ry="14" fill="#f6bc25" />
          <ellipse cx="116" cy="44" rx="7.5" ry="5" fill="#fff4d6" />

          {/* Closed peaceful sleeping eye arcs */}
          <path
            d="M106 39c1.8 2.2 4.6 2.2 6.4 0M116.5 39c1.5 2 4 2 5.5 0"
            fill="none"
            stroke="#090909"
            strokeWidth="1.8"
            strokeLinecap="round"
          />
          <path d="M113 43.2h3l-1.5 1.7Z" fill="#090909" />
        </g>

        {/* Tucked dark front paw */}
        <ellipse cx="103" cy="54" rx="9" ry="4.5" fill="#181814" />
      </svg>
    </button>
  );
}
