'use client';

import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { useNow } from '@/hooks/use-now';
import { cn } from '@/lib/utils';
import {
  formatDate,
  formatDateTime,
  formatExact,
  formatRelative,
  formatTime,
  parseInstant,
  toServerInstant,
} from '@/utils/time';

const TICK_SLACK_MS = 30_000;

type Mode = 'relative' | 'datetime' | 'date' | 'time';

interface Props {
  value: string | null | undefined;
  mode?: Mode;
  className?: string;
  fallback?: string;
}

function text(date: Date, mode: Mode, now: Date) {
  if (mode === 'datetime') return formatDateTime(date, now);
  if (mode === 'date') return formatDate(date, now);
  if (mode === 'time') return formatTime(date);
  return formatRelative(date, now);
}

export function Timestamp({ value, mode = 'relative', className, fallback = 'Never' }: Props) {
  const ticked = useNow();
  const date = parseInstant(value);
  if (!date) return <span className={className}>{fallback}</span>;
  // The shared clock ticks every 30 s, so a fresh instant can sit just past it; that is "now", not the future.
  const now =
    ticked && date > ticked && date.getTime() - ticked.getTime() <= TICK_SLACK_MS ? date : ticked;

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <time
            dateTime={toServerInstant(date)}
            // Keyboard users need focus to open the exact-time tooltip.
            // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex
            tabIndex={0}
            className={cn(
              'cursor-help tabular underline decoration-muted-foreground/60 decoration-dotted underline-offset-4',
              className
            )}
          />
        }
      >
        {now ? text(date, mode, now) : ''}
      </TooltipTrigger>
      <TooltipContent>{now ? formatExact(date) : ''}</TooltipContent>
    </Tooltip>
  );
}
