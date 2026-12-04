import type { ReactNode } from 'react';

interface Props {
  part: 'arm-left' | 'arm-right' | 'head';
  x: number;
  y: number;
  angle?: number;
  children: ReactNode;
}

// The animated group sits between two translates, so its default origin is the pivot in any viewBox.
export function MascotPivot({ part, x, y, angle = 0, children }: Props) {
  return (
    <g transform={`translate(${x} ${y})`}>
      <g data-part={part} transform={angle ? `rotate(${angle})` : undefined}>
        <g transform={`translate(${-x} ${-y})`}>{children}</g>
      </g>
    </g>
  );
}
