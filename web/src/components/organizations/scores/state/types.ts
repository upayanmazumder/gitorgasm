import type { ScoreQuery } from '../data';
import type { useScoreControls } from './use-score-controls';

export type Draft = { query: ScoreQuery } | { error: string };

export type ScoreControls = ReturnType<typeof useScoreControls>;
