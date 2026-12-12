import { cn } from '@/lib/utils';

import styles from './mascot.module.css';
import { MascotBody, MascotTail } from './parts/body';
import { MascotHead } from './parts/head';
import { MascotLimb } from './parts/limb';
import { MascotPivot } from './parts/pivot';
import { Ball, Magnifier, QuestionMark, RingAway, Zzz } from './parts/props';
import { POSES } from './poses';
import type { MascotPose } from './types';

interface Props {
  pose: MascotPose;
  size?: number;
  playing?: boolean;
  className?: string;
}

// Drawn bottom to top; the left arm comes last so it passes in front of the face.
export function MascotFigure({ pose, size = 192, playing = true, className }: Props) {
  const spec = POSES[pose];

  return (
    <svg
      className={cn(styles.figure, spec.animation && styles[spec.animation], className)}
      viewBox="-16 0 192 160"
      width={size}
      height={(size * 160) / 192}
      aria-hidden="true"
      focusable="false"
      data-pose={pose}
      data-playing={playing}
    >
      <g data-part="figure" transform={spec.figure}>
        <MascotTail />
        <MascotBody />
        <MascotPivot part="arm-right" x={100} y={100} angle={spec.armRight}>
          <MascotLimb line="M100 100 L92 142" pawX={92} />
        </MascotPivot>
        <MascotPivot part="head" x={76} y={96} angle={spec.head}>
          <MascotHead face={spec.face} />
        </MascotPivot>
        <MascotPivot part="arm-left" x={52} y={100} angle={spec.armLeft}>
          <MascotLimb line="M52 100 L60 142" pawX={60} />
          {spec.prop === 'magnifier' && <Magnifier />}
        </MascotPivot>
        {spec.prop === 'zzz' && <Zzz />}
        {spec.prop === 'question' && <QuestionMark />}
        {spec.prop === 'ball' && <Ball />}
      </g>
      {spec.prop === 'ring-away' && <RingAway />}
    </svg>
  );
}
