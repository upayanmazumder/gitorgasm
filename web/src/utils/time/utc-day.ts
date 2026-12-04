const DAY = /^(\d{4})-(\d{2})-(\d{2})$/;

// Server day buckets are UTC; formatting them in UTC keeps the calendar date intact.
const utcDayFormat = new Intl.DateTimeFormat('en-US', {
  timeZone: 'UTC',
  weekday: 'short',
  month: 'short',
  day: 'numeric',
  year: 'numeric',
});

export function parseUtcDay(day: string): Date | null {
  const match = DAY.exec(day);
  if (!match) return null;
  const date = new Date(Date.UTC(Number(match[1]), Number(match[2]) - 1, Number(match[3])));
  return Number.isNaN(date.getTime()) ? null : date;
}

export function formatUtcDay(day: string): string {
  const date = parseUtcDay(day);
  return date ? utcDayFormat.format(date) : day;
}
