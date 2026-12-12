import { MascotFigure } from './mascot-figure';
import type { MascotPose } from './types';

interface Props {
  pose: MascotPose;
  size?: number;
  playing?: boolean;
}

export function MascotScene({ pose, size = 120, playing = true }: Props) {
  return (
    <div
      aria-hidden="true"
      className="flex shrink-0 items-center justify-center"
      style={{ width: size, height: size }}
    >
      <MascotFigure pose={pose} size={size} playing={playing} />
    </div>
  );
}
