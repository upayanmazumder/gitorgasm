import { ImageResponse } from 'next/og';

import { SITE_URL } from '@/lib/site';

export const alt = 'Gitorgasm — Commit count lies, but Gitorgasm doesn’t.';
export const size = { width: 1200, height: 630 };
export const contentType = 'image/png';

const HOST = new URL(SITE_URL).host;

export default function OpenGraphImage() {
  return new ImageResponse(
    <div
      style={{
        width: '100%',
        height: '100%',
        display: 'flex',
        flexDirection: 'column',
        justifyContent: 'space-between',
        padding: '64px 72px',
        backgroundColor: '#090909',
        color: '#f6bc25',
        fontFamily: 'system-ui, sans-serif',
      }}
    >
      <div style={{ display: 'flex', fontSize: 30, fontWeight: 600, color: '#fff4d6' }}>
        Commit count lies
      </div>

      <div
        style={{
          display: 'flex',
          flexDirection: 'column',
          fontSize: 118,
          fontWeight: 800,
          lineHeight: 0.94,
          letterSpacing: '-0.025em',
        }}
      >
        <span>but Gitorgasm</span>
        <span>doesn’t.</span>
      </div>

      <div
        style={{
          display: 'flex',
          justifyContent: 'space-between',
          alignItems: 'center',
          fontSize: 24,
          color: '#c8be9d',
        }}
      >
        <span>Transparent GitHub activity scoring for contributors, repos, and teams.</span>
        <span style={{ color: '#f6bc25', fontWeight: 700 }}>{HOST}</span>
      </div>
    </div>,
    size
  );
}
