export type MascotPose =
  'idle' | 'wave' | 'sleep' | 'search' | 'confused' | 'shrug' | 'play' | 'celebrate' | 'fallen';

export type MascotFace = 'open' | 'happy' | 'closed' | 'wide' | 'worried';

export type MascotProp = 'none' | 'zzz' | 'magnifier' | 'question' | 'ball' | 'ring-away';

interface PoseSpec {
  face: MascotFace;
  armLeft: number;
  armRight: number;
  head: number;
  prop: MascotProp;
  figure?: string;
  animation: string | null;
}

// Angles are degrees around each pivot; the CSS module owns every keyframed part.
export const POSES: Record<MascotPose, PoseSpec> = {
  idle: { face: 'open', armLeft: 0, armRight: 0, head: 0, prop: 'none', animation: 'idle' },
  wave: { face: 'open', armLeft: 0, armRight: 0, head: 0, prop: 'none', animation: 'wave' },
  sleep: { face: 'closed', armLeft: 0, armRight: 0, head: 8, prop: 'zzz', animation: 'sleep' },
  search: {
    face: 'wide',
    armLeft: 115,
    armRight: 0,
    head: 0,
    prop: 'magnifier',
    animation: 'search',
  },
  confused: {
    face: 'worried',
    armLeft: 0,
    armRight: 0,
    head: 10,
    prop: 'question',
    animation: 'confused',
  },
  shrug: { face: 'worried', armLeft: 60, armRight: -60, head: 0, prop: 'none', animation: null },
  play: { face: 'wide', armLeft: 0, armRight: 0, head: 0, prop: 'ball', animation: 'play' },
  celebrate: {
    face: 'happy',
    armLeft: 150,
    armRight: -150,
    head: 0,
    prop: 'none',
    animation: 'celebrate',
  },
  fallen: {
    face: 'closed',
    armLeft: 20,
    armRight: -20,
    head: 0,
    prop: 'ring-away',
    figure: 'rotate(-80 76 150) translate(0 -8)',
    animation: null,
  },
};
