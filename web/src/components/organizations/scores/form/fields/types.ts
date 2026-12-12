import type { DateRange } from 'react-day-picker';

import type { LocalTime } from '@/utils/time';

import type { ScoreFormValues } from '../types';

export interface RangeValue {
  range: DateRange | undefined;
  startTime: LocalTime;
  endTime: LocalTime;
}

export interface FormFieldsProps {
  form: ScoreFormValues;
  set: <K extends keyof ScoreFormValues>(key: K, value: ScoreFormValues[K]) => void;
}
