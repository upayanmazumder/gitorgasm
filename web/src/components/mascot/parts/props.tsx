import { CommitRing } from './body';
import { INK, PAPER } from './colors';

const Z_ORIGINS = [
  [122, 28],
  [134, 16],
  [146, 4],
] as const;

export function Zzz() {
  return (
    <g fill="none" stroke={INK} strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round">
      {Z_ORIGINS.map(([x, y], index) => (
        <polyline
          key={x}
          data-part={`z${index + 1}`}
          points={`${x},${y} ${x + 8},${y} ${x},${y + 8} ${x + 8},${y + 8}`}
        />
      ))}
    </g>
  );
}

export function Magnifier() {
  return (
    <g strokeLinecap="round">
      <circle cx="60" cy="142" r="11" fill={PAPER} fillOpacity="0.6" stroke={INK} strokeWidth="3" />
      <path d="M68 150 L76 158" stroke={INK} strokeWidth="4" />
    </g>
  );
}

export function QuestionMark() {
  return (
    <g data-part="question" strokeLinecap="round" strokeLinejoin="round">
      <path
        d="M132 26 q0 -10 9 -10 q9 0 9 8 q0 6 -7 9 v5"
        fill="none"
        stroke={INK}
        strokeWidth="3.5"
      />
      <circle cx="143" cy="46" r="2" fill={INK} />
    </g>
  );
}

export function Ball() {
  return (
    <g data-part="ball">
      <CommitRing cx={24} cy={146} />
    </g>
  );
}

export function RingAway() {
  return <CommitRing cx={160} cy={150} />;
}
