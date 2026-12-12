import type { MascotFace } from '../types';
import { INK, PAPER } from './colors';

const HAPPY = 'M54 63 Q60.5 55 67 63 M85 63 Q91.5 55 98 63';
const CLOSED = 'M54 61 Q60.5 66 67 61 M85 61 Q91.5 66 98 61';

function OpenEyes() {
  return (
    <g data-part="eyes-open" fill={INK}>
      <rect x="56" y="54" width="9" height="14" rx="4.5" />
      <rect x="87" y="54" width="9" height="14" rx="4.5" />
    </g>
  );
}

function Arcs({ d, part, hidden = false }: { d: string; part: string; hidden?: boolean }) {
  return (
    <path
      data-part={part}
      d={d}
      fill="none"
      stroke={INK}
      strokeWidth="4.5"
      opacity={hidden ? 0 : undefined}
    />
  );
}

// "open" keeps a hidden happy layer so the wave can swap eyes without remounting.
export function MascotFaceEyes({ face }: { face: MascotFace }) {
  if (face === 'happy') return <Arcs d={HAPPY} part="eyes-happy" />;
  if (face === 'closed') return <Arcs d={CLOSED} part="eyes-closed" />;
  if (face === 'wide') {
    return (
      <g data-part="eyes-wide">
        <circle cx="60.5" cy="61" r="6" fill={INK} />
        <circle cx="91.5" cy="61" r="6" fill={INK} />
        <circle cx="62.5" cy="59" r="2" fill={PAPER} />
        <circle cx="93.5" cy="59" r="2" fill={PAPER} />
      </g>
    );
  }
  if (face === 'worried') {
    return (
      <>
        <OpenEyes />
        <path d="M54 48 L66 51 M98 48 L86 51" fill="none" stroke={INK} strokeWidth="3" />
      </>
    );
  }
  return (
    <>
      <OpenEyes />
      <Arcs d={HAPPY} part="eyes-happy" hidden />
    </>
  );
}
