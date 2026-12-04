import { addDays, startOfDay } from 'date-fns';

export interface LocalTime {
  hour12: number;
  minute: number;
  meridiem: 'AM' | 'PM';
}

export function toLocalTime(d: Date): LocalTime {
  const hours = d.getHours();
  return {
    hour12: hours % 12 === 0 ? 12 : hours % 12,
    minute: d.getMinutes(),
    meridiem: hours < 12 ? 'AM' : 'PM',
  };
}

function to24(time: LocalTime): number {
  const base = time.hour12 % 12;
  return time.meridiem === 'PM' ? base + 12 : base;
}

export function combineLocal(day: Date, time: LocalTime): Date {
  return new Date(day.getFullYear(), day.getMonth(), day.getDate(), to24(time), time.minute);
}

export function startOfLocalDay(d: Date): Date {
  return startOfDay(d);
}

export function nextLocalDay(d: Date): Date {
  return addDays(startOfDay(d), 1);
}

export function isLocalMidnight(d: Date): boolean {
  return (
    d.getHours() === 0 && d.getMinutes() === 0 && d.getSeconds() === 0 && d.getMilliseconds() === 0
  );
}
