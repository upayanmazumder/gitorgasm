import type { ResultStatus, TargetResult } from '../data';

export interface ResultGroup {
  status: ResultStatus;
  label: string;
  results: TargetResult[];
}
