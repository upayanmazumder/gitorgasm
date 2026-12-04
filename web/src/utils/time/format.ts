import { differenceInCalendarDays } from 'date-fns';

// Formatters are built per call: a cached instance keeps the zone it was created in.
function fmt(date: Date, options: Intl.DateTimeFormatOptions): string {
  return new Intl.DateTimeFormat('en-US', { hour12: true, ...options }).format(date);
}

export function formatTime(d: Date): string {
  return fmt(d, { hour: 'numeric', minute: '2-digit' });
}

export function formatDate(d: Date, now: Date = new Date()): string {
  const sameYear = d.getFullYear() === now.getFullYear();
  return fmt(d, { month: 'short', day: 'numeric', ...(sameYear ? {} : { year: 'numeric' }) });
}

export function formatDateTime(d: Date, now: Date = new Date()): string {
  return `${formatDate(d, now)}, ${formatTime(d)}`;
}

export function formatExact(d: Date): string {
  return fmt(d, {
    weekday: 'short',
    month: 'short',
    day: 'numeric',
    year: 'numeric',
    hour: 'numeric',
    minute: '2-digit',
    second: '2-digit',
    timeZoneName: 'shortOffset',
  });
}

const MINUTE = 60_000;

export function formatRelative(d: Date, now: Date = new Date()): string {
  const diff = now.getTime() - d.getTime();
  const future = diff < 0;
  const abs = Math.abs(diff);
  if (abs < 45_000) return future ? 'in a moment' : 'just now';
  if (abs < 60 * MINUTE) {
    const minutes = Math.max(1, Math.round(abs / MINUTE));
    return future ? `in ${minutes} min` : `${minutes} min ago`;
  }
  const days = differenceInCalendarDays(d, now);
  if (days === 0) return `Today, ${formatTime(d)}`;
  if (days === -1) return `Yesterday, ${formatTime(d)}`;
  if (days === 1) return `Tomorrow, ${formatTime(d)}`;
  if (days < 0 && days > -7) return `${fmt(d, { weekday: 'short' })}, ${formatTime(d)}`;
  return formatDateTime(d, now);
}

export function localZoneLabel(): string {
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const offset = new Intl.DateTimeFormat('en-US', { timeZoneName: 'shortOffset' })
    .formatToParts(new Date())
    .find(part => part.type === 'timeZoneName')?.value;
  return offset ? `${zone} (${offset})` : zone;
}

export function formatInstantRange(from: Date, toExclusive: Date, now: Date = new Date()): string {
  const last = new Date(toExclusive.getTime() - 1);
  const sameYear = from.getFullYear() === last.getFullYear();
  const end = fmt(last, { month: 'short', day: 'numeric', year: 'numeric' });
  if (differenceInCalendarDays(last, from) <= 0) {
    return last.getFullYear() === now.getFullYear() ? formatDate(last, now) : end;
  }
  const start = fmt(from, {
    month: 'short',
    day: 'numeric',
    ...(sameYear ? {} : { year: 'numeric' }),
  });
  return `${start} – ${end}`;
}
