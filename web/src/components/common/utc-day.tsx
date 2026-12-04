import { formatUtcDay } from '@/utils/time';

export function UtcDay({ day }: { day: string }) {
  return <time dateTime={day}>{formatUtcDay(day)}</time>;
}
